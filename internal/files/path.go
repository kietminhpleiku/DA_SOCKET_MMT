package files

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

// maxDestAttempts bounds the "name (n)" search so a full directory or a broken
// path cannot spin forever.
const maxDestAttempts = 100000

func SanitizeFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || !utf8.ValidString(name) {
		return "", wire.ErrBadFileName
	}

	var b strings.Builder
	b.Grow(len(name))
	for _, r := range name {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:|<>"?*`, r) {
			return "", wire.ErrBadFileName
		}
		b.WriteRune(r)
	}

	clean := b.String()
	if clean == "" || clean == "." || clean == ".." || len(clean) > wire.MaxFileName {
		return "", wire.ErrBadFileName
	}
	return clean, nil
}

// ResolveDestPath returns the first free destination path for name in dir. It
// is a read-only probe kept for callers that want a name before writing;
// Receive publishes with an atomic no-clobber claim instead, so a path from here
// may still be taken by the time it is written. Lookup errors other than plain
// absence are returned, and a symlink counts as an occupied slot.
func ResolveDestPath(dir, name string) (string, error) {
	clean, err := SanitizeFileName(name)
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = "downloads"
	}

	for i := 0; i < maxDestAttempts; i++ {
		candidate := destCandidate(dir, clean, i)
		occupied, err := slotOccupied(candidate)
		if err != nil {
			return "", err
		}
		if !occupied {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("files: no free destination name for %q in %q", clean, dir)
}

// destCandidate builds the attempt-th destination name: the plain name first,
// then "name (1)", "name (2)", and so on before the extension.
func destCandidate(dir, clean string, attempt int) string {
	if attempt == 0 {
		return filepath.Join(dir, clean)
	}

	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	if base == "" {
		base = clean
		ext = ""
	}
	return filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, attempt, ext))
}

// slotOccupied reports whether a basename slot is taken. Lstat deliberately
// does not follow symlinks: a symlink occupies the name even when its target is
// missing, and a later publish must not replace the link itself. Errors other
// than plain absence are reported instead of being read as a free slot.
func slotOccupied(path string) (bool, error) {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("files: inspect destination %q: %w", path, err)
	}
}

func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}
