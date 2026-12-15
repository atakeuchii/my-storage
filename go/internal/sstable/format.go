// Package sstable は、ソート済みの不変ファイル（SSTable）の読み書きを行う。
//
// ファイルの形式（整数は uvarint、固定長の欄と crc32 はリトルエンディアン）：
//
//	[ブロック 0][ブロック 1]…[ブロック n-1][Bloom filter][インデックス][フッター 52B]
//
//	ブロック     = エントリ…（encoding.AppendEntry の形式を並べたもの）[crc32 4B]
//	Bloom filter = bloom.Filter.AppendTo の形式（全キーを登録。tombstone も含む）
//	インデックス = [ブロック数][lastKeyLen][lastKey][offset][length]…[crc32 4B]
//	               offset / length は、そのブロックの位置と長さ（末尾の crc32 を含む）
//	フッター     = [indexOffset 8B][indexLength 8B][bloomOffset 8B][bloomLength 8B]
//	               [entryCount 8B][version 4B]["GOSSTBL1" 8B]
package sstable

import "errors"

const (
	// FooterSize はフッターのバイト数。
	FooterSize = 8 + 8 + 8 + 8 + 8 + 4 + 8
	// Version は今の形式の番号。
	Version = 1
	// Magic はフッターの最後に置く印。
	Magic = "GOSSTBL1"
	// DefaultBlockSize はブロックの大きさの目安（この大きさを超えたら次のブロックへ）。
	DefaultBlockSize = 4096
)

// ErrOutOfOrder は、Add にキーが昇順（同じキーの重複なし）で渡されなかったことを表す。
var ErrOutOfOrder = errors.New("sstable: keys must be added in strictly increasing order")
