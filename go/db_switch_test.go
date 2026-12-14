package storage

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/model"
)

// countWALs は dir にある WAL ファイルの本数を返す。
func countWALs(t *testing.T, dir string) int {
	t.Helper()
	nums, err := listWALs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(nums)
}

// ---- 上限を超えたら切り替わる ----

func TestSwitchWhenThresholdExceeded(t *testing.T) {
	dir := t.TempDir()
	// 1件 = キー 8 バイト + 値 8 バイト = 16 バイト。上限 100 バイトなら 7 件目で切り替わる
	db, err := Open(dir, WithFlushThreshold(100), WithSyncEvery(0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	for i := range 30 {
		if err := db.Put(fmt.Appendf(nil, "key%05d", i), fmt.Appendf(nil, "val%05d", i)); err != nil {
			t.Fatal(err)
		}
	}

	// 30 件 ÷ 7 件ごと → 4 回切り替わり、そのたびに flush される
	if got := len(db.imm); got != 0 {
		t.Errorf("immutables = %d, want 0（切り替えた直後に flush される）", got)
	}
	if got := len(db.tables); got != 4 {
		t.Errorf("SSTable = %d 枚, want 4", got)
	}
	if got := countWALs(t, dir); got != 1 {
		t.Errorf("WAL = %d 本, want 1（flush 済みの WAL は消える）", got)
	}

	// どの層に入ったキーも読める
	for i := range 30 {
		key := fmt.Sprintf("key%05d", i)
		if v, ok := mustGet(t, db, key); !ok || v != fmt.Sprintf("val%05d", i) {
			t.Errorf("Get(%s) = (%q, %v)", key, v, ok)
		}
	}
	kvs, err := db.Scan(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(kvs) != 30 {
		t.Errorf("Scan = %d 件, want 30", len(kvs))
	}
}

// ---- 新しい層が勝つ（問2）----

func TestNewestLayerWins(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	switchNow := func() {
		t.Helper()
		db.mu.Lock()
		defer db.mu.Unlock()
		if err := db.switchMemtableLocked(); err != nil {
			t.Fatal(err)
		}
	}

	db.Put([]byte("k"), []byte("1"))
	switchNow() // imm[0] に k=1
	db.Delete([]byte("k"))
	switchNow() // imm[0] に k=Delete、imm[1] に k=1

	if _, ok := mustGet(t, db, "k"); ok {
		t.Fatal("Delete したのに古い immutable の値が見えた（古い層から探している？）")
	}
	if kvs, _ := db.Scan(nil, nil); len(kvs) != 0 {
		t.Fatalf("Scan に削除済みの k が含まれる: %q", kvs)
	}

	db.Put([]byte("k"), []byte("3")) // 書き込み中の memtable に k=3
	if v, ok := mustGet(t, db, "k"); !ok || v != "3" {
		t.Fatalf("Get(k) = (%q, %v), want (\"3\", true)", v, ok)
	}
}

// ---- 開き直すと、SSTable と書き込み中の WAL から元に戻る ----

func TestReopenAfterFlush(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	switchNow := func() {
		t.Helper()
		db.mu.Lock()
		defer db.mu.Unlock()
		if err := db.switchMemtableLocked(); err != nil {
			t.Fatal(err)
		}
	}
	db.Put([]byte("a"), []byte("1"))
	switchNow() // sst-1 に a=1
	db.Put([]byte("b"), []byte("2"))
	switchNow()            // sst-2 に b=2
	db.Delete([]byte("a")) // 書き込み中の memtable（WAL 3）に a=Delete

	db = reopen(t, db, dir)

	if got := len(db.tables); got != 2 {
		t.Errorf("SSTable = %d 枚, want 2", got)
	}
	if _, ok := mustGet(t, db, "a"); ok {
		t.Error("削除した a が復活した（WAL の tombstone より SSTable を先に見ている？）")
	}
	if v, ok := mustGet(t, db, "b"); !ok || v != "2" {
		t.Errorf("b = (%q, %v), want (\"2\", true)", v, ok)
	}
	if r := db.Recovery(); r.Records != 1 {
		t.Errorf("Recovery.Records = %d, want 1（リプレイするのは flush していない WAL だけ）", r.Records)
	}
	if got := countWALs(t, dir); got != 1 {
		t.Errorf("WAL = %d 本, want 1", got)
	}
}

// ---- flush していない WAL が複数残っていたら（Day 5 の作りで落ちた場合）----

func TestOpenFlushesRestoredImmutables(t *testing.T) {
	dir := t.TempDir()
	writeRawWAL(t, dir, 1, "a", "1")
	writeRawWAL(t, dir, 2, "b", "2")

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	// 古い WAL（1）は immutable に復元され、Open の最後に flush される
	if got := len(db.tables); got != 1 || db.tables[0].num != 1 {
		t.Fatalf("SSTable = %d 枚（want 1 枚、番号 1）", got)
	}
	if got := countWALs(t, dir); got != 1 {
		t.Errorf("WAL = %d 本, want 1（最新の WAL 2 だけが残る）", got)
	}
	for k, want := range map[string]string{"a": "1", "b": "2"} {
		if v, ok := mustGet(t, db, k); !ok || v != want {
			t.Errorf("%s = (%q, %v), want (%q, true)", k, v, ok, want)
		}
	}
}

// ---- 古い WAL が壊れていたら起動しない（Day 5 判断② a）----

func TestReopenCorruptOldWAL(t *testing.T) {
	dir := t.TempDir()
	writeRawWAL(t, dir, 1, "a", "1")
	writeRawWAL(t, dir, 2, "b", "2")

	// 1本目（古い方）の最後のバイトを化けさせる
	path := filepath.Join(dir, walFileName(1))
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	buf[len(buf)-1] ^= 0xff
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}

	db, err := Open(dir)
	if !errors.Is(err, ErrCorruptWAL) {
		if db != nil {
			db.Close()
		}
		t.Fatalf("Open err = %v, want ErrCorruptWAL", err)
	}
}

// ---- 設定値のチェック ----

func TestInvalidFlushThreshold(t *testing.T) {
	for _, n := range []int{0, -1} {
		db, err := Open(t.TempDir(), WithFlushThreshold(n))
		if !errors.Is(err, ErrInvalidOption) {
			if db != nil {
				db.Close()
			}
			t.Errorf("WithFlushThreshold(%d): err = %v, want ErrInvalidOption", n, err)
		}
	}
}

// ---- 参照モデルとのランダム比較（切り替えと開き直しを挟む）----

func TestRandomAgainstModelWithSwitches(t *testing.T) {
	const seed = 7
	rng := rand.New(rand.NewPCG(seed, seed))
	dir := t.TempDir()
	db, err := Open(dir, WithFlushThreshold(200), WithSyncEvery(0))
	if err != nil {
		t.Fatal(err)
	}
	md := model.New()

	for i := range 5_000 {
		key := fmt.Appendf(nil, "k%03d", rng.IntN(100))
		if rng.IntN(3) < 2 {
			val := fmt.Appendf(nil, "v%d", i)
			db.Put(key, val)
			md.Put(key, val)
		} else {
			db.Delete(key)
			md.Delete(key)
		}

		if i%1_000 == 999 {
			// 時々開き直す（WAL からの復元を挟む）
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if db, err = Open(dir, WithFlushThreshold(200), WithSyncEvery(0)); err != nil {
				t.Fatal(err)
			}
		}

		got, err := db.Get(key)
		want, wantOK := md.Get(key)
		gotOK := err == nil
		if gotOK != wantOK || (gotOK && string(got) != string(want)) {
			t.Fatalf("seed=%d step=%d key=%q: db=(%q, %v) model=(%q, %v)", seed, i, key, got, err, want, wantOK)
		}
	}

	// 最後に全件 Scan を比べる
	kvs, err := db.Scan(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got, want []string
	for _, kv := range kvs {
		got = append(got, string(kv.Key)+"="+string(kv.Value))
	}
	for _, kv := range md.Scan(nil, nil) {
		want = append(want, string(kv.Key)+"="+string(kv.Value))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("seed=%d: Scan が一致しない（db=%d 件, model=%d 件）", seed, len(got), len(want))
	}
	if len(db.tables) == 0 {
		t.Fatal("一度も flush されていない（テストの前提が崩れている）")
	}
	db.Close()
}

// ---- 複数の goroutine から同時に使っても壊れない（go test -race で確かめる）----

func TestConcurrentPutGet(t *testing.T) {
	db, err := Open(t.TempDir(), WithFlushThreshold(500), WithSyncEvery(0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	const workers, perWorker = 4, 200
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range perWorker {
				key := fmt.Appendf(nil, "w%d-%04d", w, i)
				if err := db.Put(key, []byte("v")); err != nil {
					t.Error(err)
					return
				}
				if _, err := db.Get(key); err != nil {
					t.Errorf("自分で書いた %s が読めない: %v", key, err)
					return
				}
			}
		}()
	}
	wg.Wait()

	kvs, err := db.Scan(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(kvs) != workers*perWorker {
		t.Errorf("Scan = %d 件, want %d", len(kvs), workers*perWorker)
	}
}
