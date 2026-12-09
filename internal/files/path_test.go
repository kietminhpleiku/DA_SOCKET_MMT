package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResolveDestPathFreeSlot(t *testing.T) {
	dir := t.TempDir()
	got, err := ResolveDestPath(dir, "a.txt")
	if err != nil {
		t.Fatalf("ResolveDestPath: %v", err)
	}
	if want := filepath.Join(dir, "a.txt"); got != want {
		t.Fatalf("ResolveDestPath = %q, want %q", got, want)
	}
}

func TestResolveDestPathSkipsOccupiedNames(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a (1).txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := ResolveDestPath(dir, "a.txt")
	if err != nil {
		t.Fatalf("ResolveDestPath: %v", err)
	}
	if want := filepath.Join(dir, "a (2).txt"); got != want {
		t.Fatalf("ResolveDestPath = %q, want %q", got, want)
	}
}

// A symlink occupies the name even when it dangles: following the link would
// report "not exist" and a later rename would replace the symlink itself.
func TestResolveDestPathDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "a.txt")
	if err := os.Symlink(filepath.Join(dir, "missing-target"), link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	got, err := ResolveDestPath(dir, "a.txt")
	if err != nil {
		t.Fatalf("ResolveDestPath: %v", err)
	}
	if got == link {
		t.Fatal("ResolveDestPath chose the symlink slot, want a free name")
	}
	if want := filepath.Join(dir, "a (1).txt"); got != want {
		t.Fatalf("ResolveDestPath = %q, want %q", got, want)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Fatalf("symlink was disturbed: %v", err)
	}
}

// A non-absence lookup error must be reported, not treated as a free slot. A
// regular file used as a directory yields ENOTDIR from Lstat.
func TestResolveDestPathReturnsLookupErrors(t *testing.T) {
	dir := t.TempDir()
	notDir := filepath.Join(dir, "file")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	type result struct {
		path string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		p, err := ResolveDestPath(notDir, "a.txt")
		done <- result{p, err}
	}()

	select {
	case res := <-done:
		if res.err == nil {
			t.Fatalf("ResolveDestPath = %q, want a lookup error", res.path)
		}
		if !strings.Contains(res.err.Error(), "a.txt") {
			t.Fatalf("error %q should identify the destination", res.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ResolveDestPath kept probing after a non-absence lookup error")
	}
}
