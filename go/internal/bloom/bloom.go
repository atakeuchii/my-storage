// Package bloom は、SSTable ごとに持つ Bloom filter を扱う。
//
// ビット列は []uint64 で持ち、ビット i は words[i/64] の下から i%64 番目。
// k 個の位置は、64 ビットのハッシュを h1（下位 32 ビット）と h2（上位 32 ビット）に分け、
// (h1 + i*h2) mod m（i = 0..k-1）で作る（ダブルハッシュ）。
//
// バイト列の形式（固定長の欄はリトルエンディアン）：
//
//	[k 4B][ワード数 4B][ワード 8B × ワード数][crc32 4B]
package bloom

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"hash/fnv"
	"math"
)

// BitsPerKey は、1キーあたりに用意するビット列の長さ（偽陽性率 約 0.82%）。
const BitsPerKey = 10

// ErrCorrupt は、バイト列が Bloom filter の形式どおりでないことを表す。
var ErrCorrupt = errors.New("bloom: corrupt filter")

// Hash はキーの 64 ビットハッシュ（FNV-1a）を返す。どのプロセスで計算しても同じ値になる。
func Hash(key []byte) uint64 {
	h := fnv.New64a()
	h.Write(key)
	return h.Sum64()
}

// Filter は Bloom filter 本体。
type Filter struct {
	k     uint32
	words []uint64
}

// Build は、キーのハッシュの一覧から Filter を作る。
func Build(hashes []uint64, bitsPerKey int) *Filter {
	n := len(hashes)
	bits := n * bitsPerKey
	nwords := max(1, (bits+63)/64)
	k := uint32(max(1, int(math.Round(float64(bitsPerKey)*math.Ln2))))

	f := &Filter{k: k, words: make([]uint64, nwords)}
	for _, h := range hashes {
		f.add(h)
	}
	return f
}

// m はビット列の長さ（ビット数）。
func (f *Filter) m() uint64 {
	return uint64(len(f.words)) * 64
}

// MayContain は、ハッシュ h のキーが「あるかもしれない」なら true、「絶対に無い」なら false を返す。
func (f *Filter) MayContain(h uint64) bool {
	ok := true
	f.positions(h, func(i uint64) bool {
		if f.words[i>>6]&(1<<(i&63)) == 0 {
			ok = false
			return false
		}
		return true
	})
	return ok
}

// AppendTo は Filter をバイト列にして dst の末尾に足す。
func (f *Filter) AppendTo(dst []byte) []byte {
	start := len(dst)
	dst = binary.LittleEndian.AppendUint32(dst, f.k)
	dst = binary.LittleEndian.AppendUint32(dst, uint32(len(f.words)))
	for _, w := range f.words {
		dst = binary.LittleEndian.AppendUint64(dst, w)
	}
	return binary.LittleEndian.AppendUint32(dst, crc32.ChecksumIEEE(dst[start:]))
}

// Decode はバイト列から Filter を作る。形式が正しくなければ ErrCorrupt を返す。
func Decode(b []byte) (*Filter, error) {
	if len(b) < 12 {
		return nil, ErrCorrupt
	}
	body := b[:len(b)-4]
	if crc32.ChecksumIEEE(body) != binary.LittleEndian.Uint32(b[len(b)-4:]) {
		return nil, ErrCorrupt
	}
	k := binary.LittleEndian.Uint32(body[0:])
	nwords := binary.LittleEndian.Uint32(body[4:])
	if k == 0 || nwords == 0 || uint64(len(body)-8) != uint64(nwords)*8 {
		return nil, ErrCorrupt
	}
	f := &Filter{k: k, words: make([]uint64, nwords)}
	for i := range f.words {
		f.words[i] = binary.LittleEndian.Uint64(body[8+i*8:])
	}
	return f, nil
}

// positions は、ハッシュ h から k 個のビットの位置を順に fn に渡す。fn が false を返したら止める。
func (f *Filter) positions(h uint64, fn func(i uint64) bool) {
	h1, h2 := h&0xffffffff, (h>>32)|1
	m := f.m()
	for i := range uint64(f.k) {
		if !fn((h1 + i*h2) % m) {
			return
		}
	}
}

func (f *Filter) add(h uint64) {
	f.positions(h, func(i uint64) bool {
		f.words[i>>6] |= 1 << (i & 63)
		return true
	})
}
