package sstable

import (
	"io"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// indexEntry はインデックスの1行：ブロックの最後のキーと、ブロックの位置・長さ。
type indexEntry struct {
	lastKey []byte
	offset  uint64
	length  uint64
}

// Writer は、キー順に渡されたエントリを SSTable の形式で w に書き出す。
// ファイルの作成・fsync・Close は呼び出し側の仕事（Writer は io.Writer に書くだけ）。
type Writer struct {
	w         io.Writer
	blockSize int

	offset  uint64       // ここまでに w に書いたバイト数
	block   []byte       // 組み立て中のブロック（エントリを並べたもの）
	lastKey []byte       // 最後に Add したキー
	index   []indexEntry // 書き終えたブロックの一覧
	entries uint64       // Add した件数
}

// NewWriter は w に書き出す Writer を返す。blockSize が 0 以下なら DefaultBlockSize を使う。
func NewWriter(w io.Writer, blockSize int) *Writer {
	if blockSize <= 0 {
		blockSize = DefaultBlockSize
	}
	return &Writer{w: w, blockSize: blockSize}
}

// Add はエントリを1件足す。キーは前回より大きくなければならない（tombstone も書く）。（Day 6-B で実装）
func (w *Writer) Add(e base.Entry) error { return nil }

// Finish は残りのブロック・インデックス・フッターを書き出す。Finish の後に Add してはいけない。（Day 6-B で実装）
func (w *Writer) Finish() error { return nil }
