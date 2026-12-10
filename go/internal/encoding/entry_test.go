package encoding

import (
	"bytes"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// TestEntryRoundTrip は、AppendEntry で並べたエントリを DecodeEntry で順に読み戻せるかを確かめる。
func TestEntryRoundTrip(t *testing.T) {
	entries := []base.Entry{
		{Key: []byte("a"), Value: []byte("1"), Kind: base.KindPut},
		{Key: []byte("b"), Kind: base.KindDelete},
		{Key: []byte("c"), Value: []byte{}, Kind: base.KindPut},
	}
	var buf []byte
	for _, e := range entries {
		buf = AppendEntry(buf, e)
	}
	// [kind][keyLen][key][valLen][value] がそのまま並ぶ（CRC も長さのヘッダも無い）
	want := []byte{0x01, 0x01, 'a', 0x01, '1', 0x00, 0x01, 'b', 0x01, 0x01, 'c', 0x00}
	if !bytes.Equal(buf, want) {
		t.Fatalf("got % x\nwant % x", buf, want)
	}

	for i, w := range entries {
		got, n, err := DecodeEntry(buf)
		if err != nil {
			t.Fatalf("entry %d: %v", i, err)
		}
		if got.Kind != w.Kind || !bytes.Equal(got.Key, w.Key) || !bytes.Equal(got.Value, w.Value) {
			t.Fatalf("entry %d: got %+v, want %+v", i, got, w)
		}
		buf = buf[n:]
	}
	if len(buf) != 0 {
		t.Fatalf("%d バイト余っている", len(buf))
	}
}
