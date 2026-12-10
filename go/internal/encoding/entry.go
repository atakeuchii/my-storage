package encoding

import "github.com/atakeuchii/my-storage/go/internal/base"

// AppendEntry は e を [kind 1B][keyLen][key][valLen][value] の形で dst の末尾に足す。
// kind が KindDelete のとき valLen と value は書かない。
// WAL のレコードの中身と、SSTable のブロックの中のエントリで共通の形式。（Day 6-B で実装）
func AppendEntry(dst []byte, e base.Entry) []byte { return dst }

// DecodeEntry は p の先頭から1エントリを読み、Entry と消費したバイト数を返す。
// 形式が正しくなければ ErrCorrupt を返す（p は CRC で照合済みである前提）。
// 返す Entry の Key / Value は p の一部を指している（コピーしない）。（Day 6-B で実装）
func DecodeEntry(p []byte) (e base.Entry, n int, err error) {
	return base.Entry{}, 0, ErrCorrupt
}
