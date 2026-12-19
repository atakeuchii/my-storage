// Package manifest は、有効な SSTable の集合を記録する台帳（MANIFEST）を読み書きする。
package manifest

import "errors"

// FileName は台帳のファイル名。
const FileName = "MANIFEST"

// CurrentVersion は台帳の形式のバージョン。
const CurrentVersion = 1

// ErrCorrupt は、台帳が読めない（JSON が壊れている、知らないバージョン）ことを表す。
var ErrCorrupt = errors.New("manifest: corrupt")

// Manifest は台帳の中身。
type Manifest struct {
	Version     int      `json:"version"`
	NextFileNum uint64   `json:"nextFileNum"` // 次に使うファイル番号
	LogNum      uint64   `json:"logNum"`      // これより小さい番号の WAL は flush 済み
	Tables      []uint64 `json:"tables"`      // 有効な SSTable の番号。tables[0] が一番新しい
}

// Load は dir の台帳を読む。台帳が無ければ (Manifest{}, false, nil) を返す。
func Load(dir string) (Manifest, bool, error) {
	return Manifest{}, false, nil // TODO(Day 9-B)
}

// Save は m を dir の台帳として原子的に書く（.tmp → fsync → rename → ディレクトリの fsync）。
func Save(dir string, m Manifest) error {
	return errors.New("manifest: Save not implemented") // TODO(Day 9-B)
}
