package sstable

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"slices"
	"sync/atomic"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/bloom"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// ErrCorrupt は、SSTable の中身が形式どおりでない（マジック・バージョン・CRC・長さが合わない）ことを表す。
var ErrCorrupt = errors.New("sstable: corrupt table")

// Reader は1つの SSTable ファイルを読む。インデックスはメモリに持ち、ブロックは必要なときに読む。
// 複数の goroutine から同時に Get / Scan してよい（ReadAt は位置を共有しないため）。
type Reader struct {
	f          *os.File
	index      []indexEntry
	filter     *bloom.Filter // Bloom filter（無い古い形式なら nil）
	entryCount uint64

	blockReads atomic.Int64 // ブロックをディスクから読んだ回数
	bloomSkips atomic.Int64 // Bloom filter のおかげで、Get でブロックを読まずに済んだ回数
}

// Stats は Reader の統計。
type Stats struct {
	BlockReads int64 // ブロックをディスクから読んだ回数
	BloomSkips int64 // Bloom filter で「絶対に無い」と分かり、読まずに済んだ回数
}

// Stats は、これまでの統計を返す。
func (r *Reader) Stats() Stats {
	return Stats{BlockReads: r.blockReads.Load(), BloomSkips: r.bloomSkips.Load()}
}

// Open は path の SSTable を開き、フッターとインデックスを読み込む。
func Open(path string) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	r, err := newReader(f)
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

func newReader(f *os.File) (*Reader, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := uint64(info.Size())

	// フッター
	if size < FooterSize {
		return nil, fmt.Errorf("%w: file too small (%d bytes)", ErrCorrupt, size)
	}
	fb := make([]byte, FooterSize)
	if _, err := f.ReadAt(fb, int64(size-FooterSize)); err != nil {
		return nil, err
	}
	le := binary.LittleEndian
	indexOffset := le.Uint64(fb[0:])
	indexLength := le.Uint64(fb[8:])
	bloomOffset := le.Uint64(fb[16:])
	bloomLength := le.Uint64(fb[24:])
	entryCount := le.Uint64(fb[32:])
	if string(fb[44:]) != Magic {
		return nil, fmt.Errorf("%w: bad magic", ErrCorrupt)
	}
	if v := le.Uint32(fb[40:]); v != Version {
		return nil, fmt.Errorf("%w: unsupported version %d", ErrCorrupt, v)
	}
	if indexLength < 4 || indexOffset+indexLength > size-FooterSize {
		return nil, fmt.Errorf("%w: index out of range", ErrCorrupt)
	}

	// インデックス（CRC を照合してから読む）
	ib := make([]byte, indexLength)
	if _, err := f.ReadAt(ib, int64(indexOffset)); err != nil {
		return nil, err
	}
	body, err := checkCRC(ib)
	if err != nil {
		return nil, fmt.Errorf("index: %w", err)
	}
	index, err := decodeIndex(body, indexOffset)
	if err != nil {
		return nil, err
	}
	// Bloom filter（長さ 0 なら Day 7 までの形式なので、無いものとして扱う）
	var filter *bloom.Filter
	if bloomLength > 0 {
		if bloomOffset+bloomLength > indexOffset {
			return nil, fmt.Errorf("%w: bloom out of range", ErrCorrupt)
		}
		bb := make([]byte, bloomLength)
		if _, err := f.ReadAt(bb, int64(bloomOffset)); err != nil {
			return nil, err
		}
		if filter, err = bloom.Decode(bb); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
	}
	return &Reader{f: f, index: index, filter: filter, entryCount: entryCount}, nil
}

// checkCRC は「中身 + 末尾の crc32 4B」を照合し、中身だけを返す。
func checkCRC(b []byte) ([]byte, error) {
	if len(b) < 4 {
		return nil, ErrCorrupt
	}
	body := b[:len(b)-4]
	if crc32.ChecksumIEEE(body) != binary.LittleEndian.Uint32(b[len(b)-4:]) {
		return nil, fmt.Errorf("%w: crc mismatch", ErrCorrupt)
	}
	return body, nil
}

// decodeIndex はインデックスの中身を読む。各ブロックがインデックスより前に収まっているかも確かめる。
func decodeIndex(body []byte, indexOffset uint64) ([]indexEntry, error) {
	count, n := binary.Uvarint(body)
	if n <= 0 {
		return nil, fmt.Errorf("%w: bad index", ErrCorrupt)
	}
	body = body[n:]
	var index []indexEntry
	for range count {
		var ie indexEntry
		kl, n := binary.Uvarint(body)
		if n <= 0 || kl > uint64(len(body)-n) {
			return nil, fmt.Errorf("%w: bad index", ErrCorrupt)
		}
		ie.lastKey = body[n : n+int(kl)]
		body = body[n+int(kl):]
		if ie.offset, n = binary.Uvarint(body); n <= 0 {
			return nil, fmt.Errorf("%w: bad index", ErrCorrupt)
		}
		body = body[n:]
		if ie.length, n = binary.Uvarint(body); n <= 0 {
			return nil, fmt.Errorf("%w: bad index", ErrCorrupt)
		}
		body = body[n:]
		if ie.length < 4 || ie.offset+ie.length > indexOffset {
			return nil, fmt.Errorf("%w: block out of range", ErrCorrupt)
		}
		index = append(index, ie)
	}
	if len(body) != 0 {
		return nil, fmt.Errorf("%w: bad index", ErrCorrupt)
	}
	return index, nil
}

// readBlock は i 番目のブロックを読み、CRC を照合して、エントリを並べた部分を返す。
func (r *Reader) readBlock(i int) ([]byte, error) {
	r.blockReads.Add(1)
	ie := r.index[i]
	b := make([]byte, ie.length)
	if _, err := r.f.ReadAt(b, int64(ie.offset)); err != nil {
		return nil, err
	}
	body, err := checkCRC(b)
	if err != nil {
		return nil, fmt.Errorf("block %d: %w", i, err)
	}
	return body, nil
}

// findBlock は「最後のキー >= key」となる最初のブロックの番号を返す。無ければ len(r.index)。
func (r *Reader) findBlock(key []byte) int {
	i, _ := slices.BinarySearchFunc(r.index, key, func(ie indexEntry, k []byte) int {
		return bytes.Compare(ie.lastKey, k)
	})
	return i
}

// Get は key のエントリを返す。この SSTable に無ければ ok=false。
// tombstone が見つかった場合は ok=true で Kind が KindDelete。
func (r *Reader) Get(key []byte) (e base.Entry, ok bool, err error) {
	// Bloom filter が「絶対に無い」と言えば、ブロックを読まずに終わる
	if r.filter != nil && !r.filter.MayContain(bloom.Hash(key)) {
		r.bloomSkips.Add(1)
		return base.Entry{}, false, nil
	}

	// インデックスから、key が入り得るブロックを1つ選ぶ
	i := r.findBlock(key)
	if i == len(r.index) {
		return base.Entry{}, false, nil // どのブロックの最後のキーよりも大きい
	}

	// そのブロックを読み、先頭から順に見る
	p, err := r.readBlock(i)
	if err != nil {
		return base.Entry{}, false, err
	}
	for len(p) > 0 {
		e, n, err := encoding.DecodeEntry(p)
		if err != nil {
			return base.Entry{}, false, fmt.Errorf("block %d: %w", i, err)
		}
		switch c := bytes.Compare(e.Key, key); {
		case c == 0:
			return e, true, nil
		case c > 0:
			return base.Entry{}, false, nil
		}
		p = p[n:]
	}
	return base.Entry{}, false, nil
}

// Scan は [start, end) の範囲のエントリを、tombstone も含めてキー順に返す。
// start / end が nil なら、その側は端まで。
func (r *Reader) Scan(start, end []byte) ([]base.Entry, error) {
	first := 0
	if start != nil {
		first = r.findBlock(start)
	}
	var result []base.Entry
	for i := first; i < len(r.index); i++ {
		p, err := r.readBlock(i)
		if err != nil {
			return nil, err
		}
		for len(p) > 0 {
			e, n, err := encoding.DecodeEntry(p)
			if err != nil {
				return nil, fmt.Errorf("block %d: %w", i, err)
			}
			p = p[n:]
			if start != nil && bytes.Compare(e.Key, start) < 0 {
				continue
			}
			if end != nil && bytes.Compare(e.Key, end) >= 0 {
				return result, nil // ソート済みなので、ここで終わり
			}
			result = append(result, e)
		}
	}
	return result, nil
}

// Close はファイルを閉じる。
func (r *Reader) Close() error { return nil }
