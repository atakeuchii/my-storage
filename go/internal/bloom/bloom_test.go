package bloom

import (
	"errors"
	"fmt"
	"testing"
)

// buildKeys は "key%06d" の n 件で Filter を作る。
func buildKeys(n int) *Filter {
	hashes := make([]uint64, 0, n)
	for i := range n {
		hashes = append(hashes, Hash(fmt.Appendf(nil, "key%06d", i)))
	}
	return Build(hashes, BitsPerKey)
}

// ---- ハッシュはどのプロセスでも同じ値（maphash ではダメな理由）----

func TestHashIsStable(t *testing.T) {
	// FNV-1a 64 ビットの "a" と "" の値は、仕様で決まっている
	tests := []struct {
		key  string
		want uint64
	}{
		{key: "", want: 0xcbf29ce484222325},
		{key: "a", want: 0xaf63dc4c8601ec8c},
	}
	for _, tt := range tests {
		if got := Hash([]byte(tt.key)); got != tt.want {
			t.Errorf("Hash(%q) = %#x, want %#x", tt.key, got, tt.want)
		}
	}
}

// ---- 大きさ：1キーあたり 10 ビット、k = 7 ----

func TestBuildSize(t *testing.T) {
	f := buildKeys(4096)
	if got := f.m(); got != 40960 {
		t.Errorf("m = %d ビット, want 40960（4096 件 × 10 ビット）", got)
	}
	if f.k != 7 {
		t.Errorf("k = %d, want 7", f.k)
	}
}

// ---- 偽陰性は起きない ----

func TestNoFalseNegatives(t *testing.T) {
	const n = 10_000
	f := buildKeys(n)
	for i := range n {
		key := fmt.Appendf(nil, "key%06d", i)
		if !f.MayContain(Hash(key)) {
			t.Fatalf("登録した %s が「絶対に無い」と判定された", key)
		}
	}
}

// ---- 偽陽性率は理論値（約 0.82%）の近く ----

func TestFalsePositiveRate(t *testing.T) {
	const n, queries = 10_000, 100_000
	f := buildKeys(n)

	fp := 0
	for i := range queries {
		if f.MayContain(Hash(fmt.Appendf(nil, "other%06d", i))) { // 登録していないキー
			fp++
		}
	}
	rate := float64(fp) / queries * 100
	t.Logf("偽陽性率 = %.3f%%（%d / %d）", rate, fp, queries)
	if rate < 0.4 || rate > 1.6 {
		t.Errorf("偽陽性率 %.3f%% が、理論値 0.82%% から離れすぎている", rate)
	}
}

// ---- 空の Filter は、何に対しても「絶対に無い」 ----

func TestEmpty(t *testing.T) {
	f := Build(nil, BitsPerKey)
	if f.MayContain(Hash([]byte("anything"))) {
		t.Error("空の Filter が「あるかもしれない」と答えた")
	}
}

// ---- バイト列にして戻しても、同じ答えを返す ----

func TestEncodeDecode(t *testing.T) {
	f := buildKeys(1000)
	b := f.AppendTo(nil)
	if want := 4 + 4 + len(f.words)*8 + 4; len(b) != want {
		t.Fatalf("長さ = %d, want %d", len(b), want)
	}

	g, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2000 { // 登録したキーと、していないキーの両方で答えが一致する
		h := Hash(fmt.Appendf(nil, "key%06d", i))
		if f.MayContain(h) != g.MayContain(h) {
			t.Fatalf("key%06d: 元と復元後で答えが違う", i)
		}
	}

	t.Run("1バイト化けた → ErrCorrupt", func(t *testing.T) {
		broken := append([]byte(nil), b...)
		broken[10] ^= 0xff
		if _, err := Decode(broken); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("err = %v, want ErrCorrupt", err)
		}
	})
	t.Run("短すぎる → ErrCorrupt", func(t *testing.T) {
		if _, err := Decode(b[:8]); !errors.Is(err, ErrCorrupt) {
			t.Fatalf("err = %v, want ErrCorrupt", err)
		}
	})
}
