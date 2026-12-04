// Package encoding は、レコード（1件の Entry）とバイト列の相互変換を行う純粋な層。
//
// レコードの形式（整数はすべて uvarint、crc32 はリトルエンディアン）：
//
//	[crc32 4B][len][kind 1B][keyLen][key][valLen][value]
//	          └──────────── crc32 の計算範囲 ──────────┘
//
// len は kind 以降の中身のバイト数。kind が KindDelete のとき valLen と value は書かない。
package encoding

import (
	"encoding/binary"
	"errors"
	"hash/crc32"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

var (
	// ErrTruncated は、バイト列が途中で終わっていてレコードを読み切れないことを表す。
	ErrTruncated = errors.New("encoding: truncated record")
	// ErrCorrupt は、バイト列は足りているが中身が正しくないことを表す。
	ErrCorrupt = errors.New("encoding: corrupt record")
)

// minPayload は中身の最小バイト数（kind 1B + keyLen 1B）。
const minPayload = 2

// AppendRecord は e をレコードにして dst の末尾に追記したスライスを返す。
func AppendRecord(dst []byte, e base.Entry) []byte {
	// 中身を組み立てる
	var payload []byte
	payload = append(payload, byte(e.Kind))
	payload = binary.AppendUvarint(payload, uint64(len(e.Key)))
	payload = append(payload, e.Key...)
	if e.Kind != base.KindDelete {
		payload = binary.AppendUvarint(payload, uint64(len(e.Value)))
		payload = append(payload, e.Value...)
	}

	// [len][中身] を作り、その CRC を計算する
	var body []byte
	body = binary.AppendUvarint(body, uint64(len(payload)))
	body = append(body, payload...)
	crc := crc32.ChecksumIEEE(body)

	// [crc][len][中身] を dst に追記する
	dst = binary.LittleEndian.AppendUint32(dst, crc)
	return append(dst, body...)
}

// DecodeRecord は buf の先頭から1レコードを読み、Entry と消費したバイト数を返す。
// 返す Entry の Key / Value は buf の一部を指している（コピーしない）。
func DecodeRecord(buf []byte) (e base.Entry, n int, err error) {
	// ヘッダ: crcとlen
	if len(buf) < 4 {
		return base.Entry{}, 0, ErrTruncated
	}
	stored := binary.LittleEndian.Uint32(buf)
	length, ln := binary.Uvarint(buf[4:])
	if ln == 0 {
		return base.Entry{}, 0, ErrTruncated
	}
	if ln < 0 {
		return base.Entry{}, 0, ErrCorrupt
	}
	if length > uint64(len(buf)-4-ln) {
		return base.Entry{}, 0, ErrTruncated
	}
	end := 4 + ln + int(length)

	// CRCを照合する
	if crc32.ChecksumIEEE(buf[4:end]) != stored {
		return base.Entry{}, 0, ErrCorrupt
	}

	// 解読
	p := buf[4+ln : end]
	if len(p) < minPayload {
		return base.Entry{}, 0, ErrCorrupt
	}
	kind := base.Kind(p[0])
	if kind != base.KindDelete && kind != base.KindPut {
		return base.Entry{}, 0, ErrCorrupt
	}
	p = p[1:]

	key, p, ok := readBytes(p)
	if !ok {
		return base.Entry{}, 0, ErrCorrupt
	}
	var value []byte
	if kind == base.KindPut {
		value, p, ok = readBytes(p)
		if !ok {
			return base.Entry{}, 0, ErrCorrupt
		}
	}
	if len(p) != 0 {
		return base.Entry{}, 0, ErrCorrupt
	}
	return base.Entry{Key: key, Value: value, Kind: kind}, end, nil
}

// readBytes は p の先頭から [uvarint 長さ][バイト列] を読み、バイト列と残りを返す。
func readBytes(p []byte) (b, rest []byte, ok bool) {
	l, n := binary.Uvarint(p)
	if n <= 0 || l > uint64(len(p)-n) {
		return nil, nil, false
	}
	return p[n : n+int(l)], p[n+int(l):], true
}
