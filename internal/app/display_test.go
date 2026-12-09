package app

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

func TestSanitizeLineNeutralizesLineAndControlCharacters(t *testing.T) {
	cases := []string{
		"a\r\nb",
		"\x1b[31mred\x1b[0m",
		"a\x00b",
		"a\tb",
		"a\u2028b\u2029c",
		"a\u0085b",
	}
	for _, in := range cases {
		got := sanitizeLine(in)
		if strings.ContainsAny(got, "\r\n") {
			t.Fatalf("sanitizeLine(%q) = %q, still contains a line break", in, got)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("sanitizeLine(%q) = %q, invalid UTF-8", in, got)
		}
		for _, r := range got {
			if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
				t.Fatalf("sanitizeLine(%q) = %q, retained control rune %U", in, got, r)
			}
		}
	}
}

func TestSanitizeLinePreservesPrintableUnicode(t *testing.T) {
	const want = "héllo 世界 — ok"
	if got := sanitizeLine(want); got != want {
		t.Fatalf("sanitizeLine(%q) = %q, want unchanged", want, got)
	}
}

func TestChatLineIsSingleLine(t *testing.T) {
	got := chatLine("peer\r\nname", "first\nsecond\x1b[2J")
	if strings.ContainsAny(got, "\r\n") {
		t.Fatalf("chatLine = %q, contains line break", got)
	}
	if !strings.Contains(got, "peer") || !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Fatalf("chatLine = %q, lost content", got)
	}
	if strings.Contains(got, "\x1b") {
		t.Fatalf("chatLine = %q, retained escape sequence", got)
	}
}

func TestHelpTextRemainsMultiline(t *testing.T) {
	if strings.Count(helpText, "\n") < 5 {
		t.Fatalf("help text lost multiline structure: %q", helpText)
	}
	if !strings.Contains(helpText, "/quit") {
		t.Fatalf("help text missing /quit: %q", helpText)
	}
}
