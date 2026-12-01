package memtable

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/model"
)

// ---- Get / Put / Delete ----

func TestGet(t *testing.T) {
	tests := []struct {
		name     string
		ops      func(m *Memtable)
		key      string
		wantOK   bool
		wantKind base.Kind
		wantVal  string
	}{
		{
			name:   "空の memtable には何も無い",
			ops:    func(m *Memtable) {},
			key:    "a",
			wantOK: false,
		},
		{
			name:     "Put したものが見つかる",
			ops:      func(m *Memtable) { m.Put([]byte("a"), []byte("1")) },
			key:      "a",
			wantOK:   true,
			wantKind: base.KindPut,
			wantVal:  "1",
		},
		{
			name: "上書きすると新しい値になる",
			ops: func(m *Memtable) {
				m.Put([]byte("a"), []byte("1"))
				m.Put([]byte("a"), []byte("2"))
			},
			key:      "a",
			wantOK:   true,
			wantKind: base.KindPut,
			wantVal:  "2",
		},
		{
			name: "Delete すると tombstone が見つかる",
			ops: func(m *Memtable) {
				m.Put([]byte("a"), []byte("1"))
				m.Delete([]byte("a"))
			},
			key:      "a",
			wantOK:   true,
			wantKind: base.KindDelete,
		},
		{
			name:     "無いキーを Delete しても tombstone が書かれる（問1）",
			ops:      func(m *Memtable) { m.Delete([]byte("a")) },
			key:      "a",
			wantOK:   true,
			wantKind: base.KindDelete,
		},
		{
			name: "Delete の後に Put し直すと値に戻る",
			ops: func(m *Memtable) {
				m.Delete([]byte("a"))
				m.Put([]byte("a"), []byte("3"))
			},
			key:      "a",
			wantOK:   true,
			wantKind: base.KindPut,
			wantVal:  "3",
		},
		{
			name: "似たキーと取り違えない",
			ops: func(m *Memtable) {
				m.Put([]byte("ab"), []byte("1"))
				m.Put([]byte("abc"), []byte("2"))
			},
			key:    "abb",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New()
			tt.ops(m)

			e, ok := m.Get([]byte(tt.key))
			if ok != tt.wantOK {
				t.Fatalf("Get(%q) ok = %v, want %v", tt.key, ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if e.Kind != tt.wantKind {
				t.Errorf("Get(%q) Kind = %v, want %v", tt.key, e.Kind, tt.wantKind)
			}
			if e.Kind == base.KindPut && string(e.Value) != tt.wantVal {
				t.Errorf("Get(%q) Value = %q, want %q", tt.key, e.Value, tt.wantVal)
			}
		})
	}
}

// ---- Len / ApproxSize（問2・問3）----

func TestLenAndApproxSize(t *testing.T) {
	m := New()
	check := func(step string, wantLen, wantSize int) {
		t.Helper()
		if got := m.Len(); got != wantLen {
			t.Errorf("%s: Len = %d, want %d", step, got, wantLen)
		}
		if got := m.ApproxSize(); got != wantSize {
			t.Errorf("%s: ApproxSize = %d, want %d", step, got, wantSize)
		}
	}

	check("最初", 0, 0)

	m.Put([]byte("a"), []byte("123")) // key 1 + value 3
	check("a=123 を Put", 1, 4)

	m.Put([]byte("a"), []byte("1")) // 上書き：value 3 → 1
	check("a=1 で上書き", 1, 2)

	m.Delete([]byte("a")) // tombstone：value 1 → 0
	check("a を Delete", 1, 1)

	m.Delete([]byte("bb")) // 無いキーの tombstone：key 2 が増える
	check("無いキー bb を Delete", 2, 3)
}

// ---- Scan ----

func TestScan(t *testing.T) {
	m := New()
	for _, k := range []string{"c", "a", "e", "b", "d"} { // バラバラの順で入れる
		m.Put([]byte(k), []byte("v"+k))
	}
	m.Delete([]byte("d"))

	tests := []struct {
		name       string
		start, end []byte
		want       []string // "キー:種類" の並び。種類は P(Put) / D(Delete)
	}{
		{name: "全件（tombstone も含む）", want: []string{"a:P", "b:P", "c:P", "d:D", "e:P"}},
		{name: "start だけ", start: []byte("c"), want: []string{"c:P", "d:D", "e:P"}},
		{name: "end は含まない", end: []byte("c"), want: []string{"a:P", "b:P"}},
		{name: "存在しないキーを境界にする", start: []byte("bb"), end: []byte("dd"), want: []string{"c:P", "d:D"}},
		{name: "空の範囲", start: []byte("c"), end: []byte("c"), want: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, e := range m.Scan(tt.start, tt.end) {
				kind := "P"
				if e.Kind == base.KindDelete {
					kind = "D"
				}
				got = append(got, string(e.Key)+":"+kind)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Scan(%q, %q) = %q, want %q", tt.start, tt.end, got, tt.want)
			}
		})
	}
}

// ---- 参照モデルとのランダム比較 ----

func TestRandomAgainstModel(t *testing.T) {
	const seed = 42
	rng := rand.New(rand.NewPCG(seed, seed))
	m := New()
	md := model.New()

	for i := range 10_000 {
		key := fmt.Appendf(nil, "k%03d", rng.IntN(300))
		switch rng.IntN(3) {
		case 0, 1:
			val := fmt.Appendf(nil, "v%d", i)
			m.Put(key, val)
			md.Put(key, val)
		case 2:
			m.Delete(key)
			md.Delete(key)
		}

		// 毎回、そのキーの Get を比べる
		e, ok := m.Get(key)
		gotFound := ok && e.Kind == base.KindPut
		want, wantFound := md.Get(key)
		if gotFound != wantFound || (gotFound && string(e.Value) != string(want)) {
			t.Fatalf("seed=%d step=%d key=%q: memtable=(%q, %v) model=(%q, %v)",
				seed, i, key, e.Value, gotFound, want, wantFound)
		}
	}

	// 最後に、全件 Scan（tombstone を除いたもの）を比べる
	var got []string
	for _, e := range m.Scan(nil, nil) {
		if e.Kind == base.KindPut {
			got = append(got, string(e.Key)+"="+string(e.Value))
		}
	}
	var want []string
	for _, kv := range md.Scan(nil, nil) {
		want = append(want, string(kv.Key)+"="+string(kv.Value))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("seed=%d: Scan が一致しない\n memtable=%d 件\n model=%d 件", seed, len(got), len(want))
	}
}
