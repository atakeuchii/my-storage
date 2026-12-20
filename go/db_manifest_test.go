package storage

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/manifest"
	"github.com/atakeuchii/my-storage/go/internal/sstable"
)

// loadManifest は dir の台帳を読む（無ければテストを失敗させる）。
func loadManifest(t *testing.T, dir string) manifest.Manifest {
	t.Helper()
	m, ok, err := manifest.Load(dir)
	if err != nil || !ok {
		t.Fatalf("manifest.Load = (_, %v, %v), want (_, true, nil)", ok, err)
	}
	return m
}

// writeSST は、DB を通さずに SSTable を直接作る（コンパクションの途中で落ちた状態などを作るため）。
func writeSST(t *testing.T, dir string, num uint64, kvs ...string) {
	t.Helper()
	var entries []base.Entry
	for i := 0; i+1 < len(kvs); i += 2 {
		entries = append(entries, base.Entry{Key: []byte(kvs[i]), Value: []byte(kvs[i+1]), Kind: base.KindPut})
	}
	if err := sstable.WriteFile(filepath.Join(dir, sstFileName(num)), sstable.DefaultBlockSize, entries); err != nil {
		t.Fatal(err)
	}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// ---- flush するたびに台帳が更新される ----

func TestManifestTracksFlush(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	db.Put([]byte("a"), []byte("1"))
	flushNow(t, db) // wal-1 → sst-1、新しい WAL は 2
	db.Put([]byte("b"), []byte("2"))
	flushNow(t, db) // wal-2 → sst-2、新しい WAL は 3

	m := loadManifest(t, dir)
	if !slices.Equal(m.Tables, []uint64{2, 1}) {
		t.Errorf("tables = %v, want [2 1]（新しい順）", m.Tables)
	}
	if m.LogNum != 3 {
		t.Errorf("logNum = %d, want 3（WAL 1, 2 は flush 済み）", m.LogNum)
	}
	if m.NextFileNum != 4 {
		t.Errorf("nextFileNum = %d, want 4", m.NextFileNum)
	}
}

// ---- 台帳に無い SSTable は使わずに消す（削除したキーが生き返らない） ----

func TestOpenIgnoresOrphanSSTable(t *testing.T) {
	dir := t.TempDir()
	// コンパクションの途中で落ちた状態：
	//   sst-9 は 3 と 5 をまとめた結果（k の tombstone は捨てたので k は無い）
	//   sst-5 は消し終えたが、sst-3（k=old）はまだ残っている
	//   台帳はすでに {9} に切り替わっている
	writeSST(t, dir, 3, "k", "old")
	writeSST(t, dir, 9, "x", "1")
	if err := manifest.Save(dir, manifest.Manifest{
		Version: manifest.CurrentVersion, NextFileNum: 10, LogNum: 10, Tables: []uint64{9},
	}); err != nil {
		t.Fatal(err)
	}

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if v, ok := mustGet(t, db, "k"); ok {
		t.Errorf("k = %q、削除したキーが生き返った（台帳に無い sst-3 を読んだ）", v)
	}
	if v, ok := mustGet(t, db, "x"); !ok || v != "1" {
		t.Errorf("x = (%q, %v), want (\"1\", true)", v, ok)
	}
	if exists(t, filepath.Join(dir, sstFileName(3))) {
		t.Errorf("孤児の sst-3 が消されていない")
	}
	if len(db.tables) != 1 {
		t.Errorf("tables = %d 枚, want 1", len(db.tables))
	}
}

// ---- 層の順番は、番号ではなく台帳の並びで決まる ----

func TestOpenUsesManifestOrder(t *testing.T) {
	dir := t.TempDir()
	// sst-9 はコンパクションで作った（番号は大きいが中身は古い）
	// sst-7 はその後の flush で作った（番号は小さいが中身は新しい）
	writeSST(t, dir, 9, "k", "old")
	writeSST(t, dir, 7, "k", "new")
	if err := manifest.Save(dir, manifest.Manifest{
		Version: manifest.CurrentVersion, NextFileNum: 10, LogNum: 10, Tables: []uint64{7, 9},
	}); err != nil {
		t.Fatal(err)
	}

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	if v, ok := mustGet(t, db, "k"); !ok || v != "new" {
		t.Errorf("k = (%q, %v), want (\"new\", true)（番号の大きい sst-9 を新しいとみなした？）", v, ok)
	}
}

// ---- logNum 以上の WAL は、SSTable より番号が小さくてもリプレイする ----

func TestOpenKeepsWALAtOrAboveLogNum(t *testing.T) {
	dir := t.TempDir()
	// WAL 8 に書いている間に、コンパクションで sst-9 ができた状態
	writeSST(t, dir, 9, "a", "1")
	writeRawWAL(t, dir, 8, "b", "2")
	writeRawWAL(t, dir, 6, "b", "stale") // logNum より小さい → flush 済み
	if err := manifest.Save(dir, manifest.Manifest{
		Version: manifest.CurrentVersion, NextFileNum: 10, LogNum: 8, Tables: []uint64{9},
	}); err != nil {
		t.Fatal(err)
	}

	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	for k, want := range map[string]string{"a": "1", "b": "2"} {
		if v, ok := mustGet(t, db, k); !ok || v != want {
			t.Errorf("%s = (%q, %v), want (%q, true)", k, v, ok, want)
		}
	}
	if exists(t, filepath.Join(dir, walFileName(6))) {
		t.Errorf("flush 済みの wal-6 が消されていない")
	}

	// 次に作る WAL は台帳の nextFileNum から採る（9 にすると sst-9 と番号が重なる）
	flushNow(t, db)
	if db.walNum != 10 {
		t.Errorf("新しい WAL の番号 = %d, want 10", db.walNum)
	}
	if v, ok := mustGet(t, db, "a"); !ok || v != "1" {
		t.Errorf("flush 後の a = (%q, %v), want (\"1\", true)", v, ok)
	}
}

// ---- 再起動を挟んでも、番号は使い回さない ----

func TestFileNumbersIncreaseAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	var seen []uint64
	for i := 0; i < 3; i++ {
		db.Put([]byte("k"), []byte{byte('0' + i)})
		seen = append(seen, db.walNum)
		flushNow(t, db)
		db = reopen(t, db, dir)
	}
	seen = append(seen, db.walNum)
	for i := 1; i < len(seen); i++ {
		if seen[i] <= seen[i-1] {
			t.Fatalf("WAL の番号 %v が増え続けていない", seen)
		}
	}
	if v, ok := mustGet(t, db, "k"); !ok || v != "2" {
		t.Errorf("k = (%q, %v), want (\"2\", true)", v, ok)
	}
}

// ---- 台帳が壊れていたら起動しない ----

func TestOpenCorruptManifest(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, manifest.FileName), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); !errors.Is(err, manifest.ErrCorrupt) {
		t.Errorf("Open err = %v, want manifest.ErrCorrupt", err)
	}
}
