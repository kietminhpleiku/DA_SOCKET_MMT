package tui

import (
	"fmt"
	"io"
	"strings"
)

func renderPromptLocked(w io.Writer, prompt string, buf []rune, cursor int) {
	var b strings.Builder
	b.WriteString("\r\033[K")
	b.WriteString(prompt)
	b.WriteString(string(buf))
	if tail := len(buf) - cursor; tail > 0 {
		fmt.Fprintf(&b, "\033[%dD", tail)
	}
	_, _ = io.WriteString(w, b.String())
}

func normalizeCRLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}
