package wire

import (
	"bytes"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
)

const (
	testID      = "0123abcd"
	testOtherID = "89abcdef"
)

func mustRead(t *testing.T, r *Reader) Frame {
	t.Helper()
	f, err := r.Read()
	if err != nil {
		t.Fatalf("Read(): %v", err)
	}
	return f
}

func TestReaderOneByteAtATime(t *testing.T) {
	// A whole connection: HELLO, a message, a file body, then BYE. The stream is
	// built with the writer so the fixture cannot drift from the encoding.
	var stream bytes.Buffer
	w := NewWriter(&stream)
	if err := w.Hello("bob", testOtherID, 5001, ModeChat); err != nil {
		t.Fatalf("Hello(): %v", err)
	}
	if err := w.Msg("hi ✓"); err != nil {
		t.Fatalf("Msg(): %v", err)
	}
	if err := w.File("note.txt", 5, strings.NewReader("hello"), nil); err != nil {
		t.Fatalf("File(): %v", err)
	}
	if err := w.Bye(); err != nil {
		t.Fatalf("Bye(): %v", err)
	}

	r := NewReader(iotest.OneByteReader(bytes.NewReader(stream.Bytes())))

	hello := mustRead(t, r)
	if hello.Type != TypeHello || hello.Name != "bob" || hello.ID != testOtherID ||
		hello.Port != 5001 || hello.Mode != ModeChat {
		t.Fatalf("HELLO frame = %+v, want bob/%s/5001/chat", hello, testOtherID)
	}

	msg := mustRead(t, r)
	if msg.Type != TypeMsg || msg.Text != "hi ✓" {
		t.Fatalf("MSG frame = %+v, want text %q", msg, "hi ✓")
	}

	file := mustRead(t, r)
	if file.Type != TypeFile || file.FileName != "note.txt" || file.Size != 5 {
		t.Fatalf("FILE frame = %+v, want note.txt/5", file)
	}
	body, err := io.ReadAll(file.Body)
	if err != nil {
		t.Fatalf("read file body: %v", err)
	}
	if string(body) != "hello" {
		t.Fatalf("file body = %q, want %q", body, "hello")
	}

	bye := mustRead(t, r)
	if bye.Type != TypeBye {
		t.Fatalf("BYE frame = %+v, want type BYE", bye)
	}

	if _, err := r.Read(); !errors.Is(err, io.EOF) {
		t.Fatalf("Read() after BYE = %v, want %v", err, io.EOF)
	}
}

func TestReaderHelloFieldBoundaries(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want error
	}{
		{"min port", "HELLO|bob|" + testOtherID + "|1|chat|", nil},
		{"max port", "HELLO|bob|" + testOtherID + "|65535|file|", nil},
		{"port zero", "HELLO|bob|" + testOtherID + "|0|chat|", ErrMalformed},
		{"port too high", "HELLO|bob|" + testOtherID + "|65536|chat|", ErrMalformed},
		{"port negative", "HELLO|bob|" + testOtherID + "|-1|chat|", ErrMalformed},
		{"bad mode", "HELLO|bob|" + testOtherID + "|5001|chat2|", ErrMalformed},
		{"short id", "HELLO|bob|1234abc|5001|chat|", ErrMalformed},
		{"non-hex id", "HELLO|bob|zzzzzzzz|5001|chat|", ErrMalformed},
		{"missing id", "HELLO|bob|5001|chat|", io.ErrUnexpectedEOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := NewReader(strings.NewReader(tt.in)).Read()
			if tt.want == nil {
				if err != nil {
					t.Fatalf("Read() error = %v, want success", err)
				}
				return
			}
			if !errors.Is(err, tt.want) {
				t.Fatalf("Read() error = %v, want %v", err, tt.want)
			}
			if f != (Frame{}) {
				t.Fatalf("frame = %+v, want the zero Frame on error", f)
			}
		})
	}
}

func TestReaderMsgSizeBoundary(t *testing.T) {
	atCap := "MSG|" + strconv.Itoa(MaxMsg) + "|" + strings.Repeat("a", MaxMsg) + "|"
	f, err := NewReader(strings.NewReader(atCap)).Read()
	if err != nil {
		t.Fatalf("Read() at MaxMsg: %v", err)
	}
	if len(f.Text) != MaxMsg {
		t.Fatalf("text length = %d, want %d", len(f.Text), MaxMsg)
	}

	overCap := "MSG|" + strconv.Itoa(MaxMsg+1) + "|"
	if _, err := NewReader(strings.NewReader(overCap)).Read(); !errors.Is(err, ErrMsgTooLarge) {
		t.Fatalf("Read() at MaxMsg+1 = %v, want %v", err, ErrMsgTooLarge)
	}
}

func TestReaderFileSizeBoundary(t *testing.T) {
	// Header-level only: the 4 GiB body is never requested or allocated.
	atCap := "FILE|big.bin|" + strconv.FormatInt(MaxFileSize, 10) + "|"
	f, err := NewReader(strings.NewReader(atCap)).Read()
	if err != nil {
		t.Fatalf("Read() at MaxFileSize: %v", err)
	}
	if f.Size != MaxFileSize {
		t.Fatalf("size = %d, want %d", f.Size, MaxFileSize)
	}

	overCap := "FILE|big.bin|" + strconv.FormatInt(MaxFileSize+1, 10) + "|"
	if _, err := NewReader(strings.NewReader(overCap)).Read(); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("Read() at MaxFileSize+1 = %v, want %v", err, ErrFileTooLarge)
	}

	negative := "FILE|big.bin|-1|"
	if _, err := NewReader(strings.NewReader(negative)).Read(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("Read() with a negative size = %v, want %v", err, ErrMalformed)
	}
}

func TestReaderFieldLengthBoundary(t *testing.T) {
	// The frame type is the first field, so it exercises the raw field cap
	// without a numeric decode standing in the way.
	atCap := strings.Repeat("a", MaxField) + "|"
	if _, err := NewReader(strings.NewReader(atCap)).Read(); !errors.Is(err, ErrUnknownType) {
		t.Fatalf("Read() with a %d-byte field = %v, want %v", MaxField, err, ErrUnknownType)
	}

	overCap := strings.Repeat("a", MaxField+1) + "|"
	if _, err := NewReader(strings.NewReader(overCap)).Read(); !errors.Is(err, ErrFieldTooLong) {
		t.Fatalf("Read() with a %d-byte field = %v, want %v", MaxField+1, err, ErrFieldTooLong)
	}
}

func TestReaderFileNameBoundary(t *testing.T) {
	atCap := strings.Repeat("a", MaxFileName)
	f, err := NewReader(strings.NewReader("FILE|" + atCap + "|0|")).Read()
	if err != nil {
		t.Fatalf("Read() with a %d-byte name: %v", MaxFileName, err)
	}
	if f.FileName != atCap {
		t.Fatalf("filename length = %d, want %d", len(f.FileName), len(atCap))
	}

	overCap := strings.Repeat("a", MaxFileName+1)
	if _, err := NewReader(strings.NewReader("FILE|" + overCap + "|0|")).Read(); !errors.Is(err, ErrBadFileName) {
		t.Fatalf("Read() with a %d-byte name = %v, want %v", MaxFileName+1, err, ErrBadFileName)
	}
}

// The digits must be rejected by the cap check. No cap used here is anywhere
// near int64, so a long field can never wrap into an accepted value.
func TestReaderRejectsOverflowingNumbers(t *testing.T) {
	digits := []string{
		"9223372036854775807",  // MaxInt64
		"9223372036854775808",  // MaxInt64 + 1
		"18446744073709551616", // 2^64, wraps to 0 in uint64 arithmetic
		strings.Repeat("9", 40),
	}
	for i, d := range digits {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			in := "MSG|" + d + "|"
			if _, err := NewReader(strings.NewReader(in)).Read(); !errors.Is(err, ErrMsgTooLarge) {
				t.Fatalf("MSG with length %q: error = %v, want %v", d, err, ErrMsgTooLarge)
			}
			in = "FILE|a.txt|" + d + "|"
			if _, err := NewReader(strings.NewReader(in)).Read(); !errors.Is(err, ErrFileTooLarge) {
				t.Fatalf("FILE with size %q: error = %v, want %v", d, err, ErrFileTooLarge)
			}
			in = "HELLO|bob|" + testOtherID + "|" + d + "|chat|"
			if _, err := NewReader(strings.NewReader(in)).Read(); !errors.Is(err, ErrMalformed) {
				t.Fatalf("HELLO with port %q: error = %v, want %v", d, err, ErrMalformed)
			}
		})
	}
}

// Literal MSG fixtures with no writer in the path: the length prefix counts
// bytes, not runes. "hi ✓" is 6 bytes (✓ is 3-byte UTF-8), while declaring 1
// byte for "✓" truncates a multi-byte rune and must be rejected.
func TestReaderMsgByteLengthFixtures(t *testing.T) {
	if got := len("hi ✓"); got != 6 {
		t.Fatalf(`len("hi ✓") = %d, want 6`, got)
	}
	f, err := NewReader(strings.NewReader("MSG|6|hi ✓|")).Read()
	if err != nil {
		t.Fatalf("Read() of a valid 6-byte MSG: %v", err)
	}
	if f.Type != TypeMsg || f.Text != "hi ✓" {
		t.Fatalf("MSG frame = %+v, want text %q", f, "hi ✓")
	}

	if _, err := NewReader(strings.NewReader("MSG|1|✓|")).Read(); !errors.Is(err, ErrMalformed) {
		t.Fatalf(`Read() of "MSG|1|✓|" = %v, want %v`, err, ErrMalformed)
	}
}

func TestParseNumberInclusiveCap(t *testing.T) {
	if n, err := parseNumber("65536", MaxMsg, ErrMsgTooLarge); err != nil || n != 65536 {
		t.Fatalf("parseNumber at the cap = (%d, %v), want (65536, nil)", n, err)
	}
	if _, err := parseNumber("65537", MaxMsg, ErrMsgTooLarge); !errors.Is(err, ErrMsgTooLarge) {
		t.Fatalf("parseNumber above the cap = %v, want %v", err, ErrMsgTooLarge)
	}
	if _, err := parseNumber("", 65535, ErrMalformed); !errors.Is(err, ErrMalformed) {
		t.Fatalf("parseNumber(\"\") = %v, want %v", err, ErrMalformed)
	}
}

func TestReaderFileBodyMustBeDrained(t *testing.T) {
	const in = "FILE|a.txt|4|abcd|MSG|2|hi|"

	untouched := NewReader(strings.NewReader(in))
	if _, err := untouched.Read(); err != nil {
		t.Fatalf("Read() header: %v", err)
	}
	if _, err := untouched.Read(); !errors.Is(err, ErrBodyNotConsumed) {
		t.Fatalf("Read() with an untouched body = %v, want %v", err, ErrBodyNotConsumed)
	}

	partial := NewReader(strings.NewReader(in))
	f, err := partial.Read()
	if err != nil {
		t.Fatalf("Read() header: %v", err)
	}
	if _, err := io.ReadFull(f.Body, make([]byte, 2)); err != nil {
		t.Fatalf("read half the body: %v", err)
	}
	if _, err := partial.Read(); !errors.Is(err, ErrBodyNotConsumed) {
		t.Fatalf("Read() after a partial drain = %v, want %v", err, ErrBodyNotConsumed)
	}
}

func TestReaderFileBodyYieldsExactlySize(t *testing.T) {
	const payload = "abcdef"
	r := NewReader(strings.NewReader("FILE|a.txt|6|" + payload + "|BYE|"))

	f := mustRead(t, r)
	body, err := io.ReadAll(f.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if string(body) != payload {
		t.Fatalf("body = %q, want %q", body, payload)
	}
	// A second read must report EOF immediately: the size is the contract.
	if n, err := f.Body.Read(make([]byte, 1)); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("Read() past the body = (%d, %v), want (0, %v)", n, err, io.EOF)
	}
	if f := mustRead(t, r); f.Type != TypeBye {
		t.Fatalf("frame after the body = %+v, want BYE", f)
	}
}

func TestReaderFileBodyMidEOF(t *testing.T) {
	r := NewReader(strings.NewReader("FILE|a.txt|10|short"))

	f := mustRead(t, r)
	if _, err := io.ReadAll(f.Body); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("read truncated body = %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

func TestReaderFileMissingCloseBar(t *testing.T) {
	// The byte after the body must be '|'; 'X' is a protocol violation.
	r := NewReader(strings.NewReader("FILE|a.txt|2|abX"))

	f := mustRead(t, r)
	if _, err := io.ReadAll(f.Body); err != nil {
		t.Fatalf("read body: %v", err)
	}
	if _, err := r.Read(); !errors.Is(err, ErrMalformed) {
		t.Fatalf("Read() with a missing closing bar = %v, want %v", err, ErrMalformed)
	}
}

func TestReaderMalformed(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want error
	}{
		{"eof mid type field", "MS", io.ErrUnexpectedEOF},
		{"eof mid length field", "MSG|1", io.ErrUnexpectedEOF},
		{"eof mid msg body", "MSG|5|ab", io.ErrUnexpectedEOF},
		{"eof mid hello", "HELLO|bob|" + testOtherID + "|5001|chat", io.ErrUnexpectedEOF},
		{"invalid utf8 body", "MSG|2|\xff\xfe|", ErrMalformed},
		{"unknown type", "PING|", ErrUnknownType},
		{"bad length field", "MSG|2x|hi|", ErrMalformed},
		{"msg missing closing bar", "MSG|2|hiX", ErrMalformed},
		{"filename with slash", "FILE|a/b|0|", ErrBadFileName},
		{"filename with backslash", "FILE|a\\b|0|", ErrBadFileName},
		{"filename dot", "FILE|.|0|", ErrBadFileName},
		{"empty filename", "FILE||0|", ErrBadFileName},
		{"empty input", "", io.EOF},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewReader(strings.NewReader(tt.in)).Read(); !errors.Is(err, tt.want) {
				t.Fatalf("Read(%q) error = %v, want %v", tt.in, err, tt.want)
			}
		})
	}
}
