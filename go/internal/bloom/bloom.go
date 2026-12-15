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

import "errors"

// BitsPerKey は、1キーあたりに用意するビット列の長さ（偽陽性率 約 0.82%）。
const BitsPerKey = 10

// ErrCorrupt は、バイト列が Bloom filter の形式どおりでないことを表す。
var ErrCorrupt = errors.New("bloom: corrupt filter")

// Hash はキーの 64 ビットハッシュ（FNV-1a）を返す。どのプロセスで計算しても同じ値になる。
func Hash(key []byte) uint64 { return 0 }

// Filter は Bloom filter 本体。
type Filter struct {
	k     uint32
	words []uint64
}

// Build は、キーのハッシュの一覧から Filter を作る。
func Build(hashes []uint64, bitsPerKey int) *Filter {
	return &Filter{k: 1, words: make([]uint64, 1)}
}

// m はビット列の長さ（ビット数）。
func (f *Filter) m() uint64 {
	return uint64(len(f.words)) * 64
}

// MayContain は、ハッシュ h のキーが「あるかもしれない」なら true、「絶対に無い」なら false を返す。
// （Day 8-B で実装。仮実装は常に「あるかもしれない」＝ Bloom filter が無いのと同じ安全な答え）
func (f *Filter) MayContain(h uint64) bool { return true }

// AppendTo は Filter をバイト列にして dst の末尾に足す。
func (f *Filter) AppendTo(dst []byte) []byte { return dst }

// Decode はバイト列から Filter を作る。形式が正しくなければ ErrCorrupt を返す。
func Decode(b []byte) (*Filter, error) { return nil, ErrCorrupt }
