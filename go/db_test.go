package storage

import "testing"

func TestSetup(t *testing.T) {
	got := 1 + 1
	want := 2
	if got != want {
		t.Errorf("1 + 1 = %d, want %d", got, want)
	}
}
