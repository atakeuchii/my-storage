package sstable

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/bloom"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// ---- テスト用の小さな読み取り（本物のリーダーは Day 7）----

type footer struct {
	indexOffset, indexLength, bloomOffset, bloomLength, entryCount uint64
	version                                                        uint32
	magic                                                          string
}

type parsedBlock struct {
	lastKey        []byte
	offset, length uint64
	entries        []base.Entry
}

// parseTable は SSTable のバイト列を、フッター → インデックス → ブロックの順に読み解く。
func parseTable(t *testing.T, data []byte) (footer, []parsedBlock) {
	t.Helper()
	if len(data) < FooterSize {
		t.Fatalf("フッターより短い: %d バイト", len(data))
	}

	// 1. フッター（末尾の固定長）
	fb := data[len(data)-FooterSize:]
	le := binary.LittleEndian
	f := footer{
		indexOffset: le.Uint64(fb[0:]),
		indexLength: le.Uint64(fb[8:]),
		bloomOffset: le.Uint64(fb[16:]),
		bloomLength: le.Uint64(fb[24:]),
		entryCount:  le.Uint64(fb[32:]),
		version:     le.Uint32(fb[40:]),
		magic:       string(fb[44:]),
	}

	// 2. インデックス（CRC を照合してから読む）
	idx := data[f.indexOffset : f.indexOffset+f.indexLength]
	body, crc := idx[:len(idx)-4], le.Uint32(idx[len(idx)-4:])
	if crc32.ChecksumIEEE(body) != crc {
		t.Fatal("インデックスの CRC が合わない")
	}
	count, n := binary.Uvarint(body)
	body = body[n:]
	blocks := make([]parsedBlock, count)
	for i := range blocks {
		kl, n := binary.Uvarint(body)
		body = body[n:]
		blocks[i].lastKey = body[:kl]
		body = body[kl:]
		blocks[i].offset, n = binary.Uvarint(body)
		body = body[n:]
		blocks[i].length, n = binary.Uvarint(body)
		body = body[n:]
	}

	// 3. 各ブロック（CRC を照合してから、エントリを順に読む）
	for i := range blocks {
		b := data[blocks[i].offset : blocks[i].offset+blocks[i].length]
		payload, crc := b[:len(b)-4], le.Uint32(b[len(b)-4:])
		if crc32.ChecksumIEEE(payload) != crc {
			t.Fatalf("ブロック %d の CRC が合わない", i)
		}
		for len(payload) > 0 {
			e, n, err := encoding.DecodeEntry(payload)
			if err != nil {
				t.Fatalf("ブロック %d: %v", i, err)
			}
			blocks[i].entries = append(blocks[i].entries, e)
			payload = payload[n:]
		}
	}
	return f, blocks
}

// writeTable は entries を順に Add して Finish し、できたバイト列を返す。
func writeTable(t *testing.T, blockSize int, entries []base.Entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := NewWriter(&buf, blockSize)
	for _, e := range entries {
		if err := w.Add(e); err != nil {
			t.Fatalf("Add(%q): %v", e.Key, err)
		}
	}
	if err := w.Finish(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func put(k, v string) base.Entry {
	return base.Entry{Key: []byte(k), Value: []byte(v), Kind: base.KindPut}
}

func del(k string) base.Entry {
	return base.Entry{Key: []byte(k), Kind: base.KindDelete}
}

// ---- バイト列が設計どおりか（ゴールデンテスト）----

func TestWriterBytes(t *testing.T) {
	got := writeTable(t, DefaultBlockSize, []base.Entry{put("a", "1"), del("b")})

	want := strings.Join([]string{
		// ブロック 0: a=1 / b=Delete / crc32
		"01 01 61 01 31  00 01 62  fd 8f 07 03",
		// Bloom filter: k=7 / ワード数=1 / ワード（a と b の 14 ビットが 1）/ crc32
		"07 00 00 00  01 00 00 00  00 13 30 01 32 20 03 30  a4 42 50 8a",
		// インデックス: ブロック数=1 / lastKey="b" / offset=0 / length=12 / crc32
		"01  01 62  00  0c  ad ea 1b 01",
		// フッター: indexOffset=32 / indexLength=9 / bloomOffset=12 / bloomLength=20 / entryCount=2 / version=1 / "GOSSTBL1"
		"20 00 00 00 00 00 00 00  09 00 00 00 00 00 00 00",
		"0c 00 00 00 00 00 00 00  14 00 00 00 00 00 00 00",
		"02 00 00 00 00 00 00 00  01 00 00 00  47 4f 53 53 54 42 4c 31",
	}, " ")
	wantBytes, err := hex.DecodeString(strings.ReplaceAll(want, " ", ""))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wantBytes) {
		t.Fatalf("got  % x\nwant % x", got, wantBytes)
	}
}

// ---- 多数のエントリで、ブロックに分かれ、構造がつじつま合っているか ----

func TestWriterStructure(t *testing.T) {
	const n, blockSize = 1000, 256
	var entries []base.Entry
	for i := range n {
		key := fmt.Sprintf("key%04d", i)
		if i%10 == 0 {
			entries = append(entries, del(key)) // tombstone も混ぜる
		} else {
			entries = append(entries, put(key, fmt.Sprintf("value%04d", i)))
		}
	}
	data := writeTable(t, blockSize, entries)
	f, blocks := parseTable(t, data)

	// フッター
	if f.magic != Magic || f.version != Version {
		t.Errorf("magic=%q version=%d", f.magic, f.version)
	}
	if f.entryCount != n {
		t.Errorf("entryCount = %d, want %d", f.entryCount, n)
	}
	if f.bloomOffset+f.bloomLength != f.indexOffset {
		t.Errorf("Bloom の終わり = %d, indexOffset = %d（隙間なく並ぶ）", f.bloomOffset+f.bloomLength, f.indexOffset)
	}
	filter, err := bloom.Decode(data[f.bloomOffset : f.bloomOffset+f.bloomLength])
	if err != nil {
		t.Fatalf("Bloom filter が読めない: %v", err)
	}
	for _, e := range entries {
		if !filter.MayContain(bloom.Hash(e.Key)) {
			t.Fatalf("%q（kind=%d）が Bloom filter に登録されていない", e.Key, e.Kind)
		}
	}
	if got := f.indexOffset + f.indexLength + FooterSize; got != uint64(len(data)) {
		t.Errorf("インデックス + フッター の終わり = %d, ファイルの長さ = %d", got, len(data))
	}

	// ブロック
	if len(blocks) < 2 {
		t.Fatalf("ブロックが %d 個しかない（blockSize=%d で分かれていない）", len(blocks), blockSize)
	}
	var all []base.Entry
	var next uint64 // 次のブロックが始まるべき位置
	for i, b := range blocks {
		if b.offset != next {
			t.Errorf("ブロック %d の offset = %d, want %d（隙間なく並ぶ）", i, b.offset, next)
		}
		next = b.offset + b.length
		if i < len(blocks)-1 && b.length-4 < blockSize {
			t.Errorf("最後以外のブロック %d が blockSize 未満: %d バイト", i, b.length-4)
		}
		if last := b.entries[len(b.entries)-1].Key; !bytes.Equal(b.lastKey, last) {
			t.Errorf("ブロック %d: インデックスの lastKey=%q, 実際の最後のキー=%q", i, b.lastKey, last)
		}
		all = append(all, b.entries...)
	}
	if next != f.bloomOffset {
		t.Errorf("最後のブロックの終わり = %d, bloomOffset = %d（ブロックの直後に Bloom filter）", next, f.bloomOffset)
	}

	// 中身：渡した順・渡した内容のまま（tombstone も残っている）
	if len(all) != n {
		t.Fatalf("エントリ数 = %d, want %d", len(all), n)
	}
	for i := range all {
		w := entries[i]
		if all[i].Kind != w.Kind || !bytes.Equal(all[i].Key, w.Key) || !bytes.Equal(all[i].Value, w.Value) {
			t.Fatalf("entry %d: got %+v, want %+v", i, all[i], w)
		}
	}
}

// ---- 空の SSTable ----

func TestWriterEmpty(t *testing.T) {
	data := writeTable(t, DefaultBlockSize, nil)
	f, blocks := parseTable(t, data)
	if len(blocks) != 0 || f.entryCount != 0 || f.magic != Magic {
		t.Fatalf("blocks=%d entryCount=%d magic=%q", len(blocks), f.entryCount, f.magic)
	}
}

// ---- キーの順番が守られていなければエラー ----

func TestWriterOutOfOrder(t *testing.T) {
	tests := []struct {
		name   string
		first  string
		second string
	}{
		{name: "小さいキーを後から足す", first: "b", second: "a"},
		{name: "同じキーを2回足す", first: "a", second: "a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := NewWriter(&bytes.Buffer{}, DefaultBlockSize)
			if err := w.Add(put(tt.first, "1")); err != nil {
				t.Fatal(err)
			}
			if err := w.Add(put(tt.second, "2")); !errors.Is(err, ErrOutOfOrder) {
				t.Fatalf("err = %v, want ErrOutOfOrder", err)
			}
		})
	}
}
