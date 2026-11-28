package wire

// TODO: frame sizes, timeouts and protocol errors (owner B).
import (
	"errors"
	"time"
)

const (
	//maximum length in header end with -'|'
	MaxField = 512
	//Max length of text
	MaxMsg = 64 << 10
	//Max length file name
	MaxFileName = 100
	//Max body file size
	MaxFileSize int64 = 4 << 30
	//Timeout
	HandsakeTimeout = 3 * time.Second
)

var (
	ErrFieldLong       = errors.New("header field too long")
	ErrMsgTooLarge     = errors.New("message too large")
	ErrFileTooLarge    = errors.New("file too large")
	ErrBadFileName     = errors.New("invalid file name")
	ErrUnknownType     = errors.New("unknown frame type")
	ErrMalformed       = errors.New("malformed frame")
	ErrBodyNotConsumed = errors.New("file body not fully consumed")
)
