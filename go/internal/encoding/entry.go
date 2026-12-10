package encoding

import (
	"encoding/binary"

	"github.com/atakeuchii/my-storage/go/internal/base"
)

// AppendEntry は e を [kind 1B][keyLen][key][valLen][value] の形で dst の末尾に足す。
// kind が KindDelete のとき valLen と value は書かない。
// WAL のレコードの中身と、SSTable のブロックの中のエントリで共通の形式。（Day 6-B で実装）
func AppendEntry(dst []byte, e base.Entry) []byte {
	dst = append(dst, byte(e.Kind))
	dst = binary.AppendUvarint(dst, uint64(len(e.Key)))
	dst = append(dst, e.Key...)
	if e.Kind == base.KindPut {
		dst = binary.AppendUvarint(dst, uint64(len(e.Value)))
		dst = append(dst, e.Value...)
	}
	return dst
}

// DecodeEntry は p の先頭から1エントリを読み、Entry と消費したバイト数を返す。
// 形式が正しくなければ ErrCorrupt を返す（p は CRC で照合済みである前提）。
// 返す Entry の Key / Value は p の一部を指している（コピーしない）。（Day 6-B で実装）
func DecodeEntry(p []byte) (e base.Entry, n int, err error) {
	if len(p) < minPayload {
		return base.Entry{}, 0, ErrCorrupt
	}
	kind := base.Kind(p[0])
	if kind != base.KindDelete && kind != base.KindPut {
		return base.Entry{}, 0, ErrCorrupt
	}
	rest := p[1:]

	key, rest, ok := readBytes(rest)
	if !ok {
		return base.Entry{}, 0, ErrCorrupt
	}
	var value []byte
	if kind == base.KindPut {
		value, rest, ok = readBytes(rest)
		if !ok {
			return base.Entry{}, 0, ErrCorrupt
		}
	}
	return base.Entry{Key: key, Value: value, Kind: kind}, len(p) - len(rest), nil
}
