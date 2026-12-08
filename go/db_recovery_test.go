package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// reopen は db を閉じて、同じディレクトリで開き直す。
func reopen(t *testing.T, db *DB, dir string) *DB {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	db, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// mustGet は key の値を取り出す。無ければ ok=false。
func mustGet(t *testing.T, db *DB, key string) (string, bool) {
	t.Helper()
	v, err := db.Get([]byte(key))
	if errors.Is(err, ErrNotFound) {
		return "", false
	}
	if err != nil {
		t.Fatalf("Get(%q): %v", key, err)
	}
	return string(v), true
}

// TestReopenRestores は、開き直しても Put / Delete の結果が残っているかを確かめる。
func TestReopenRestores(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Put([]byte("a"), []byte("1"))
	db.Put([]byte("b"), []byte("2"))
	db.Put([]byte("a"), []byte("3")) // 上書き
	db.Put([]byte("c"), []byte("4"))
	db.Delete([]byte("c")) // 削除

	db = reopen(t, db, dir)

	if v, ok := mustGet(t, db, "a"); !ok || v != "3" {
		t.Errorf("a = (%q, %v), want (\"3\", true)", v, ok)
	}
	if v, ok := mustGet(t, db, "b"); !ok || v != "2" {
		t.Errorf("b = (%q, %v), want (\"2\", true)", v, ok)
	}
	if _, ok := mustGet(t, db, "c"); ok {
		t.Errorf("削除した c が復活した")
	}
	if r := db.Recovery(); r.Records != 5 || r.DroppedBytes != 0 || r.Reason != nil {
		t.Errorf("Recovery = %+v, want Records=5 DroppedBytes=0 Reason=nil", r)
	}
}

// TestReopenAfterTornWrite は、末尾が壊れた WAL から起動し、その後の書き込みも次の起動で読めるかを確かめる（問1）。
func TestReopenAfterTornWrite(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	db.Put([]byte("a"), []byte("1"))
	db.Put([]byte("b"), []byte("2"))
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	// 書いている途中で落ちたことにする：末尾に書きかけのゴミを足す
	walPath := filepath.Join(dir, walFileName(1))
	f, err := os.OpenFile(walPath, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte{0x12, 0x34, 0x56})
	f.Close()

	// 1回目の起動：a, b は残り、壊れた 3 バイトは捨てられる
	db, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r := db.Recovery(); r.Records != 2 || r.DroppedBytes != 3 || r.Reason == nil {
		t.Errorf("Recovery = %+v, want Records=2 DroppedBytes=3 Reason!=nil", r)
	}
	db.Put([]byte("d"), []byte("4"))

	// 2回目の起動：d も読める
	db = reopen(t, db, dir)
	for _, k := range []string{"a", "b", "d"} {
		if _, ok := mustGet(t, db, k); !ok {
			t.Errorf("%s が見つからない", k)
		}
	}
	if r := db.Recovery(); r.DroppedBytes != 0 {
		t.Errorf("2回目の起動でも壊れた部分が残っている: %+v", r)
	}
}
