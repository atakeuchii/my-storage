package sstable

import (
	"errors"
	"os"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// ErrCorrupt は、SSTable の中身が形式どおりでない（マジック・バージョン・CRC・長さが合わない）ことを表す。
var ErrCorrupt = errors.New("sstable: corrupt table")

// errNotImplemented は仮実装の目印。（Day 7-B で消す）
var errNotImplemented = errors.New("sstable: not implemented")

// Reader は1つの SSTable ファイルを読む。インデックスはメモリに持ち、ブロックは必要なときに読む。
// 複数の goroutine から同時に Get / Scan してよい（ReadAt は位置を共有しないため）。
type Reader struct {
	f          *os.File
	index      []indexEntry
	entryCount uint64
}

// Open は path の SSTable を開き、フッターとインデックスを読み込む。
func Open(path string) (*Reader, error) {
	return nil, errNotImplemented
}

// Get は key のエントリを返す。この SSTable に無ければ ok=false。
// tombstone が見つかった場合は ok=true で Kind が KindDelete。
func (r *Reader) Get(key []byte) (e base.Entry, ok bool, err error) {
	return base.Entry{}, false, errNotImplemented
}

// Scan は [start, end) の範囲のエントリを、tombstone も含めてキー順に返す。
// start / end が nil なら、その側は端まで。
func (r *Reader) Scan(start, end []byte) ([]base.Entry, error) {
	return nil, errNotImplemented
}

// Close はファイルを閉じる。
func (r *Reader) Close() error { return nil }
