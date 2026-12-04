package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/memtable"
	"github.com/atakeuchii/my-storage/go/internal/wal"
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
	wal  *wal.Writer
}

// Open は dir を保存先とする DB を開く。
func Open(dir string, opts ...Option) (*DB, error) {
	o := defaultOptions()
	for _, opt := range opts {
		opt(&o)
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	w, err := wal.Create(filepath.Join(dir, "wal.log"), o.syncEvery)
	if err != nil {
		return nil, err
	}

	return &DB{
		dir:  dir,
		opts: o,
		mem:  memtable.New(),
		wal:  w,
	}, nil
}

// Put は key に value を保存する。
func (db *DB) Put(key, value []byte) error {
	// memtable はスライスをそのまま保持するので、ここでキーも値もコピーする
	k, v := bytes.Clone(key), bytes.Clone(value)

	// 先に WAL に書く（書けなければ memtable には反映しない）
	if err := db.wal.Append(base.Entry{Key: k, Value: v, Kind: base.KindPut}); err != nil {
		return err
	}

	// その後memtableに反映する
	db.mem.Put(k, v)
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
	k := bytes.Clone(key)
	if err := db.wal.Append(base.Entry{Key: k, Kind: base.KindDelete}); err != nil {
		return err
	}
	db.mem.Delete(k)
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
	return db.wal.Close()
}
