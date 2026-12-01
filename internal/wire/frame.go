package wire

import (
	"io"
	"unicode"
	"unicode/utf8"
)

type Type string

const (
	TypeHello Type = "HELLO"
	TypeMsg   Type = "MSG"
	TypeFile  Type = "FILE"
	TypeBye   Type = "BYE"
)

const (
	ModeChat = "chat"
	ModeFile = "file"
)

type Frame struct {
	Type Type

	Name string
	ID   string
	Port int
	Mode string

	Text string

	FileName string
	Size     int64
	Body     io.Reader
}

func validName(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	if n := utf8.RuneCountInString(s); n < 1 || n > 32 {
		return false
	}
	for _, r := range s {
		if r == '|' || r == ' ' || !unicode.IsPrint(r) {
			return false
		}
	}
	return true
}

func validID(s string) bool {
	if len(s) != 8 {
		return false
	}
	for _, c := range s {
		isHex := '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
		if !isHex {
			return false
		}
	}
	return true
}

func validPort(p int) bool { return 1 <= p && p <= 65535 }

func validMode(m string) bool { return m == ModeChat || m == ModeFile }

func validFileName(s string) bool {
	if s == "" || len(s) > MaxFileName || !utf8.ValidString(s) || s == "." || s == ".." {
		return false
	}
	for _, r := range s {
		if r == '/' || r == '\\' || r == '|' || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
