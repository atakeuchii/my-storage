package storage

import (
	"bytes"
	"errors"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/memtable"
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
	mem  *memtable.Memtable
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
		mem:  memtable.New(),
	}, nil
}

// Put は key に value を保存する。
func (db *DB) Put(key, value []byte) error {
	// string(key) の変換でキーはコピーされる。値は Clone でコピーする。
	db.mem.Put(bytes.Clone(key), bytes.Clone(value))
	return nil
}

// Get は key の値を返す。無ければ ErrNotFound を返す。
func (db *DB) Get(key []byte) ([]byte, error) {
	e, ok := db.mem.Get(key)
	if !ok || e.Kind == base.KindDelete {
		return nil, ErrNotFound
	}
	return bytes.Clone(e.Value), nil
}

// Delete は key を削除する。
func (db *DB) Delete(key []byte) error {
	db.mem.Delete(bytes.Clone(key))
	return nil
}

// Scan は [start, end) の範囲のキーと値をキー順に返す。
// start / end が nil なら、その側は端まで。
func (db *DB) Scan(start, end []byte) ([]KV, error) {
	var result []KV
	for _, e := range db.mem.Scan(start, end) {
		if e.Kind == base.KindDelete {
			continue
		}
		result = append(result, KV{Key: bytes.Clone(e.Key), Value: bytes.Clone(e.Value)})
	}
	return result, nil
}

// Close は DB を閉じる。Day 1 は何もしない。
func (db *DB) Close() error {
	return nil
}
