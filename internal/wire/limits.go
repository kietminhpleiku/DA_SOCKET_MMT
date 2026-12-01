package wire

import (
	"errors"
	"time"
)

const (
	MaxField         = 512
	MaxMsg           = 64 << 10
	MaxFileName      = 180
	HandshakeTimeout = 5 * time.Second

	MaxFileSize int64 = 4 << 30
)

var (
	ErrFieldTooLong    = errors.New("wire: header field too long")
	ErrMsgTooLarge     = errors.New("wire: message too large")
	ErrFileTooLarge    = errors.New("wire: file too large")
	ErrBadFileName     = errors.New("wire: invalid file name")
	ErrUnknownType     = errors.New("wire: unknown frame type")
	ErrMalformed       = errors.New("wire: malformed frame")
	ErrBodyNotConsumed = errors.New("wire: file body not fully consumed")
)
