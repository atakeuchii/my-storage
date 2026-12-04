package storage

import (
	"fmt"
	"testing"
)

// BenchmarkScan は、DB の件数を変えながら「10件だけ返す Scan」の時間を測る。
func BenchmarkScan(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			// 準備：n 件 Put する（計測の外）。fsync の時間を混ぜないよう syncEvery=0
			db, err := Open(b.TempDir(), WithSyncEvery(0))
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			for i := range n {
				key := fmt.Appendf(nil, "key%08d", i)
				if err := db.Put(key, []byte("value")); err != nil {
					b.Fatal(err)
				}
			}

			// 真ん中あたりの 10 件の範囲
			start := fmt.Appendf(nil, "key%08d", n/2)
			end := fmt.Appendf(nil, "key%08d", n/2+10)

			// 計測：b.Loop() の中だけが測られる
			for b.Loop() {
				kvs, err := db.Scan(start, end)
				if err != nil {
					b.Fatal(err)
				}
				if len(kvs) != 10 {
					b.Fatalf("got %d entries, want 10", len(kvs))
				}
			}
		})
	}
}

// BenchmarkPut は、WAL の fsync の間隔を変えながら1回の Put の時間を測る。
func BenchmarkPut(b *testing.B) {
	for _, syncEvery := range []int{1, 100, 0} {
		b.Run(fmt.Sprintf("syncEvery=%d", syncEvery), func(b *testing.B) {
			db, err := Open(b.TempDir(), WithSyncEvery(syncEvery))
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()

			value := []byte("value")
			i := 0
			for b.Loop() {
				key := fmt.Appendf(nil, "key%08d", i)
				if err := db.Put(key, value); err != nil {
					b.Fatal(err)
				}
				i++
			}
		})
	}
}
