package sstable

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// sampleEntries は key0000〜key0999 の 1000 件（10 件に 1 件は tombstone）を返す。
func sampleEntries() []base.Entry {
	var entries []base.Entry
	for i := range 1000 {
		key := fmt.Sprintf("key%04d", i)
		if i%10 == 0 {
			entries = append(entries, del(key))
		} else {
			entries = append(entries, put(key, fmt.Sprintf("value%04d", i)))
		}
	}
	return entries
}

// openSample は sampleEntries を blockSize=256（ブロックが数十個に分かれる）で書き出して開く。
func openSample(t *testing.T) (*Reader, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.sst")
	if err := WriteFile(path, 256, sampleEntries()); err != nil {
		t.Fatal(err)
	}
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.Close() })
	return r, path
}

// ---- WriteFile：一時ファイルを残さない ----

func TestWriteFileLeavesNoTemp(t *testing.T) {
	_, path := openSample(t)
	if _, err := os.Stat(path + TempSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("一時ファイルが残っている: %v", err)
	}
}

// ---- Get ----

func TestReaderGetAll(t *testing.T) {
	r, _ := openSample(t)
	for _, want := range sampleEntries() {
		got, ok, err := r.Get(want.Key)
		if err != nil {
			t.Fatalf("Get(%q): %v", want.Key, err)
		}
		if !ok {
			t.Fatalf("Get(%q): 見つからない", want.Key)
		}
		if got.Kind != want.Kind || string(got.Value) != string(want.Value) {
			t.Fatalf("Get(%q) = %+v, want %+v", want.Key, got, want)
		}
	}
}

func TestReaderGetMissing(t *testing.T) {
	r, _ := openSample(t)
	tests := []struct {
		name string
		key  string
	}{
		{name: "全キーより小さい", key: "a"},
		{name: "全キーより大きい（インデックスだけで分かる）", key: "zzz"},
		{name: "あるキーとあるキーの間（ブロックの中で止まる）", key: "key0005a"},
		{name: "ブロックの境目あたり", key: "key0500x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok, err := r.Get([]byte(tt.key))
			if err != nil || ok {
				t.Fatalf("Get(%q) = (ok=%v, err=%v), want (false, nil)", tt.key, ok, err)
			}
		})
	}
}

// ---- Scan ----

func TestReaderScan(t *testing.T) {
	r, _ := openSample(t)
	all := sampleEntries()
	keysOf := func(es []base.Entry) []string {
		var ks []string
		for _, e := range es {
			ks = append(ks, string(e.Key))
		}
		return ks
	}

	tests := []struct {
		name       string
		start, end []byte
		want       []base.Entry
	}{
		{name: "全件（tombstone も含む）", want: all},
		{name: "start だけ", start: []byte("key0990"), want: all[990:]},
		{name: "end だけ（end は含まない）", end: []byte("key0010"), want: all[:10]},
		{name: "途中から途中まで（ブロックをまたぐ）", start: []byte("key0123"), end: []byte("key0456"), want: all[123:456]},
		{name: "存在しないキーを境界にする", start: []byte("key0005a"), end: []byte("key0008a"), want: all[6:9]},
		{name: "空の範囲", start: []byte("key0300"), end: []byte("key0300"), want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := r.Scan(tt.start, tt.end)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(keysOf(got), keysOf(tt.want)) {
				t.Fatalf("Scan(%q, %q): %d 件, want %d 件", tt.start, tt.end, len(got), len(tt.want))
			}
		})
	}
}

// ---- 壊れたファイル ----

func TestReaderCorrupt(t *testing.T) {
	_, path := openSample(t)
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// 書き換えたバイト列でファイルを作り直して、Open する
	reopenWith := func(t *testing.T, data []byte) (*Reader, error) {
		t.Helper()
		p := filepath.Join(t.TempDir(), "broken.sst")
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		r, err := Open(p)
		if err == nil {
			t.Cleanup(func() { r.Close() })
		}
		return r, err
	}

	t.Run("マジックが違う → Open で ErrCorrupt", func(t *testing.T) {
		data := slices.Clone(good)
		data[len(data)-1] = 'X'
		if _, err := reopenWith(t, data); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("err = %v, want ErrCorrupt", err)
		}
	})

	t.Run("フッターより短い → Open で ErrCorrupt", func(t *testing.T) {
		if _, err := reopenWith(t, good[:FooterSize-1]); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("err = %v, want ErrCorrupt", err)
		}
	})

	t.Run("ブロック 0 の中身が化けた → そのブロックを読む Get で ErrCorrupt", func(t *testing.T) {
		data := slices.Clone(good)
		data[3] ^= 0xff // ブロック 0 の先頭近く
		r, err := reopenWith(t, data)
		if err != nil {
			t.Fatalf("Open はできるはず（インデックスは無傷）: %v", err)
		}
		if _, _, err := r.Get([]byte("key0001")); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("Get err = %v, want ErrCorrupt", err)
		}
		// 別のブロックは読める
		if _, ok, err := r.Get([]byte("key0999")); err != nil || !ok {
			t.Fatalf("無傷のブロックが読めない: ok=%v err=%v", ok, err)
		}
	})
}

// ---- Bloom filter：無いキーの Get ではブロックを読まない ----

func TestReaderBloomSkipsMissingKeys(t *testing.T) {
	r, _ := openSample(t)

	// 1. 無いキーを 1,000 回 Get する。キーの範囲の内側（key0000x〜key0999x）にあるので、
	//    Bloom filter が無ければ、インデックスで選んだブロックを毎回読むことになる
	const queries = 1000
	for i := range queries {
		if _, ok, err := r.Get(fmt.Appendf(nil, "key%04dx", i)); err != nil || ok {
			t.Fatalf("key%04dx: ok=%v err=%v", i, ok, err)
		}
	}
	s := r.Stats()
	t.Logf("無いキー %d 回: BloomSkips=%d, BlockReads=%d", queries, s.BloomSkips, s.BlockReads)
	if s.BloomSkips+s.BlockReads != queries {
		t.Errorf("BloomSkips + BlockReads = %d, want %d（どちらか一方になる）", s.BloomSkips+s.BlockReads, queries)
	}
	if s.BlockReads > queries/20 { // 偽陽性率 約 1% なので、5% を超えたらおかしい
		t.Errorf("BlockReads = %d：Bloom filter が効いていない", s.BlockReads)
	}

	// 2. あるキー（tombstone も含む）は、必ずブロックを読む
	before := r.Stats()
	for _, e := range sampleEntries()[:100] {
		if _, ok, err := r.Get(e.Key); err != nil || !ok {
			t.Fatalf("%s: ok=%v err=%v", e.Key, ok, err)
		}
	}
	after := r.Stats()
	if after.BloomSkips != before.BloomSkips {
		t.Errorf("あるキーなのに Bloom filter で飛ばされた（偽陰性）: %d 回", after.BloomSkips-before.BloomSkips)
	}
	if after.BlockReads-before.BlockReads != 100 {
		t.Errorf("BlockReads の増え方 = %d, want 100", after.BlockReads-before.BlockReads)
	}
}
