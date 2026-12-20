package manifest

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// ---- 書いたものがそのまま読める ----

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := Manifest{Version: CurrentVersion, NextFileNum: 10, LogNum: 8, Tables: []uint64{9, 7}}
	if err := Save(dir, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(dir)
	if err != nil || !ok {
		t.Fatalf("Load = (_, %v, %v), want (_, true, nil)", ok, err)
	}
	if got.Version != want.Version || got.NextFileNum != want.NextFileNum ||
		got.LogNum != want.LogNum || !slices.Equal(got.Tables, want.Tables) {
		t.Errorf("Load = %+v, want %+v", got, want)
	}
}

// ---- ファイルの中身は、構造体タグで決めた名前の JSON ----

func TestSaveFormat(t *testing.T) {
	dir := t.TempDir()
	m := Manifest{Version: CurrentVersion, NextFileNum: 10, LogNum: 8, Tables: []uint64{9, 7}}
	if err := Save(dir, m); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":1,"nextFileNum":10,"logNum":8,"tables":[9,7]}` + "\n"
	if string(b) != want {
		t.Errorf("MANIFEST =\n%s\nwant\n%s", b, want)
	}
}

// ---- 書き終えた後に .tmp が残らない ----

func TestSaveLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	for i := uint64(1); i <= 3; i++ { // 上書きを繰り返しても
		if err := Save(dir, Manifest{Version: CurrentVersion, NextFileNum: i + 1, Tables: []uint64{i}}); err != nil {
			t.Fatal(err)
		}
	}
	tmps, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
	if len(tmps) != 0 {
		t.Errorf(".tmp が残っている: %v", tmps)
	}
	m, _, err := Load(dir)
	if err != nil || !slices.Equal(m.Tables, []uint64{3}) {
		t.Errorf("Load = (%+v, %v), want 最後に書いた tables=[3]", m, err)
	}
}

// ---- 台帳が無いのはエラーではない（新しい DB） ----

func TestLoadMissing(t *testing.T) {
	_, ok, err := Load(t.TempDir())
	if ok || err != nil {
		t.Errorf("Load = (_, %v, %v), want (_, false, nil)", ok, err)
	}
}

// ---- 壊れた台帳・知らないバージョンは ErrCorrupt ----

func TestLoadCorrupt(t *testing.T) {
	cases := map[string]string{
		"壊れた JSON":  `{"version":1,"tables":[9,`,
		"知らないバージョン": `{"version":2,"nextFileNum":1,"logNum":0,"tables":[]}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, _, err := Load(dir); !errors.Is(err, ErrCorrupt) {
				t.Errorf("Load err = %v, want ErrCorrupt", err)
			}
		})
	}
}
