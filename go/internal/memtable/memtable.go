// Package memtable は、メモリ上のソート済み構造（skiplist）。
//
// 渡された key / value のスライスはそのまま保持する（コピーしない）。
// コピーは呼び出し側（DB）の責任。
package memtable

import (
	"bytes"
	"math/rand/v2"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// maxHeight はノードの高さの上限（LevelDB と同じ 12）。
const maxHeight = 12

// node は skiplist の1ノード。
type node struct {
	entry base.Entry
	next  []*node // next[i] は高さ i の段での次のノード。len(next) がこのノードの高さ
}

// Memtable はキー順に並んだエントリの集合。
type Memtable struct {
	head   *node // 番兵。キーを持たず、高さは常に maxHeight
	height int   // 今いちばん高いノードの高さ（1 以上）
	length int   // エントリ数（tombstone を含む）
	size   int   // キーと値のバイト数の合計
}

// New は空の Memtable を返す。
func New() *Memtable {
	return &Memtable{
		head:   &node{next: make([]*node, maxHeight)},
		height: 1,
	}
}

// findGreaterOrEqual は key 以上の最初のノードを返す。無ければ nil。
func (m *Memtable) findGreaterOrEqual(key []byte) *node {
	x := m.head
	for i := m.height - 1; i >= 0; i-- {
		for x.next[i] != nil && bytes.Compare(x.next[i].entry.Key, key) < 0 {
			x = x.next[i]
		}
	}
	return x.next[0]
}

// randomHeight は新しいノードの高さを決める。1 から始めて、1/4 の確率で1段ずつ伸ばす。
func randomHeight() int {
	h := 1
	for h < maxHeight && rand.IntN(4) == 0 {
		h++
	}
	return h
}

// set は key のエントリを書き込む。同じキーがあれば上書きする。
func (m *Memtable) set(key, value []byte, kind base.Kind) {
	var prev [maxHeight]*node
	x := m.head
	for i := m.height - 1; i >= 0; i-- {
		for x.next[i] != nil && bytes.Compare(x.next[i].entry.Key, key) < 0 {
			x = x.next[i]
		}
		prev[i] = x
	}

	if n := x.next[0]; n != nil && bytes.Equal(n.entry.Key, key) {
		m.size += len(value) - len(n.entry.Value)
		n.entry.Value = value
		n.entry.Kind = kind
		return
	}

	h := randomHeight()

	if h > m.height {
		for i := m.height; i < h; i++ {
			prev[i] = m.head
		}
		m.height = h
	}

	n := &node{
		entry: base.Entry{Key: key, Value: value, Kind: kind},
		next:  make([]*node, h),
	}

	for i := 0; i < h; i++ {
		n.next[i] = prev[i].next[i]
		prev[i].next[i] = n
	}

	m.length++
	m.size += len(key) + len(value)
}

// Put は key に value を書き込む。同じキーがあれば上書きする。
func (m *Memtable) Put(key, value []byte) {
	m.set(key, value, base.KindPut)
}

// Delete は key の tombstone を書き込む。key が無くても書き込む。
func (m *Memtable) Delete(key []byte) {
	m.set(key, nil, base.KindDelete)
}

// Get は key のエントリを返す。この memtable に無ければ ok=false。
// tombstone が見つかった場合は ok=true で Kind が KindDelete。
func (m *Memtable) Get(key []byte) (e base.Entry, ok bool) {
	x := m.findGreaterOrEqual(key)
	if x != nil && bytes.Equal(x.entry.Key, key) {
		return x.entry, true
	}
	return base.Entry{}, false
}

// Scan は [start, end) の範囲のエントリを、tombstone も含めてキー順に返す。
// start / end が nil なら、その側は端まで。
func (m *Memtable) Scan(start, end []byte) []base.Entry {
	var x *node
	if start == nil {
		x = m.head.next[0]
	} else {
		x = m.findGreaterOrEqual(start)
	}

	var result []base.Entry
	for x != nil {
		if end != nil && bytes.Compare(x.entry.Key, end) >= 0 {
			break
		}
		result = append(result, x.entry)
		x = x.next[0]
	}
	return result
}

// Len はエントリ数（tombstone を含む）を返す。
func (m *Memtable) Len() int { return m.length }

// ApproxSize は、保持しているキーと値のバイト数の合計を返す。
func (m *Memtable) ApproxSize() int { return m.size }
