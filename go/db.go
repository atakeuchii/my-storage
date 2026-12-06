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

// RecoveryInfo は、Open のときに WAL から復元した結果。
type RecoveryInfo struct {
	Records      int   // 復元したレコードの件数
	DroppedBytes int64 // 壊れていたので切り詰めた末尾のバイト数
	Reason       error // 切り詰めた理由（nil なら切り詰めていない）
}

// DB はストレージエンジン本体。
type DB struct {
	dir      string
	opts     options
	mem      *memtable.Memtable
	wal      *wal.Writer
	recovery RecoveryInfo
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
	walPath := filepath.Join(dir, "wal.log")

	// リプレイ：WALを先頭から読み、memtableを復元する
	mem := memtable.New()
	res, err := wal.Replay(walPath, func(e base.Entry) {
		if e.Kind == base.KindPut {
			mem.Put(e.Key, e.Value)
		} else {
			mem.Delete(e.Key)
		}
	})
	if err != nil {
		return nil, err
	}

	// 壊れた末尾があれば切り詰める
	if res.DroppedBytes > 0 {
		if err := wal.Truncate(walPath, res.GoodBytes); err != nil {
			return nil, err
		}
	}

	// 追記用に開く
	w, err := wal.Create(walPath, o.syncEvery)
	if err != nil {
		return nil, err
	}

	return &DB{
		dir:  dir,
		opts: o,
		mem:  mem,
		wal:  w,
		recovery: RecoveryInfo{
			Records:      res.Records,
			DroppedBytes: res.DroppedBytes,
			Reason:       res.StopErr,
		},
	}, nil
}

// Recovery は、Open のときに WAL から復元した結果を返す。
func (db *DB) Recovery() RecoveryInfo {
	return db.recovery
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
