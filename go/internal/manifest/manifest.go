// Package manifest は、有効な SSTable の集合を記録する台帳（MANIFEST）を読み書きする。
package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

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
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, os.ErrNotExist) {
		return Manifest{}, false, nil
	}
	if err != nil {
		return Manifest{}, false, err
	}

	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, false, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	if m.Version != CurrentVersion {
		return Manifest{}, false, fmt.Errorf("%w: unknown version %d", ErrCorrupt, m.Version)
	}
	return m, true, nil
}

// Save は m を dir の台帳として原子的に書く（.tmp → fsync → rename → ディレクトリの fsync）。
// 途中で落ちても、MANIFEST は古い中身か新しい中身のどちらかになる。
func Save(dir string, m Manifest) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	b = append(b, '\n')

	path := filepath.Join(dir, FileName)
	tmp := path + ".tmp"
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

	if _, err = f.Write(b); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(dir)
}

// syncDir はディレクトリを fsync して、rename（ファイル名の変更）をディスクに確定させる。
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
