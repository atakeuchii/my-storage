package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// TestPutDeleteWriteWAL は、Put / Delete が dir/wal.log に順番どおり記録されるかを確かめる。
func TestPutDeleteWriteWAL(t *testing.T) {
	dir := t.TempDir()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Put([]byte("a"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete([]byte("a")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	buf, err := os.ReadFile(filepath.Join(dir, walFileName(1)))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		kind  base.Kind
		key   string
		value string
	}{
		{base.KindPut, "a", "1"},
		{base.KindDelete, "a", ""},
	}
	for i, w := range want {
		e, n, err := encoding.DecodeRecord(buf)
		if err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
		if e.Kind != w.kind || string(e.Key) != w.key || string(e.Value) != w.value {
			t.Fatalf("record %d: got %+v, want %+v", i, e, w)
		}
		buf = buf[n:]
	}
	if len(buf) != 0 {
		t.Fatalf("%d バイト余っている", len(buf))
	}
}
