package wal

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// TestAppendWritesRecords は、追記したレコードがファイルに順番どおり並んでいるかを確かめる。
func TestAppendWritesRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, err := Create(path, 1)
	if err != nil {
		t.Fatal(err)
	}

	entries := []base.Entry{
		{Key: []byte("a"), Value: []byte("1"), Kind: base.KindPut},
		{Key: []byte("b"), Value: []byte("2"), Kind: base.KindPut},
		{Key: []byte("a"), Kind: base.KindDelete},
	}
	for _, e := range entries {
		if err := w.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// ファイルの中身を先頭から解読して、追記した順に並んでいるかを見る
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range entries {
		got, n, err := encoding.DecodeRecord(buf)
		if err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
		if got.Kind != want.Kind || !bytes.Equal(got.Key, want.Key) || !bytes.Equal(got.Value, want.Value) {
			t.Fatalf("record %d: got %+v, want %+v", i, got, want)
		}
		buf = buf[n:]
	}
	if len(buf) != 0 {
		t.Fatalf("%d バイト余っている", len(buf))
	}
}

// TestAppendWithoutClose は、Close しなくても（プロセスが落ちても）書いた分が OS に渡っているかを確かめる（問2）。
func TestAppendWithoutClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wal.log")
	w, err := Create(path, 0) // fsync しない設定
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })

	if err := w.Append(base.Entry{Key: []byte("a"), Value: []byte("1"), Kind: base.KindPut}); err != nil {
		t.Fatal(err)
	}

	// Close も Sync もせずに、別の手段でファイルを読む
	buf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := encoding.DecodeRecord(buf); err != nil {
		t.Fatalf("Append 直後のファイルからレコードが読めない: %v (%d バイト)", err, len(buf))
	}
}

// TestSyncPolicy は、syncEvery の設定どおりに fsync の回数が変わるかを確かめる。
func TestSyncPolicy(t *testing.T) {
	tests := []struct {
		syncEvery     int
		appends       int
		wantSyncs     int // Close する前の fsync 回数
		wantAfterSync int // Close した後の fsync 回数
	}{
		{syncEvery: 1, appends: 7, wantSyncs: 7, wantAfterSync: 7},
		{syncEvery: 3, appends: 7, wantSyncs: 2, wantAfterSync: 3}, // 残りの1件を Close で fsync
		{syncEvery: 0, appends: 7, wantSyncs: 0, wantAfterSync: 1}, // Close で1回だけ
	}
	for _, tt := range tests {
		w, err := Create(filepath.Join(t.TempDir(), "wal.log"), tt.syncEvery)
		if err != nil {
			t.Fatal(err)
		}
		for range tt.appends {
			if err := w.Append(base.Entry{Key: []byte("k"), Value: []byte("v"), Kind: base.KindPut}); err != nil {
				t.Fatal(err)
			}
		}
		if w.syncs != tt.wantSyncs {
			t.Errorf("syncEvery=%d: Close 前の fsync 回数 = %d, want %d", tt.syncEvery, w.syncs, tt.wantSyncs)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if w.syncs != tt.wantAfterSync {
			t.Errorf("syncEvery=%d: Close 後の fsync 回数 = %d, want %d", tt.syncEvery, w.syncs, tt.wantAfterSync)
		}
	}
}
