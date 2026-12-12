package sstable

import "github.com/atakeuchii/my-storage/go/internal/base"

// TempSuffix は書き出し中の一時ファイルに付ける接尾辞。
const TempSuffix = ".tmp"

// WriteFile は entries（キー順）を path の SSTable として書き出す。
// 一時ファイルに書いて fsync してから rename し、最後にディレクトリを fsync する。
// そのため、途中で落ちても path に書きかけのファイルが見えることはない。
func WriteFile(path string, blockSize int, entries []base.Entry) error {
	return errNotImplemented
}

// SyncDir はディレクトリを fsync する（ファイルの作成・名前の変更・削除を確定させる）。
func SyncDir(dir string) error { return nil }
