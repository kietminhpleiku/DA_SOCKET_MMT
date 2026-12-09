package files

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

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

func ResolveDestPath(dir, name string) (string, error) {
	clean, err := SanitizeFileName(name)
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = "downloads"
	}

	candidate := filepath.Join(dir, clean)
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate, nil
	}

	ext := filepath.Ext(clean)
	base := strings.TrimSuffix(clean, ext)
	if base == "" {
		base = clean
		ext = ""
	}

	for i := 1; ; i++ {
		alt := fmt.Sprintf("%s (%d)%s", base, i, ext)
		candidate = filepath.Join(dir, alt)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate, nil
		}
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
