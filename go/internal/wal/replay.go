package wal

import (
	"errors"
	"io/fs"
	"os"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// ReplayResult はリプレイの結果。
type ReplayResult struct {
	Records      int   // 読めたレコードの件数
	GoodBytes    int64 // 壊れずに読めたバイト数（ここまでを残す）
	DroppedBytes int64 // 読めなかった末尾のバイト数（切り詰めの対象）
	StopErr      error // 読み終えた理由。nil: 末尾まで読めた / ErrTruncated / ErrCorrupt
}

// Replay は path の WAL を先頭から読み、レコードを1件ずつ fn に渡す。
// 最初に壊れたレコードに当たったら、そこで止める（point-in-time recovery）。
// ファイルが無ければ、何もせず空の結果を返す。
// 返す error はファイルの読み込みに失敗した場合だけで、壊れたレコードはエラーにしない。
// fn に渡す Entry は、このリプレイ専用のバッファを指している（保持してよい）。
func Replay(path string, fn func(e base.Entry)) (ReplayResult, error) {
	// ファイル全体を読む
	buf, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ReplayResult{}, nil
	}
	if err != nil {
		return ReplayResult{}, nil
	}

	// 先頭から1件ずつ読み、壊れたところで止める
	var res ReplayResult
	rest := buf
	for len(rest) > 0 {
		e, n, err := encoding.DecodeRecord(rest)
		if err != nil {
			res.StopErr = err
			break
		}
		fn(e)
		res.Records++
		res.GoodBytes += int64(n)
		rest = rest[n:]
	}

	// 読めなかった末尾のバイト数
	res.DroppedBytes = int64(len(buf)) - res.GoodBytes
	return res, nil
}

// Truncate は path を size バイトに切り詰め、ディスクまで書き出す。
func Truncate(path string, size int64) error {
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := f.Truncate(size); err != nil {
		return err
	}
	return f.Sync()
}
