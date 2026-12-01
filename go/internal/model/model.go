// Package model は、テストで DB と比べるための参照モデル。
// 遅くてもいいので、明らかに正しいことを優先する。この先も素朴な形のまま変えない。
package model

import (
	"bytes"
	"slices"
)

// KV は Scan が返す1件分のキーと値。
type KV struct {
	Key   []byte
	Value []byte
}

// Model は map を使った素朴な KV ストア。
type Model struct {
	m map[string][]byte
}

// New は空の Model を返す。
func New() *Model {
	return &Model{m: make(map[string][]byte)}
}

// Put は key に value を保存する。
func (md *Model) Put(key, value []byte) {
	md.m[string(key)] = bytes.Clone(value)
}

// Get は key の値を返す。無ければ ok=false。
func (md *Model) Get(key []byte) (value []byte, ok bool) {
	v, ok := md.m[string(key)]
	if !ok {
		return nil, false
	}
	return bytes.Clone(v), true
}

// Delete は key を削除する。
func (md *Model) Delete(key []byte) {
	delete(md.m, string(key))
}

// Scan は [start, end) の範囲のキーと値をキー順に返す。
// start / end が nil なら、その側は端まで。
func (md *Model) Scan(start, end []byte) []KV {
	s, e := string(start), string(end)

	var keys []string
	for k := range md.m {
		if start != nil && k < s {
			continue
		}
		if end != nil && k >= e {
			continue
		}
		keys = append(keys, k)
	}
	slices.Sort(keys)

	result := make([]KV, 0, len(keys))
	for _, k := range keys {
		result = append(result, KV{Key: []byte(k), Value: bytes.Clone(md.m[k])})
	}
	return result
}
