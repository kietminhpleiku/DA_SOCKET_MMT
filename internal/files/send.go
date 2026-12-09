package files

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

// fileDialTimeout bounds connecting to a peer for a transfer.
var fileDialTimeout = 5 * time.Second

// fileWriteTimeout bounds one write of a file header or body chunk. A peer that
// stops reading therefore fails the transfer instead of blocking the sender
// forever; the deadline is refreshed for every chunk, so a slow but progressing
// peer is not penalised. A non-positive value disables per-chunk deadlines.
var fileWriteTimeout = 30 * time.Second

type Config struct {
	Name     string
	ID       string
	Port     int
	PeerID   string
	PeerName string
}

// SendAsync starts a file transfer in the background. It keeps the original
// fire-and-forget contract; callers that need to observe completion or cancel a
// transfer use Send with a context. A nil logf is allowed.
func SendAsync(cfg Config, addr, path string, logf func(string, ...any)) {
	go func() {
		_ = Send(context.Background(), cfg, addr, path, logf)
	}()
}

// Send transfers one file and returns once the transfer finished, failed, or
// ctx was cancelled. Cancellation closes the connection, so a peer that stopped
// reading cannot hold the transfer open. The error is returned for callers that
// track the transfer; the human-readable progress and failure notices still go
// through logf.
func Send(ctx context.Context, cfg Config, addr, path string, logf func(string, ...any)) error {
	if logf == nil {
		logf = func(string, ...any) {}
	}

	f, err := os.Open(path)
	if err != nil {
		logf("[!] Cannot open %q: %v", path, err)
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		logf("[!] Cannot stat %q: %v", path, err)
		return err
	}
	if info.IsDir() {
		logf("[!] %q is a directory, not a file", path)
		return fmt.Errorf("files: %q is a directory", path)
	}

	size := info.Size()
	if size > wire.MaxFileSize {
		logf("[!] File %q exceeds maximum size (%s)", path, FormatBytes(wire.MaxFileSize))
		return wire.ErrFileTooLarge
	}

	baseName, err := SanitizeFileName(filepath.Base(path))
	if err != nil {
		logf("[!] Invalid file name %q: %v", filepath.Base(path), err)
		return err
	}

	target := cfg.PeerName
	if target == "" {
		target = addr
	}

	logf("[*] Sending %s (%s) to %s...", baseName, FormatBytes(size), target)

	// cancelled converts an expected teardown error into context.Canceled so a
	// shutdown is not reported (or printed) as a peer failure.
	cancelled := func() error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return fmt.Errorf("files: send %s: %w", baseName, ctxErr)
		}
		return nil
	}

	dialer := net.Dialer{Timeout: fileDialTimeout}
	nc, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		if ctxErr := cancelled(); ctxErr != nil {
			return ctxErr
		}
		logf("[!] Failed to send %s to %s: %v", baseName, target, err)
		return err
	}
	defer nc.Close()

	// Cancellation interrupts a blocked read or write immediately.
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	defer stop()

	r := wire.NewReader(nc)
	w := wire.NewWriter(nc)

	_ = nc.SetDeadline(time.Now().Add(wire.HandshakeTimeout))
	if err := w.Hello(cfg.Name, cfg.ID, cfg.Port, wire.ModeFile); err != nil {
		if ctxErr := cancelled(); ctxErr != nil {
			return ctxErr
		}
		logf("[!] Handshake failed for %s: %v", baseName, err)
		return err
	}
	hello, err := r.Read()
	if err != nil {
		if ctxErr := cancelled(); ctxErr != nil {
			return ctxErr
		}
		logf("[!] Handshake failed for %s: %v", baseName, err)
		return err
	}
	_ = nc.SetDeadline(time.Time{})

	if hello.Type != wire.TypeHello || hello.Mode != wire.ModeFile {
		logf("[!] %s rejected file transfer mode", target)
		return fmt.Errorf("files: %s rejected file transfer mode", target)
	}
	if cfg.PeerID != "" && hello.ID != strings.ToLower(cfg.PeerID) {
		logf("[!] Peer ID mismatch on %s", addr)
		return fmt.Errorf("files: peer ID mismatch on %s", addr)
	}

	lastBucket := 0
	// A dedicated writer per transfer applies a write deadline before each
	// header and chunk write; the handshake and BYE keep their own deadlines.
	body := wire.NewWriter(&deadlineWriter{conn: nc, timeout: fileWriteTimeout})
	err = body.File(baseName, size, f, func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := int((done * 100) / total)
		bucket := pct / 25
		if bucket > lastBucket && pct < 100 && total >= 256<<10 {
			lastBucket = bucket
			logf("[*] Sending %s: %d%% (%s / %s)", baseName, bucket*25, FormatBytes(done), FormatBytes(total))
		}
	})
	if err != nil {
		if ctxErr := cancelled(); ctxErr != nil {
			// Shutdown or an explicit cancel: do not report a failure the peer
			// did not cause, and do not print after the UI is closing.
			return ctxErr
		}
		logf("[!] Transfer of %s interrupted: %v", baseName, err)
		return err
	}

	if ctxErr := cancelled(); ctxErr != nil {
		return ctxErr
	}
	_ = nc.SetWriteDeadline(time.Now().Add(time.Second))
	_ = w.Bye()
	logf("[*] Sent %s (%s) to %s — 100%% Done.", baseName, FormatBytes(size), target)
	return nil
}

// deadlineWriter refreshes the connection write deadline before every write, so
// each file chunk is bounded on its own.
type deadlineWriter struct {
	conn    net.Conn
	timeout time.Duration
}

func (d *deadlineWriter) Write(p []byte) (int, error) {
	if d.timeout > 0 {
		if err := d.conn.SetWriteDeadline(time.Now().Add(d.timeout)); err != nil {
			return 0, err
		}
	}
	return d.conn.Write(p)
}
