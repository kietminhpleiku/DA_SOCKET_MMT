package wire

import "io"

const (
	TypeHello string = "HELLO"
	TypeMsg   string = "MSG"
	TypeFile  string = "FILE"
	TypeBye   string = "BYE"
	Modechat         = "chat"
	Modefile         = "file"
)

type Frame struct {
	Name     string
	ID       string
	Port     int
	Mode     string
	Text     string
	Filename string
	Size     int64
	Body     io.Reader
}
