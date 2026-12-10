// sstdemo は、小さな SSTable をファイルに書き出して、中身を hexdump で確かめるためのプログラム。
//
//	sstdemo <path>
package main

import (
	"fmt"
	"os"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/sstable"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: sstdemo <path>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(path string) error {
	// キー順に並べた5件（d は tombstone）
	entries := []base.Entry{
		{Key: []byte("a"), Value: []byte("1"), Kind: base.KindPut},
		{Key: []byte("b"), Value: []byte("22"), Kind: base.KindPut},
		{Key: []byte("c"), Value: []byte("333"), Kind: base.KindPut},
		{Key: []byte("d"), Kind: base.KindDelete},
		{Key: []byte("e"), Value: []byte("55555"), Kind: base.KindPut},
	}

	// 1. ファイルを作る（Writer はファイルを作らないので、呼び出し側の仕事）
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// 2. ブロックの大きさを 16 バイトにして、ブロックが2つに分かれるようにする
	w := sstable.NewWriter(f, 16)
	for _, e := range entries {
		if err := w.Add(e); err != nil {
			return err
		}
	}
	if err := w.Finish(); err != nil {
		return err
	}

	// 3. ディスクまで確定させる
	if err := f.Sync(); err != nil {
		return err
	}

	info, err := f.Stat()
	if err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, info.Size())
	return nil
}
