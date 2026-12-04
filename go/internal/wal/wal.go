// Package wal は Write-Ahead Log への追記を行う。
package wal

import (
	"os"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// Writer は WAL ファイルへの追記を行う。
type Writer struct {
	f         *os.File
	syncEvery int // 1: 毎回 fsync / N: N 件ごと / 0: fsync しない
	pending   int // 前回の fsync から追記した件数
	buf       []byte
	syncs     int // fsync した回数（テスト用）
}

// Create は path に WAL を作る（既にあれば末尾に追記する）。
func Create(path string, syncEvery int) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &Writer{f: f, syncEvery: syncEvery}, nil
}

// Append は e を1レコードとして追記する。
// OS への書き込み（write）は毎回行い、fsync は syncEvery に従う。
func (w *Writer) Append(e base.Entry) error {
	w.buf = encoding.AppendRecord(w.buf[:0], e)
	if _, err := w.f.Write(w.buf); err != nil {
		return err
	}
	w.pending++
	if w.syncEvery > 0 && w.pending >= w.syncEvery {
		return w.Sync()
	}
	return nil
}

// Sync は OS のキャッシュにある内容をディスクに書き出す（fsync）。
func (w *Writer) Sync() error {
	if err := w.f.Sync(); err != nil {
		return err
	}
	w.pending = 0
	w.syncs++
	return nil
}

// Close は未 fsync の分を fsync してから閉じる。
func (w *Writer) Close() error {
	if w.pending > 0 {
		if err := w.Sync(); err != nil {
			w.f.Close()
			return err
		}
	}
	return w.f.Close()
}
