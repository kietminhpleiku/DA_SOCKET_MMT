package tui

import "unicode/utf8"

type keyKind int

const (
	keyRune keyKind = iota
	keyEnter
	keyBackspace
	keyDelete
	keyLeft
	keyRight
	keyUp
	keyDown
	keyHome
	keyEnd
	keyKillBefore
	keyKillAfter
	keyKillWord
	keyCtrlC
	keyCtrlD
)

type keyEvent struct {
	kind keyKind
	r    rune
}

type lineEditor struct {
	buf     []rune
	cursor  int
	history []string
	histIdx int
	draft   []rune
}

func newLineEditor() *lineEditor {
	return &lineEditor{histIdx: -1}
}

func (e *lineEditor) apply(ev keyEvent) (line string, submitted bool, signal keyKind) {
	switch ev.kind {
	case keyRune:
		e.buf = append(e.buf, 0)
		copy(e.buf[e.cursor+1:], e.buf[e.cursor:])
		e.buf[e.cursor] = ev.r
		e.cursor++
	case keyEnter:
		out := string(e.buf)
		if out != "" && (len(e.history) == 0 || e.history[len(e.history)-1] != out) {
			e.history = append(e.history, out)
		}
		e.buf = e.buf[:0]
		e.cursor = 0
		e.histIdx = -1
		e.draft = nil
		return out, true, 0
	case keyBackspace:
		if e.cursor > 0 {
			copy(e.buf[e.cursor-1:], e.buf[e.cursor:])
			e.buf = e.buf[:len(e.buf)-1]
			e.cursor--
		}
	case keyDelete:
		if e.cursor < len(e.buf) {
			copy(e.buf[e.cursor:], e.buf[e.cursor+1:])
			e.buf = e.buf[:len(e.buf)-1]
		}
	case keyLeft:
		if e.cursor > 0 {
			e.cursor--
		}
	case keyRight:
		if e.cursor < len(e.buf) {
			e.cursor++
		}
	case keyHome:
		e.cursor = 0
	case keyEnd:
		e.cursor = len(e.buf)
	case keyKillBefore:
		if e.cursor > 0 {
			copy(e.buf, e.buf[e.cursor:])
			e.buf = e.buf[:len(e.buf)-e.cursor]
			e.cursor = 0
		}
	case keyKillAfter:
		e.buf = e.buf[:e.cursor]
	case keyKillWord:
		if e.cursor > 0 {
			i := e.cursor
			for i > 0 && e.buf[i-1] == ' ' {
				i--
			}
			for i > 0 && e.buf[i-1] != ' ' {
				i--
			}
			copy(e.buf[i:], e.buf[e.cursor:])
			e.buf = e.buf[:len(e.buf)-(e.cursor-i)]
			e.cursor = i
		}
	case keyUp:
		if len(e.history) > 0 {
			if e.histIdx == -1 {
				e.draft = append([]rune(nil), e.buf...)
				e.histIdx = len(e.history) - 1
			} else if e.histIdx > 0 {
				e.histIdx--
			}
			e.buf = []rune(e.history[e.histIdx])
			e.cursor = len(e.buf)
		}
	case keyDown:
		if e.histIdx != -1 {
			if e.histIdx < len(e.history)-1 {
				e.histIdx++
				e.buf = []rune(e.history[e.histIdx])
			} else {
				e.histIdx = -1
				e.buf = append([]rune(nil), e.draft...)
				e.draft = nil
			}
			e.cursor = len(e.buf)
		}
	case keyCtrlC, keyCtrlD:
		return "", false, ev.kind
	}
	return "", false, 0
}

func decodeKeys(data []byte) (events []keyEvent, rest []byte) {
	for len(data) > 0 {
		b := data[0]
		if b == 0x1b {
			if len(data) == 1 {
				return events, data
			}
			if data[1] == '[' || data[1] == 'O' {
				end := -1
				for i := 2; i < len(data); i++ {
					if data[i] >= 0x40 && data[i] <= 0x7e {
						end = i
						break
					}
				}
				if end == -1 {
					if len(data) > 8 {
						data = data[1:]
						continue
					}
					return events, data
				}
				seq := string(data[:end+1])
				data = data[end+1:]
				switch seq {
				case "\x1b[A", "\x1bOA":
					events = append(events, keyEvent{kind: keyUp})
				case "\x1b[B", "\x1bOB":
					events = append(events, keyEvent{kind: keyDown})
				case "\x1b[C", "\x1bOC":
					events = append(events, keyEvent{kind: keyRight})
				case "\x1b[D", "\x1bOD":
					events = append(events, keyEvent{kind: keyLeft})
				case "\x1b[H", "\x1bOH", "\x1b[1~", "\x1b[7~":
					events = append(events, keyEvent{kind: keyHome})
				case "\x1b[F", "\x1bOF", "\x1b[4~", "\x1b[8~":
					events = append(events, keyEvent{kind: keyEnd})
				case "\x1b[3~":
					events = append(events, keyEvent{kind: keyDelete})
				}
				continue
			}
			data = data[1:]
			continue
		}

		switch b {
		case '\r', '\n':
			events = append(events, keyEvent{kind: keyEnter})
			data = data[1:]
		case 0x7f, 0x08:
			events = append(events, keyEvent{kind: keyBackspace})
			data = data[1:]
		case 0x01:
			events = append(events, keyEvent{kind: keyHome})
			data = data[1:]
		case 0x03:
			events = append(events, keyEvent{kind: keyCtrlC})
			data = data[1:]
		case 0x04:
			events = append(events, keyEvent{kind: keyCtrlD})
			data = data[1:]
		case 0x05:
			events = append(events, keyEvent{kind: keyEnd})
			data = data[1:]
		case 0x0b:
			events = append(events, keyEvent{kind: keyKillAfter})
			data = data[1:]
		case 0x15:
			events = append(events, keyEvent{kind: keyKillBefore})
			data = data[1:]
		case 0x17:
			events = append(events, keyEvent{kind: keyKillWord})
			data = data[1:]
		default:
			if b < 0x20 {
				data = data[1:]
				continue
			}
			if !utf8.FullRune(data) {
				return events, data
			}
			r, size := utf8.DecodeRune(data)
			events = append(events, keyEvent{kind: keyRune, r: r})
			data = data[size:]
		}
	}
	return events, nil
}
