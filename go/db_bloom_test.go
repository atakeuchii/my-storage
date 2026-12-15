package storage

import (
	"fmt"
	"testing"
)

// TestBloomReducesReads は、SSTable が多数あるときに、無いキーの Get がほとんどブロックを読まないことを確かめる。
func TestBloomReducesReads(t *testing.T) {
	db, err := Open(t.TempDir(), WithFlushThreshold(4096), WithSyncEvery(0))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	// 1. 約 20 枚の SSTable ができるまで書く（1件 16 バイト × 256 件 ≒ 4KB ごとに flush）
	for i := range 5_000 {
		if err := db.Put(fmt.Appendf(nil, "key%08d", i), []byte("value")); err != nil {
			t.Fatal(err)
		}
	}
	tables := db.Stats().Tables
	if tables < 10 {
		t.Fatalf("SSTable が %d 枚しかない（テストの前提が崩れている）", tables)
	}

	// 2. どこにも無いキーを 1,000 回 Get する（キーの範囲の内側なので、Bloom が無ければ毎回読む）
	const queries = 1000
	before := db.Stats()
	for i := range queries {
		if _, ok := mustGet(t, db, fmt.Sprintf("key%08dx", i*5)); ok {
			t.Fatal("無いはずのキーが見つかった")
		}
	}
	after := db.Stats()

	reads := after.BlockReads - before.BlockReads
	skips := after.BloomSkips - before.BloomSkips
	t.Logf("SSTable %d 枚 × 無いキー %d 回 = %d 回の問い合わせ → 読んだ %d 回、飛ばした %d 回",
		tables, queries, tables*queries, reads, skips)

	// Bloom filter が無ければ、キーの範囲が重なる SSTable のブロックを毎回読む。
	// 偽陽性率は約 1% なので、問い合わせ全体の 3% を超えて読んでいたらおかしい。
	if reads > int64(tables*queries)*3/100 {
		t.Errorf("読んだ回数 %d：Bloom filter が効いていない", reads)
	}
	if skips < int64(tables*queries)*90/100 {
		t.Errorf("飛ばした回数 %d：Bloom filter でほとんどの SSTable を飛ばせるはず", skips)
	}
}
