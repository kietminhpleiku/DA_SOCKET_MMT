package files

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
)

func TestReceiveZeroByteFile(t *testing.T) {
	dir := t.TempDir()

	var calls int
	var lastDone, lastTotal int64 = -1, -1
	path, err := Receive(dir, strings.NewReader(""), "empty.bin", 0, func(done, total int64) {
		calls++
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if calls != 1 || lastDone != 0 || lastTotal != 0 {
		t.Fatalf("progress = %d calls, last %d/%d; want one 0/0 call", calls, lastDone, lastTotal)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat saved file: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("saved size = %d, want 0", info.Size())
	}
	assertOnlyNamedEntries(t, dir, "empty.bin")
}

func TestReceiveShortFileLeavesNothing(t *testing.T) {
	dir := t.TempDir()

	_, err := Receive(dir, strings.NewReader("partial"), "short.bin", 64, nil)
	if err == nil {
		t.Fatal("Receive succeeded on a truncated body, want error")
	}
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Receive error = %v, want ErrUnexpectedEOF", err)
	}
	assertOnlyNamedEntries(t, dir)
}

func TestReceiveRejectsOversizeBeforeTouchingDisk(t *testing.T) {
	dir := t.TempDir()
	if _, err := Receive(dir, strings.NewReader(""), "a.bin", 1<<62, nil); err == nil {
		t.Fatal("Receive accepted an oversized file")
	}
	assertOnlyNamedEntries(t, dir)
}

// Two receivers may pick the same free name concurrently. Publication must be
// atomic and no-clobber, so every body survives under its own name.
func TestReceiveConcurrentSameNameKeepsAllBodies(t *testing.T) {
	dir := t.TempDir()
	const n = 8

	bodies := make([][]byte, n)
	for i := range bodies {
		body := bytes.Repeat([]byte{byte('a' + i)}, 3*32<<10+i)
		bodies[i] = body
	}

	paths := make([]string, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			paths[i], errs[i] = Receive(dir, bytes.NewReader(bodies[i]), "same.bin", int64(len(bodies[i])), nil)
		}(i)
	}
	wg.Wait()

	seen := make(map[string]int, n)
	for i := range paths {
		if errs[i] != nil {
			t.Fatalf("Receive %d: %v", i, errs[i])
		}
		if seen[paths[i]] > 0 {
			t.Fatalf("destination %q was used by two receives", paths[i])
		}
		seen[paths[i]]++

		got, err := os.ReadFile(paths[i])
		if err != nil {
			t.Fatalf("read %q: %v", paths[i], err)
		}
		if !bytes.Equal(got, bodies[i]) {
			t.Fatalf("receive %d body = %d bytes, want %d bytes of %q", i, len(got), len(bodies[i]), bodies[i][:1])
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != n {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		t.Fatalf("downloads dir holds %d entries (%v), want %d and no temp files", len(entries), names, n)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".part-") {
			t.Fatalf("leftover temp file %q", e.Name())
		}
	}
}

// Publication must never replace an existing destination, including a symlink
// whose target is gone.
func TestReceivePreservesExistingSymlink(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "a.txt")
	target := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	body := []byte("new body")
	path, err := Receive(dir, bytes.NewReader(body), "a.txt", int64(len(body)), nil)
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if path == link {
		t.Fatal("Receive published over the symlink slot")
	}
	if got, err := os.Readlink(link); err != nil || got != target {
		t.Fatalf("symlink = %q, %v; want it untouched", got, err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("receive wrote through the symlink target")
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("saved body = %q, %v; want %q", got, err, body)
	}
}

func TestReceivePreservesExistingFile(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(existing, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := []byte("replacement")
	path, err := Receive(dir, bytes.NewReader(body), "a.txt", int64(len(body)), nil)
	if err != nil {
		t.Fatalf("Receive: %v", err)
	}
	if path == existing {
		t.Fatal("Receive reused an occupied destination")
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "keep me" {
		t.Fatalf("existing file = %q, %v; want untouched", got, err)
	}
}

func TestReceiveReportsDestinationError(t *testing.T) {
	dir := t.TempDir()
	notDir := filepath.Join(dir, "file")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Receive(notDir, strings.NewReader("body"), "a.txt", 4, nil)
	if err == nil {
		t.Fatal("Receive succeeded with an unusable downloads path")
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("Receive swapped a destination error for %v", err)
	}
}

func assertOnlyNamedEntries(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(want) {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names)
		t.Fatalf("downloads dir = %v, want %v", names, want)
	}
}
