package storage

import (
	"fmt"
	"testing"
)

// BenchmarkScan は、DB の件数を変えながら「10件だけ返す Scan」の時間を測る。
func BenchmarkScan(b *testing.B) {
	for _, n := range []int{1_000, 10_000, 100_000} {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			db, err := Open("unused")
			if err != nil {
				b.Fatal(err)
			}
			for i := range n {
				key := fmt.Appendf(nil, "key%08d", i)
				if err := db.Put(key, []byte("value")); err != nil {
					b.Fatal(err)
				}
			}

			start := fmt.Appendf(nil, "key%08d", n/2)
			end := fmt.Appendf(nil, "key%08d", n/2+10)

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
