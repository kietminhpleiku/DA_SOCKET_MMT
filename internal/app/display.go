package app

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// sanitizeLine makes untrusted peer or self text safe to write to a terminal
// line. CR, LF, Unicode line separators, and control characters become a
// single space so the text cannot inject extra transcript lines or ANSI
// escape sequences. The original text is still what gets stored in history.
func sanitizeLine(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToValidUTF8(s, string(utf8.RuneError))

	var b strings.Builder
	b.Grow(len(s))
	replaced := false
	for _, r := range s {
		if r == '\r' || r == '\n' || r == '\u2028' || r == '\u2029' || unicode.IsControl(r) {
			if !replaced {
				b.WriteByte(' ')
				replaced = true
			}
			continue
		}
		replaced = false
		b.WriteRune(r)
	}
	return b.String()
}

// chatLine renders a single-line transcript entry for live, outgoing, and
// replayed messages.
func chatLine(name, text string) string {
	return "[" + sanitizeLine(name) + "] " + sanitizeLine(text)
}
