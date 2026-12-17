package pathutil

import (
	"path/filepath"
	"testing"
)

func TestIsInsideDir(t *testing.T) {
	base := t.TempDir()
	nested := filepath.Join(base, "sub", "not-created-yet")

	if !IsInsideDir(base, base) {
		t.Fatalf("expected base dir to be inside itself")
	}
	if !IsInsideDir(nested, base) {
		t.Fatalf("expected nested dir %q to be inside %q", nested, base)
	}
	outside := filepath.Dir(base)
	if IsInsideDir(outside, base) {
		t.Fatalf("expected parent dir %q not to be inside %q", outside, base)
	}
	if IsInsideDir("", base) || IsInsideDir(base, "") {
		t.Fatalf("expected empty dir checks to return false")
	}
}

func TestIsInsideTempDir(t *testing.T) {
	tmp := t.TempDir()
	if !IsInsideTempDir(tmp) {
		t.Fatalf("expected t.TempDir() %q to be inside temp dir", tmp)
	}
}
