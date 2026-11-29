package storage

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

// op はテストの準備で DB に流す1つの操作。del が true なら Delete、false なら Put。
type op struct {
	del   bool
	key   string
	value string
}

// openWith は空の DB を開き、ops を順に適用して返す。
func openWith(t *testing.T, ops []op) *DB {
	t.Helper()
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	for _, o := range ops {
		var err error
		if o.del {
			err = db.Delete([]byte(o.key))
		} else {
			err = db.Put([]byte(o.key), []byte(o.value))
		}
		if err != nil {
			t.Fatalf("op %+v: %v", o, err)
		}
	}
	return db
}

func TestGet(t *testing.T) {
	tests := []struct {
		name      string
		ops       []op
		key       string
		want      string
		wantFound bool
	}{
		{
			name:      "Put したものが Get できる",
			ops:       []op{{key: "a", value: "1"}},
			key:       "a",
			want:      "1",
			wantFound: true,
		},
		{
			name:      "上書きすると新しい値が返る",
			ops:       []op{{key: "a", value: "1"}, {key: "a", value: "2"}},
			key:       "a",
			want:      "2",
			wantFound: true,
		},
		{
			name:      "存在しないキーは ErrNotFound",
			ops:       []op{{key: "a", value: "1"}},
			key:       "b",
			wantFound: false,
		},
		{
			name:      "Delete したキーは ErrNotFound",
			ops:       []op{{key: "a", value: "1"}, {del: true, key: "a"}},
			key:       "a",
			wantFound: false,
		},
		{
			name:      "Delete の後に Put し直すと値が返る",
			ops:       []op{{key: "a", value: "1"}, {del: true, key: "a"}, {key: "a", value: "3"}},
			key:       "a",
			want:      "3",
			wantFound: true,
		},
		{
			name:      "空の値は「無い」ではなく長さ0の値",
			ops:       []op{{key: "a", value: ""}},
			key:       "a",
			want:      "",
			wantFound: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openWith(t, tt.ops)

			got, err := db.Get([]byte(tt.key))

			if !tt.wantFound {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("Get(%q) err = %v, want ErrNotFound", tt.key, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Get(%q) err = %v, want nil", tt.key, err)
			}
			if string(got) != tt.want {
				t.Errorf("Get(%q) = %q, want %q", tt.key, got, tt.want)
			}
		})
	}
}

func TestScan(t *testing.T) {
	// どのケースも同じデータに対して Scan する
	ops := []op{
		{key: "c", value: "3"},
		{key: "a", value: "1"},
		{key: "e", value: "5"},
		{key: "b", value: "2"},
		{key: "d", value: "4"},
	}

	tests := []struct {
		name       string
		start, end []byte
		wantKeys   []string
	}{
		{name: "全件", start: nil, end: nil, wantKeys: []string{"a", "b", "c", "d", "e"}},
		{name: "start だけ", start: []byte("c"), end: nil, wantKeys: []string{"c", "d", "e"}},
		{name: "end だけ（end は含まない）", start: nil, end: []byte("c"), wantKeys: []string{"a", "b"}},
		{name: "範囲の途中から途中まで", start: []byte("b"), end: []byte("d"), wantKeys: []string{"b", "c"}},
		{name: "存在しないキーを境界にする", start: []byte("bb"), end: []byte("dd"), wantKeys: []string{"c", "d"}},
		{name: "空の範囲", start: []byte("c"), end: []byte("c"), wantKeys: nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := openWith(t, ops)

			kvs, err := db.Scan(tt.start, tt.end)
			if err != nil {
				t.Fatalf("Scan err = %v", err)
			}

			var gotKeys []string
			for _, kv := range kvs {
				gotKeys = append(gotKeys, string(kv.Key))
			}
			if !slices.Equal(gotKeys, tt.wantKeys) {
				t.Errorf("Scan(%q, %q) keys = %q, want %q", tt.start, tt.end, gotKeys, tt.wantKeys)
			}
		})
	}
}

func TestCopySemantics(t *testing.T) {
	db := openWith(t, nil)

	// Put した後に、呼び出し側のスライスを書き換える
	key := []byte("k")
	val := []byte("value")
	if err := db.Put(key, val); err != nil {
		t.Fatal(err)
	}
	key[0] = 'X'
	val[0] = 'X'

	got, err := db.Get([]byte("k"))
	if err != nil {
		t.Fatalf("Put 後にキーを書き換えたら Get できなくなった: %v", err)
	}
	if !bytes.Equal(got, []byte("value")) {
		t.Fatalf("Put 後に値を書き換えたら DB の中身が変わった: %q", got)
	}

	// Get の返り値を書き換える
	got[0] = 'Y'
	again, _ := db.Get([]byte("k"))
	if !bytes.Equal(again, []byte("value")) {
		t.Fatalf("Get の返り値を書き換えたら DB の中身が変わった: %q", again)
	}
}
