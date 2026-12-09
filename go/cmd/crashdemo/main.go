// crashdemo は、書き込み中にプロセスを強制終了しても、書いた分が復旧するかを試すためのプログラム。
//
//	crashdemo write <dir> <syncEvery> [flushThreshold]   キーを書き続ける（kill -9 で止める）
//	crashdemo check <dir>               開き直して、復旧の結果と残っている件数を表示する

package main

import (
	"fmt"
	"os"
	"strconv"

	storage "github.com/atakeuchii/my-storage/go"
)

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: crashdemo write <dir> <syncEvery> | crashdemo check <dir>")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "write":
		syncEvery, convErr := strconv.Atoi(os.Args[3])
		if convErr != nil {
			fmt.Fprintln(os.Stderr, "syncEvery は整数で指定してください")
			os.Exit(2)
		}
		flushThreshold := 4 << 20 // 既定値と同じ 4 MiB
		if len(os.Args) >= 5 {
			if flushThreshold, convErr = strconv.Atoi(os.Args[4]); convErr != nil {
				fmt.Fprintln(os.Stderr, "flushThreshold は整数で指定してください")
				os.Exit(2)
			}
		}
		err = write(os.Args[2], syncEvery, flushThreshold)
	case "check":
		err = check(os.Args[2])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func write(dir string, syncEvery, flushThreshold int) error {
	db, err := storage.Open(dir, storage.WithSyncEvery(syncEvery), storage.WithFlushThreshold(flushThreshold))
	if err != nil {
		return err
	}
	// Close は呼ばない（kill -9 で止められる前提）
	for i := 0; ; i++ {
		key := fmt.Appendf(nil, "key%08d", i)
		if err := db.Put(key, []byte("value")); err != nil {
			return err
		}
		if (i+1)%10_000 == 0 {
			fmt.Println("written", i+1)
		}
	}
}

// check は開き直して、復旧の結果と、残っている件数を表示する。
func check(dir string) error {
	db, err := storage.Open(dir)
	if err != nil {
		return err
	}
	defer db.Close()

	r := db.Recovery()
	fmt.Printf("recovery: records=%d dropped=%d reason=%v\n", r.Records, r.DroppedBytes, r.Reason)

	kvs, err := db.Scan(nil, nil)
	if err != nil {
		return err
	}
	fmt.Println("keys:", len(kvs))
	if len(kvs) > 0 {
		fmt.Printf("first=%s last=%s\n", kvs[0].Key, kvs[len(kvs)-1].Key)
	}
	return nil
}
