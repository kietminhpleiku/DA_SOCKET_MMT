package wire

import (
	"bufio"
	"io"
	"strings"
	"unicode/utf8"
)

type Reader struct {
	br   *bufio.Reader
	body *fileBody
}

func NewReader(r io.Reader) *Reader {
	return &Reader{br: bufio.NewReaderSize(r, 4096)}
}

func (r *Reader) Read() (Frame, error) {
	if err := r.finishFile(); err != nil {
		return Frame{}, err
	}

	typ, err := r.field()
	if err != nil {
		return Frame{}, err
	}

	switch Type(typ) {
	case TypeHello:
		return r.readHello()
	case TypeMsg:
		return r.readMsg()
	case TypeFile:
		return r.readFile()
	case TypeBye:
		return Frame{Type: TypeBye}, nil
	default:
		return Frame{}, ErrUnknownType
	}
}

func (r *Reader) readHello() (Frame, error) {
	var f [4]string
	for i := range f {
		s, err := r.nextField()
		if err != nil {
			return Frame{}, err
		}
		f[i] = s
	}
	name, id, portText, mode := f[0], f[1], f[2], f[3]

	port, err := parseNumber(portText, 65535, ErrMalformed)
	if err != nil || !validName(name) || !validID(id) || !validPort(int(port)) || !validMode(mode) {
		return Frame{}, ErrMalformed
	}
	return Frame{Type: TypeHello, Name: name, ID: strings.ToLower(id), Port: int(port), Mode: mode}, nil
}

func (r *Reader) readMsg() (Frame, error) {
	lenText, err := r.nextField()
	if err != nil {
		return Frame{}, err
	}
	n, err := parseNumber(lenText, MaxMsg, ErrMsgTooLarge)
	if err != nil {
		return Frame{}, err
	}

	text := make([]byte, n)
	if _, err := io.ReadFull(r.br, text); err != nil {
		return Frame{}, unexpected(err)
	}
	if !utf8.Valid(text) {
		return Frame{}, ErrMalformed
	}
	if err := r.closingBar(); err != nil {
		return Frame{}, err
	}
	return Frame{Type: TypeMsg, Text: string(text)}, nil
}

func (r *Reader) readFile() (Frame, error) {
	name, err := r.nextField()
	if err != nil {
		return Frame{}, err
	}
	if !validFileName(name) {
		return Frame{}, ErrBadFileName
	}
	sizeText, err := r.nextField()
	if err != nil {
		return Frame{}, err
	}
	size, err := parseNumber(sizeText, MaxFileSize, ErrFileTooLarge)
	if err != nil {
		return Frame{}, err
	}

	r.body = &fileBody{r: r.br, left: size}
	return Frame{Type: TypeFile, FileName: name, Size: size, Body: r.body}, nil
}

func (r *Reader) finishFile() error {
	if r.body == nil {
		return nil
	}
	if r.body.left > 0 {
		return ErrBodyNotConsumed
	}
	r.body = nil
	return r.closingBar()
}

func (r *Reader) field() (string, error) {
	var buf [MaxField]byte
	n := 0
	for {
		c, err := r.br.ReadByte()
		if err == io.EOF && n > 0 {
			return "", io.ErrUnexpectedEOF
		}
		if err != nil {
			return "", err
		}
		if c == '|' {
			return string(buf[:n]), nil
		}
		if n == MaxField {
			return "", ErrFieldTooLong
		}
		buf[n] = c
		n++
	}
}

func (r *Reader) nextField() (string, error) {
	s, err := r.field()
	return s, unexpected(err)
}

func (r *Reader) closingBar() error {
	c, err := r.br.ReadByte()
	if err != nil {
		return unexpected(err)
	}
	if c != '|' {
		return ErrMalformed
	}
	return nil
}

// parseNumber rejects n > max while the digits stream in. Every caller passes a
// cap far below math.MaxInt64/10, so the running prefix exceeds max after at
// most 11 digits and a longer field is rejected before n can overflow.
func parseNumber(s string, max int64, tooLarge error) (int64, error) {
	if s == "" {
		return 0, ErrMalformed
	}
	var n int64
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, ErrMalformed
		}
		n = n*10 + int64(c-'0')
		if n > max {
			return 0, tooLarge
		}
	}
	return n, nil
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

type fileBody struct {
	r    *bufio.Reader
	left int64
}

func (b *fileBody) Read(p []byte) (int, error) {
	if b.left == 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	if err == io.EOF && b.left > 0 {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}
