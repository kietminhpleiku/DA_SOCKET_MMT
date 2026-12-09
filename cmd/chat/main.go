package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/app"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

func main() {
	name := flag.String("name", "", "display name, no spaces (required)")
	tcpPort := flag.Int("port", 5000, "TCP port to listen on; omitted or 0 picks the first free port from 5000")
	udpPort := flag.Int("udp", 9999, "UDP discovery port (same on every peer)")
	downloads := flag.String("downloads", "downloads", "directory for received files")
	broadcast := flag.String("broadcast", "", "override broadcast target (debugging only)")
	plain := flag.Bool("plain", false, "disable raw terminal mode")
	idFlag := flag.String("id", "", "optional 8-hex-char peer id (random if omitted)")
	flag.Parse()

	if *name == "" {
		fmt.Fprintln(os.Stderr, "chat: --name is required")
		flag.Usage()
		os.Exit(2)
	}

	// A --port the user did not type means "pick one": pass 0 so the app
	// takes the first free port from 5000 instead of failing when the
	// default is already in use. An explicit --port keeps failing loudly.
	explicitPort := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "port" {
			explicitPort = true
		}
	})
	listenPort := *tcpPort
	if !explicitPort {
		listenPort = 0
	}
	if !presence.ValidName(*name) {
		fmt.Fprintf(os.Stderr, "chat: invalid --name %q (1-32 runes, no spaces or '|')\n", *name)
		os.Exit(2)
	}

	id := strings.ToLower(strings.TrimSpace(*idFlag))
	if id == "" {
		var raw [4]byte
		if _, err := rand.Read(raw[:]); err != nil {
			fmt.Fprintf(os.Stderr, "chat: generate peer id: %v\n", err)
			os.Exit(1)
		}
		id = hex.EncodeToString(raw[:])
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := app.Run(ctx, app.Config{
		Name:      *name,
		ID:        id,
		TCPPort:   listenPort,
		UDPPort:   *udpPort,
		Downloads: *downloads,
		Broadcast: *broadcast,
		Plain:     *plain,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err) // package errors already carry their prefix
		os.Exit(1)
	}
}
