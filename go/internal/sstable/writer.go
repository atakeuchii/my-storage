package sstable

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"io"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/bloom"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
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
	hashes  []uint64     // Add したキーのハッシュ（Finish で Bloom filter を作るため）
}

// NewWriter は w に書き出す Writer を返す。blockSize が 0 以下なら DefaultBlockSize を使う。
func NewWriter(w io.Writer, blockSize int) *Writer {
	if blockSize <= 0 {
		blockSize = DefaultBlockSize
	}
	return &Writer{w: w, blockSize: blockSize}
}

// Add はエントリを1件足す。キーは前回より大きくなければならない（tombstone も書く）。
func (w *Writer) Add(e base.Entry) error {
	if w.entries > 0 && bytes.Compare(e.Key, w.lastKey) <= 0 {
		return ErrOutOfOrder
	}
	w.block = encoding.AppendEntry(w.block, e)
	w.lastKey = append(w.lastKey[:0], e.Key...)
	w.entries++
	w.hashes = append(w.hashes, bloom.Hash(e.Key))

	if len(w.block) >= w.blockSize {
		return w.flushBlock()
	}
	return nil
}

// Finish は残りのブロック・インデックス・フッターを書き出す。Finish の後に Add してはいけない。
func (w *Writer) Finish() error {
	// 組み立て中のブロックを書き出す
	if err := w.flushBlock(); err != nil {
		return err
	}

	// Bloom filter（件数が確定したので、溜めたハッシュから作る）
	bloomOffset := w.offset
	bf := bloom.Build(w.hashes, bloom.BitsPerKey).AppendTo(nil)
	if _, err := w.w.Write(bf); err != nil {
		return err
	}
	w.offset += uint64(len(bf))

	// インデックス
	indexOffset := w.offset
	var idx []byte
	idx = binary.AppendUvarint(idx, uint64(len(w.index)))
	for _, ie := range w.index {
		idx = binary.AppendUvarint(idx, uint64(len(ie.lastKey)))
		idx = append(idx, ie.lastKey...)
		idx = binary.AppendUvarint(idx, ie.offset)
		idx = binary.AppendUvarint(idx, ie.length)
	}
	idx = binary.LittleEndian.AppendUint32(idx, crc32.ChecksumIEEE(idx))
	if _, err := w.w.Write(idx); err != nil {
		return err
	}
	w.offset += uint64(len(idx))

	// フッター
	var f []byte
	f = binary.LittleEndian.AppendUint64(f, indexOffset)
	f = binary.LittleEndian.AppendUint64(f, uint64(len(idx)))
	f = binary.LittleEndian.AppendUint64(f, bloomOffset)
	f = binary.LittleEndian.AppendUint64(f, uint64(len(bf)))
	f = binary.LittleEndian.AppendUint64(f, w.entries)
	f = binary.LittleEndian.AppendUint32(f, Version)
	f = append(f, Magic...)
	if _, err := w.w.Write(f); err != nil {
		return err
	}
	w.offset += uint64(len(f))
	return nil
}

// flushBlock は組み立て中のブロックに CRC を付けて書き出し、インデックスに1行足す。
func (w *Writer) flushBlock() error {
	if len(w.block) == 0 {
		return nil
	}
	w.block = binary.LittleEndian.AppendUint32(w.block, crc32.ChecksumIEEE(w.block))
	if _, err := w.w.Write(w.block); err != nil {
		return err
	}
	w.index = append(w.index, indexEntry{
		lastKey: bytes.Clone(w.lastKey),
		offset:  w.offset,
		length:  uint64(len(w.block)),
	})
	w.offset += uint64(len(w.block))
	w.block = w.block[:0]
	return nil
}
