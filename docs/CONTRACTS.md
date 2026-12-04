# Package contracts

Signatures frozen at the end of S0. Any change needs a one-line ADR entry here and a
5-minute sync with the consumer (see PLAN.md §6.9).

```go
// presence — owner A
Encode(Presence) string
Decode([]byte) (Presence, error)
ValidName(string) bool
(Presence).Validate() error

// discovery — owner A
Start(Config) (*Service, error)
(*Service).Events() <-chan Event
(*Service).Table() *Table
(*Service).SetStatus(string)
(*Service).Close() error

// wire — owner B
NewReader(io.Reader) *Reader
(*Reader).Read() (Frame, error)
NewWriter(io.Writer) *Writer
(*Writer).Hello(name, id string, port int, mode string) error
(*Writer).Msg(string) error
(*Writer).File(name string, size int64, src io.Reader, progress func(done, total int64)) error
(*Writer).Bye() error
// Frame.Body (FILE only): io.Reader yielding exactly Size bytes; must be drained
// before the next Read, else Read returns ErrBodyNotConsumed.

// chat — owner B
New(Config, logf func(string, ...any)) (*Engine, error)
(*Engine).ConnectAsync(peerID, name, addr string)
(*Engine).Send(*Session, string) error
(*Engine).Session(peerID string) *Session // nil if unknown; Event.Session is also set
(*Engine).Events() <-chan Event
(*Engine).Close() error
// Config also carries the seam C implements:
OnFile func(peerID, peerName string, r *bufio.Reader, name string, size int64) error

// files — owner C
SendAsync(cfg Config, addr, path string, logf func(string, ...any))
Receive(downloads string, r io.Reader, name string, size int64, progress func(done, total int64)) (string, error)

// tui — owner C
New(prompt string) *UI
(*UI).Printf(format string, args ...any)
(*UI).ReadLines() <-chan string
(*UI).Close()
```

## Change log

| Date | Change | Consumers |
|---|---|---|
| — | initial freeze | — |
| 2026-11-07 | presence gains `(Presence).Validate() error` for the send path | discovery (A) |
