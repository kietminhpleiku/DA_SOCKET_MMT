package wire

import (
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type Writer struct {
	mu sync.Mutex
	w  io.Writer
}

func NewWriter(w io.Writer) *Writer { return &Writer{w: w} }

func (w *Writer) Hello(name, id string, port int, mode string) error {
	if !validName(name) || !validID(id) || !validPort(port) || !validMode(mode) {
		return ErrMalformed
	}
	frame := "HELLO|" + name + "|" + strings.ToLower(id) + "|" + strconv.Itoa(port) + "|" + mode + "|"
	return w.write(frame)
}

func (w *Writer) Msg(text string) error {
	if len(text) > MaxMsg {
		return ErrMsgTooLarge
	}
	if !utf8.ValidString(text) {
		return ErrMalformed
	}
	return w.write("MSG|" + strconv.Itoa(len(text)) + "|" + text + "|")
}

func (w *Writer) Bye() error { return w.write("BYE|") }

func (w *Writer) File(name string, size int64, src io.Reader, progress func(done, total int64)) error {
	if !validFileName(name) {
		return ErrBadFileName
	}
	if size < 0 {
		return ErrMalformed
	}
	if size > MaxFileSize {
		return ErrFileTooLarge
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	header := "FILE|" + name + "|" + strconv.FormatInt(size, 10) + "|"
	if _, err := io.WriteString(w.w, header); err != nil {
		return err
	}

	buf := make([]byte, 32<<10)
	var done int64
	for done < size {
		chunk := buf
		if left := size - done; left < int64(len(chunk)) {
			chunk = chunk[:left]
		}
		n, err := io.ReadFull(src, chunk)
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		if err != nil {
			return err
		}
		if _, err := w.w.Write(chunk[:n]); err != nil {
			return err
		}
		done += int64(n)
		if progress != nil {
			progress(done, size)
		}
	}
	if size == 0 && progress != nil {
		progress(0, 0)
	}

	_, err := io.WriteString(w.w, "|")
	return err
}

func (w *Writer) write(frame string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err := io.WriteString(w.w, frame)
	return err
}
