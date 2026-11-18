package webui

import (
	"io/fs"
	"testing"
)

func TestDist(t *testing.T) {
	sub, ok := Dist()
	if !ok {
		t.Fatal("expected embedded webui dist to be present")
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		t.Fatalf("expected index.html in embedded dist: %v", err)
	}
}
