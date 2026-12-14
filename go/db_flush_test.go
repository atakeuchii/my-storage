package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/wal"
)

// flushNow は、いまの memtable を切り替えて flush する（テストで好きなタイミングに起こすため）。
func flushNow(t *testing.T, db *DB) {
	t.Helper()
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := db.switchMemtableLocked(); err != nil {
		t.Fatal(err)
	}
}

// writeRawWAL は、DB を通さずに WAL ファイルを直接作る（flush される前に落ちた状態を作るため）。
func writeRawWAL(t *testing.T, dir string, num uint64, key, value string) {
	t.Helper()
	w, err := wal.Create(filepath.Join(dir, walFileName(num)), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Append(base.Entry{Key: []byte(key), Value: []byte(value), Kind: base.KindPut}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

// ---- flush すると immutable が消え、SSTable から読める ----

func TestFlushMovesDataToSSTable(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	db.Put([]byte("a"), []byte("1"))
	db.Put([]byte("b"), []byte("2"))
	flushNow(t, db)

	if len(db.imm) != 0 || len(db.tables) != 1 {
		t.Fatalf("imm=%d tables=%d, want 0, 1", len(db.imm), len(db.tables))
	}
	if _, err := os.Stat(filepath.Join(dir, sstFileName(1))); err != nil {
		t.Fatalf("sst-000001.sst が無い: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, walFileName(1))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("flush 済みの wal-000001.log が消えていない: %v", err)
	}
	// memtable は空なので、SSTable から読んでいる
	for k, want := range map[string]string{"a": "1", "b": "2"} {
		if v, ok := mustGet(t, db, k); !ok || v != want {
			t.Errorf("%s = (%q, %v), want (%q, true)", k, v, ok, want)
		}
	}
}

// ---- 新しい層の tombstone が、SSTable の古い値を隠す ----

func TestDeleteHidesFlushedValue(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}

	db.Put([]byte("k"), []byte("old"))
	flushNow(t, db) // sst-1: k=old

	db.Delete([]byte("k")) // memtable: k=Delete
	if _, ok := mustGet(t, db, "k"); ok {
		t.Fatal("memtable の tombstone が、SSTable の値を隠せていない")
	}

	flushNow(t, db) // sst-2: k=Delete（tombstone も SSTable に書く：6-A 問2）
	if _, ok := mustGet(t, db, "k"); ok {
		t.Fatal("新しい SSTable の tombstone が、古い SSTable の値を隠せていない")
	}

	db = reopen(t, db, dir)
	if _, ok := mustGet(t, db, "k"); ok {
		t.Fatal("開き直したら削除した k が復活した（SSTable を古い順に探している？）")
	}
	if kvs, _ := db.Scan(nil, nil); len(kvs) != 0 {
		t.Fatalf("Scan に削除済みの k が含まれる: %q", kvs)
	}
}

// ---- 起動時の後片付け（判断②）----

func TestOpenCleansUpAfterCrash(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Put([]byte("k"), []byte("fresh"))
	flushNow(t, db) // sst-1: k=fresh、wal-1 は消える
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// 落ちた状態を作る：
	//   (1) SSTable を確定させた後、WAL を消す前に落ちた → 番号 1 の WAL が残っている
	//       （中身はわざと古い値にして、リプレイされたら分かるようにする）
	//   (2) SSTable を書いている途中で落ちた → .tmp が残っている
	writeRawWAL(t, dir, 1, "k", "stale")
	tmp := filepath.Join(dir, sstFileName(2)+".tmp")
	if err := os.WriteFile(tmp, []byte("half-written"), 0o644); err != nil {
		t.Fatal(err)
	}

	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if v, ok := mustGet(t, db, "k"); !ok || v != "fresh" {
		t.Errorf("k = (%q, %v), want (\"fresh\", true)（flush 済みの WAL をリプレイした？）", v, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, walFileName(1))); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("flush 済みの wal-000001.log が消されていない")
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("書きかけの .tmp が消されていない")
	}
	if db.walNum <= 1 {
		t.Errorf("新しい WAL の番号 = %d, want > 1（SSTable の番号と重ならない）", db.walNum)
	}
}
