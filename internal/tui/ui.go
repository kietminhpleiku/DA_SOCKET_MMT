package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

type UI struct {
	mu        sync.Mutex
	prompt    string
	out       io.Writer
	in        *os.File
	editor    *lineEditor
	lines     chan string
	done      chan struct{}
	closeOnce sync.Once
	raw       bool
	restore   func()
}

func New(prompt string) *UI {
	return NewWithOptions(prompt, false)
}

func NewWithOptions(prompt string, plain bool) *UI {
	if prompt == "" {
		prompt = "> "
	}

	u := &UI{
		prompt: prompt,
		out:    os.Stdout,
		in:     os.Stdin,
		editor: newLineEditor(),
		lines:  make(chan string, 32),
		done:   make(chan struct{}),
	}

	if !plain && u.in != nil {
		if restore, ok := enableRawMode(u.in); ok {
			u.raw = true
			u.restore = restore
			renderPromptLocked(u.out, u.prompt, u.editor.buf, u.editor.cursor)
		}
	}

	if u.raw {
		go u.readRawLoop()
	} else {
		go u.readPlainLoop()
	}

	return u
}

func (u *UI) SetPrompt(prompt string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.prompt = prompt
	if u.raw {
		renderPromptLocked(u.out, u.prompt, u.editor.buf, u.editor.cursor)
	}
}

func (u *UI) Printf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if !strings.HasSuffix(msg, "\n") {
		msg += "\n"
	}

	u.mu.Lock()
	defer u.mu.Unlock()

	if u.raw {
		_, _ = io.WriteString(u.out, "\r\033[K"+normalizeCRLF(msg))
		renderPromptLocked(u.out, u.prompt, u.editor.buf, u.editor.cursor)
		return
	}
	_, _ = io.WriteString(u.out, msg)
}

func (u *UI) ReadLines() <-chan string { return u.lines }

func (u *UI) Close() {
	u.closeOnce.Do(func() {
		close(u.done)
		u.mu.Lock()
		if u.raw {
			_, _ = io.WriteString(u.out, "\r\033[K")
			if u.restore != nil {
				u.restore()
			}
			u.raw = false
		}
		u.mu.Unlock()
	})
}

func (u *UI) readRawLoop() {
	defer close(u.lines)

	var pending []byte
	buf := make([]byte, 256)

	for {
		n, err := u.in.Read(buf)
		if n > 0 {
			pending = append(pending, buf[:n]...)
			events, rest := decodeKeys(pending)
			pending = append(pending[:0], rest...)

			for _, ev := range events {
				u.mu.Lock()
				line, submitted, sig := u.editor.apply(ev)
				if sig == keyCtrlC || (sig == keyCtrlD && len(u.editor.buf) == 0) {
					u.mu.Unlock()
					return
				}
				if submitted {
					_, _ = io.WriteString(u.out, "\r\033[K")
					renderPromptLocked(u.out, u.prompt, u.editor.buf, u.editor.cursor)
					u.mu.Unlock()

					select {
					case u.lines <- line:
					case <-u.done:
						return
					}
					continue
				}
				if u.raw {
					renderPromptLocked(u.out, u.prompt, u.editor.buf, u.editor.cursor)
				}
				u.mu.Unlock()
			}
		}
		if err != nil {
			return
		}
	}
}

func (u *UI) readPlainLoop() {
	defer close(u.lines)

	sc := bufio.NewScanner(u.in)
	sc.Buffer(make([]byte, 4096), 128<<10)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r\n")
		select {
		case u.lines <- line:
		case <-u.done:
			return
		}
	}
}
