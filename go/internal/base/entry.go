// Package base は、各層で共有する最小限の型を置く最下層のパッケージ。
package base

// Kind はエントリの種類。
type Kind uint8

const (
	// KindDelete は削除（tombstone）。ゼロ値なので、Kind を書き忘れると削除として扱われる。
	KindDelete Kind = iota
	// KindPut は値の書き込み。
	KindPut
)

// Entry は1件分のキー・値・種類。KindDelete のとき Value は使わない。
type Entry struct {
	Key   []byte
	Value []byte
	Kind  Kind
}
