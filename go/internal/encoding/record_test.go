package encoding

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// ---- バイト列が設計どおりか（ゴールデンテスト）----

func TestAppendRecordBytes(t *testing.T) {
	tests := []struct {
		name  string
		entry base.Entry
		want  string // 期待するバイト列（16進、空白区切り）
	}{
		{
			name:  `put "ab" "xyz"`,
			entry: base.Entry{Key: []byte("ab"), Value: []byte("xyz"), Kind: base.KindPut},
			//     crc32       len kind keyLen "ab"  valLen "xyz"
			want: "48 93 c4 20 08  01   02     61 62 03     78 79 7a",
		},
		{
			name:  `delete "ab"`,
			entry: base.Entry{Key: []byte("ab"), Kind: base.KindDelete},
			//     crc32       len kind keyLen "ab"
			want: "21 df 7c ef 04  00   02     61 62",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := AppendRecord(nil, tt.entry)
			want := mustHex(t, tt.want)
			if !bytes.Equal(got, want) {
				t.Errorf("got  % x\nwant % x", got, want)
			}
		})
	}
}

// ---- 書いて読むと元に戻るか（ラウンドトリップ）----

func TestRoundTrip(t *testing.T) {
	entries := []base.Entry{
		{Key: []byte("ab"), Value: []byte("xyz"), Kind: base.KindPut},
		{Key: []byte("ab"), Kind: base.KindDelete},
		{Key: []byte("empty-value"), Value: []byte{}, Kind: base.KindPut},
		{Key: []byte(""), Value: []byte("empty-key"), Kind: base.KindPut},
		{Key: bytes.Repeat([]byte("k"), 300), Value: bytes.Repeat([]byte("v"), 100_000), Kind: base.KindPut}, // 長さが複数バイトの uvarint になる
	}

	// 全部を1つのバイト列に続けて書く（WAL ファイルと同じ状態）
	var buf []byte
	for _, e := range entries {
		buf = AppendRecord(buf, e)
	}

	// 先頭から順に読み戻す
	for i, want := range entries {
		got, n, err := DecodeRecord(buf)
		if err != nil {
			t.Fatalf("entry %d: err = %v", i, err)
		}
		if got.Kind != want.Kind || !bytes.Equal(got.Key, want.Key) || !bytes.Equal(got.Value, want.Value) {
			t.Fatalf("entry %d: got %+v, want %+v", i, got, want)
		}
		buf = buf[n:]
	}
	if len(buf) != 0 {
		t.Fatalf("読み終わった後に %d バイト残っている", len(buf))
	}
}

// ---- 壊れたバイト列を正しく見分けるか ----

func TestDecodeBroken(t *testing.T) {
	good := AppendRecord(nil, base.Entry{Key: []byte("ab"), Value: []byte("xyz"), Kind: base.KindPut})

	flipped := bytes.Clone(good)
	flipped[len(flipped)-1] ^= 0xff // value の最後の1バイトを化けさせる

	tests := []struct {
		name    string
		buf     []byte
		wantErr error
	}{
		{name: "空", buf: nil, wantErr: ErrTruncated},
		{name: "crc の途中で切れた", buf: good[:3], wantErr: ErrTruncated},
		{name: "中身の途中で切れた", buf: good[:len(good)-1], wantErr: ErrTruncated},
		{name: "中身が化けた", buf: flipped, wantErr: ErrCorrupt},
		{name: "ゼロが並んでいる（問3）", buf: make([]byte, 12), wantErr: ErrCorrupt},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := DecodeRecord(tt.buf)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// mustHex は空白区切りの16進文字列をバイト列にする。
func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(string(bytes.ReplaceAll([]byte(s), []byte(" "), nil)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}
