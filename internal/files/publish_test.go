package files

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTestFile(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
	return path
}

// A taken destination must fail the claim and keep the original bytes.
func TestClaimPathKeepsExistingDestination(t *testing.T) {
	dir := t.TempDir()
	src := writeTestFile(t, filepath.Join(dir, ".part-x"), "new bytes")
	dest := writeTestFile(t, filepath.Join(dir, "a.bin"), "original")

	err := claimPath(src, dest)
	if !errors.Is(err, errDestTaken) {
		t.Fatalf("claimPath error = %v, want errDestTaken", err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "original" {
		t.Fatalf("destination = %q, %v; want the original bytes", got, err)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source was consumed on a failed claim: %v", err)
	}
}

// The default publication path is a hard link: the destination appears with the
// same bytes and the temp name still exists for the caller to remove.
func TestClaimPathPublishesCleanDestination(t *testing.T) {
	dir := t.TempDir()
	src := writeTestFile(t, filepath.Join(dir, ".part-x"), "payload")
	dest := filepath.Join(dir, "a.bin")

	if err := claimPath(src, dest); err != nil {
		t.Fatalf("claimPath: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !bytes.Equal(got, []byte("payload")) {
		t.Fatalf("destination = %q, want payload", got)
	}
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source removed by claimPath: %v", err)
	}

	// Pin the hard-link route where the filesystem supports it; elsewhere the
	// content check above is all that can be asserted.
	srcInfo, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	destInfo, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(srcInfo, destInfo) {
		return
	}
	if hardLinksSupported(t, dir) {
		t.Fatal("claimPath copied instead of hard-linking on a filesystem that supports links")
	}
}

func hardLinksSupported(t *testing.T, dir string) bool {
	t.Helper()
	a := writeTestFile(t, filepath.Join(dir, ".probe-a"), "probe")
	b := filepath.Join(dir, ".probe-b")
	err := os.Link(a, b)
	if err == nil {
		_ = os.Remove(b)
	}
	return err == nil
}

// The fallback used when hard links are unavailable must behave the same way.
func TestCopyNoClobberKeepsExistingDestination(t *testing.T) {
	dir := t.TempDir()
	src := writeTestFile(t, filepath.Join(dir, ".part-x"), "new bytes")
	dest := writeTestFile(t, filepath.Join(dir, "a.bin"), "original")

	err := copyNoClobber(src, dest)
	if !errors.Is(err, errDestTaken) {
		t.Fatalf("copyNoClobber error = %v, want errDestTaken", err)
	}
	if got, err := os.ReadFile(dest); err != nil || string(got) != "original" {
		t.Fatalf("destination = %q, %v; want the original bytes", got, err)
	}
}

func TestCopyNoClobberPublishesCleanDestination(t *testing.T) {
	dir := t.TempDir()
	src := writeTestFile(t, filepath.Join(dir, ".part-x"), "payload")
	dest := filepath.Join(dir, "a.bin")

	if err := copyNoClobber(src, dest); err != nil {
		t.Fatalf("copyNoClobber: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("read destination: %v", err)
	}
	if !bytes.Equal(got, []byte("payload")) {
		t.Fatalf("destination = %q, want payload", got)
	}
}

// A copy that fails midway must not leave a partial destination behind.
func TestCopyNoClobberCopyFailureLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "srcdir")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "a.bin")

	if err := copyNoClobber(src, dest); err == nil {
		t.Fatal("copyNoClobber accepted a directory source")
	}
	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("destination exists after a failed copy: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "srcdir" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("directory holds %v, want only srcdir", names)
	}
}

func TestLinkUnsupportedClassification(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("link: %w", errors.ErrUnsupported),
		errors.Join(errors.New("link"), errors.ErrUnsupported),
		fs.ErrPermission,
	} {
		if !linkUnsupported(err) {
			t.Fatalf("linkUnsupported(%v) = false, want true", err)
		}
	}
	for _, err := range []error{fs.ErrNotExist, fs.ErrExist, errors.New("nope"), nil} {
		if linkUnsupported(err) {
			t.Fatalf("linkUnsupported(%v) = true, want false", err)
		}
	}
}

// A publish-time failure must fail the receive and leave no temp file behind.
// The publish step is injected so the destination directory can disappear after
// the temp file exists, without a timing race.
func TestReceivePublishFailureLeavesNoTempFile(t *testing.T) {
	dir := t.TempDir()
	gone := filepath.Join(t.TempDir(), "removed") // never created on purpose

	body := "payload"
	publish := func(_, clean, tmpPath string) (string, error) {
		return publishTemp(gone, clean, tmpPath)
	}
	_, err := receive(dir, strings.NewReader(body), "a.bin", int64(len(body)), nil, publish)
	if err == nil {
		t.Fatal("receive succeeded although the destination directory disappeared")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("error = %v, want a missing-destination error", err)
	}
	assertOnlyNamedEntries(t, dir)
}
