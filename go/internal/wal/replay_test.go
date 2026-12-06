package wal

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/atakeuchii/my-storage/go/internal/base"
	"github.com/atakeuchii/my-storage/go/internal/encoding"
)

// writeWAL は entries を WAL として書き、ファイルのパスと、各レコードのバイト数を返す。
func writeWAL(t *testing.T, entries ...base.Entry) (path string, sizes []int) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "wal.log")
	w, err := Create(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := w.Append(e); err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(encoding.AppendRecord(nil, e)))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return path, sizes
}

// replayKeys は Replay して、読めたレコードを "キー:種類" の並びにして返す。
func replayKeys(t *testing.T, path string) ([]string, ReplayResult) {
	t.Helper()
	var got []string
	res, err := Replay(path, func(e base.Entry) {
		kind := "P"
		if e.Kind == base.KindDelete {
			kind = "D"
		}
		got = append(got, string(e.Key)+":"+kind)
	})
	if err != nil {
		t.Fatalf("Replay の err = %v（壊れたレコードはエラーにしない約束）", err)
	}
	return got, res
}

func put(k, v string) base.Entry {
	return base.Entry{Key: []byte(k), Value: []byte(v), Kind: base.KindPut}
}

func del(k string) base.Entry {
	return base.Entry{Key: []byte(k), Kind: base.KindDelete}
}

// ---- 正常なとき ----

func TestReplayNoFile(t *testing.T) {
	keys, res := replayKeys(t, filepath.Join(t.TempDir(), "wal.log"))
	if len(keys) != 0 || res != (ReplayResult{}) {
		t.Fatalf("ファイルが無いのに keys=%q res=%+v", keys, res)
	}
}

func TestReplayAll(t *testing.T) {
	path, sizes := writeWAL(t, put("a", "1"), put("b", "2"), del("a"))

	keys, res := replayKeys(t, path)

	if want := []string{"a:P", "b:P", "a:D"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %q, want %q（書いた順に渡す）", keys, want)
	}
	total := int64(sizes[0] + sizes[1] + sizes[2])
	if res.Records != 3 || res.GoodBytes != total || res.DroppedBytes != 0 || res.StopErr != nil {
		t.Errorf("res = %+v, want Records=3 GoodBytes=%d DroppedBytes=0 StopErr=nil", res, total)
	}
}

// ---- 壊れているとき（方針 A：最初のエラーで止める）----

func TestReplayBrokenTail(t *testing.T) {
	tests := []struct {
		name        string
		breakIt     func(buf []byte, sizes []int) []byte // 正常な WAL のバイト列を壊す
		wantKeys    []string
		wantDropped func(sizes []int) int64
		wantErr     error
	}{
		{
			name: "末尾のレコードが途中で切れた（電源断）",
			breakIt: func(buf []byte, sizes []int) []byte {
				return buf[:len(buf)-2] // 最後の2バイトが書かれなかった
			},
			wantKeys:    []string{"a:P", "b:P"},
			wantDropped: func(sizes []int) int64 { return int64(sizes[2] - 2) },
			wantErr:     encoding.ErrTruncated,
		},
		{
			name: "末尾にゼロが並んでいる（電源断）",
			breakIt: func(buf []byte, sizes []int) []byte {
				return append(buf, make([]byte, 12)...)
			},
			wantKeys:    []string{"a:P", "b:P", "c:P"},
			wantDropped: func(sizes []int) int64 { return 12 },
			wantErr:     encoding.ErrCorrupt,
		},
		{
			name: "途中のレコードが化けた（ディスク不良）→ そこから後ろは読まない",
			breakIt: func(buf []byte, sizes []int) []byte {
				buf[sizes[0]+sizes[1]-1] ^= 0xff // 2件目（b）の最後のバイトを化けさせる
				return buf
			},
			wantKeys:    []string{"a:P"},
			wantDropped: func(sizes []int) int64 { return int64(sizes[1] + sizes[2]) },
			wantErr:     encoding.ErrCorrupt,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, sizes := writeWAL(t, put("a", "1"), put("b", "2"), put("c", "3"))
			buf, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, tt.breakIt(buf, sizes), 0o644); err != nil {
				t.Fatal(err)
			}

			keys, res := replayKeys(t, path)

			if !slices.Equal(keys, tt.wantKeys) {
				t.Errorf("keys = %q, want %q", keys, tt.wantKeys)
			}
			if want := tt.wantDropped(sizes); res.DroppedBytes != want {
				t.Errorf("DroppedBytes = %d, want %d", res.DroppedBytes, want)
			}
			if !errors.Is(res.StopErr, tt.wantErr) {
				t.Errorf("StopErr = %v, want %v", res.StopErr, tt.wantErr)
			}
		})
	}
}

// ---- 切り詰めてから追記すると、次のリプレイで読める（問1）----

func TestTruncateThenAppend(t *testing.T) {
	path, _ := writeWAL(t, put("a", "1"), put("b", "2"))

	// 末尾に、書きかけのゴミを足す
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte{0x12, 0x34, 0x56}); err != nil {
		t.Fatal(err)
	}
	f.Close()

	// 1回目の起動：リプレイ → 切り詰め → 追記
	_, res := replayKeys(t, path)
	if err := Truncate(path, res.GoodBytes); err != nil {
		t.Fatal(err)
	}
	w, err := Create(path, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Append(put("d", "4")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}

	// 2回目の起動：d も読める
	keys, res := replayKeys(t, path)
	if want := []string{"a:P", "b:P", "d:P"}; !slices.Equal(keys, want) {
		t.Errorf("keys = %q, want %q", keys, want)
	}
	if res.StopErr != nil || res.DroppedBytes != 0 {
		t.Errorf("2回目のリプレイで壊れた部分が残っている: %+v", res)
	}
}
