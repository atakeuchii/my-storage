package sstable

import (
	"os"
	"path/filepath"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// TempSuffix は書き出し中の一時ファイルに付ける接尾辞。
const TempSuffix = ".tmp"

// WriteFile は entries（キー順）を path の SSTable として書き出す。
// 一時ファイルに書いて fsync してから rename し、最後にディレクトリを fsync する。
// そのため、途中で落ちても path に書きかけのファイルが見えることはない。
func WriteFile(path string, blockSize int, entries []base.Entry) error {
	tmp := path + TempSuffix
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(tmp)
		}
	}()

	// 一時ファイルに書く
	w := NewWriter(f, blockSize)
	for _, e := range entries {
		if err = w.Add(e); err != nil {
			return err
		}
	}
	if err = w.Finish(); err != nil {
		return err
	}

	// fsyncして閉じる
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}

	// 本来の名前に変え、fsyncして名前の変更をディスクに確定させる
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(path))
}

// SyncDir はディレクトリを fsync する（ファイルの作成・名前の変更・削除を確定させる）。
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
