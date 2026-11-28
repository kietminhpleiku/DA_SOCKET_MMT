package wire

import "io"

// TODO: TCP framing: Frame, Reader, Writer (owner B).
const (
	TypeHello string = "HELLO" // HELLO|<name>|<id>|<tcp_port>|<mode>|
	TypeMsg   string = "MSG"   // MSG|<len>|<utf-8 bytes>|
	TypeFile  string = "FILE"  // FILE|<filename>|<size>|<raw bytes>|
	TypeBye   string = "BYE"   // BYE|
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
