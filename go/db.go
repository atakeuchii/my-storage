package storage

import (
	"bytes"
	"errors"
	"slices"
)

// ErrNotFound は、キーが存在しないときに Get が返すエラー。
var ErrNotFound = errors.New("storage: not found")

// KV は Scan が返す1件分のキーと値。
type KV struct {
	Key   []byte
	Value []byte
}

// DB はストレージエンジン本体。
type DB struct {
	dir  string
	opts options
	m    map[string][]byte // Day 1 は素朴な map。Day 2 で skiplist に置き換える
}

// Open は dir を保存先とする DB を開く。
func Open(dir string, opts ...Option) (*DB, error) {
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}
	return &DB{
		dir:  dir,
		opts: o,
		m:    make(map[string][]byte),
	}, nil
}

// Put は key に value を保存する。
func (db *DB) Put(key, value []byte) error {
	// string(key) の変換でキーはコピーされる。値は Clone でコピーする。
	db.m[string(key)] = bytes.Clone(value)
	return nil
}

// Get は key の値を返す。無ければ ErrNotFound を返す。
func (db *DB) Get(key []byte) ([]byte, error) {
	v, ok := db.m[string(key)]
	if !ok {
		return nil, ErrNotFound
	}
	return bytes.Clone(v), nil
}

// Delete は key を削除する。
func (db *DB) Delete(key []byte) error {
	delete(db.m, string(key))
	return nil
}

// Scan は [start, end) の範囲のキーと値をキー順に返す。
// start / end が nil なら、その側は端まで。
func (db *DB) Scan(start, end []byte) ([]KV, error) {
	s, e := string(start), string(end)

	// 1. 範囲内のキーを集める（map の順番はバラバラ）
	var keys []string
	for k := range db.m {
		if start != nil && k < s {
			continue
		}
		if end != nil && k >= e {
			continue
		}
		keys = append(keys, k)
	}

	// 2. 毎回ソートする（ここが Day 2 の改善対象）
	slices.Sort(keys)

	// 3. コピーして返す
	result := make([]KV, 0, len(keys))
	for _, k := range keys {
		result = append(result, KV{Key: []byte(k), Value: bytes.Clone(db.m[k])})
	}
	return result, nil
}

// Close は DB を閉じる。Day 1 は何もしない。
func (db *DB) Close() error {
	return nil
}
