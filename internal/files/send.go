package files

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/wire"
)

type Config struct {
	Name     string
	ID       string
	Port     int
	PeerID   string
	PeerName string
}

func SendAsync(cfg Config, addr, path string, logf func(string, ...any)) {
	if logf == nil {
		logf = func(string, ...any) {}
	}
	go sendFile(cfg, addr, path, logf)
}

func sendFile(cfg Config, addr, path string, logf func(string, ...any)) {
	f, err := os.Open(path)
	if err != nil {
		logf("[!] Cannot open %q: %v", path, err)
		return
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		logf("[!] Cannot stat %q: %v", path, err)
		return
	}
	if info.IsDir() {
		logf("[!] %q is a directory, not a file", path)
		return
	}

	size := info.Size()
	if size > wire.MaxFileSize {
		logf("[!] File %q exceeds maximum size (%s)", path, FormatBytes(wire.MaxFileSize))
		return
	}

	baseName, err := SanitizeFileName(filepath.Base(path))
	if err != nil {
		logf("[!] Invalid file name %q: %v", filepath.Base(path), err)
		return
	}

	target := cfg.PeerName
	if target == "" {
		target = addr
	}

	logf("[*] Sending %s (%s) to %s...", baseName, FormatBytes(size), target)

	nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		logf("[!] Failed to send %s to %s: %v", baseName, target, err)
		return
	}
	defer nc.Close()

	r := wire.NewReader(nc)
	w := wire.NewWriter(nc)

	_ = nc.SetDeadline(time.Now().Add(wire.HandshakeTimeout))
	if err := w.Hello(cfg.Name, cfg.ID, cfg.Port, wire.ModeFile); err != nil {
		logf("[!] Handshake failed for %s: %v", baseName, err)
		return
	}
	hello, err := r.Read()
	if err != nil {
		logf("[!] Handshake failed for %s: %v", baseName, err)
		return
	}
	_ = nc.SetDeadline(time.Time{})

	if hello.Type != wire.TypeHello || hello.Mode != wire.ModeFile {
		logf("[!] %s rejected file transfer mode", target)
		return
	}
	if cfg.PeerID != "" && hello.ID != strings.ToLower(cfg.PeerID) {
		logf("[!] Peer ID mismatch on %s", addr)
		return
	}

	lastBucket := 0
	err = w.File(baseName, size, f, func(done, total int64) {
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
		logf("[!] Transfer of %s interrupted: %v", baseName, err)
		return
	}

	_ = nc.SetWriteDeadline(time.Now().Add(time.Second))
	_ = w.Bye()
	logf("[*] Sent %s (%s) to %s — 100%% Done.", baseName, FormatBytes(size), target)
}
