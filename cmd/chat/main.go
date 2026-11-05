package main

import (
	"flag"
	"fmt"
	"os"
)

// Command chat is a peer-to-peer LAN chat and file-sharing client.
//
// This file is the composition root: it parses flags, constructs the four
// subsystems (discovery, chat, files, tui) and hands control to internal/app.
// See PLAN.md §3.1 for the package graph.
//
// TODO(C): wire the subsystems once their constructors exist (milestones M2–M4).
func main() {
	name := flag.String("name", "", "display name, no spaces (required)")
	tcpPort := flag.Int("port", 5000, "TCP port to listen on")
	udpPort := flag.Int("udp", 9999, "UDP discovery port (same on every peer)")
	downloads := flag.String("downloads", "downloads", "directory for received files")
	broadcast := flag.String("broadcast", "", "override broadcast target (debugging only)")
	plain := flag.Bool("plain", false, "disable raw terminal mode")
	flag.Parse()

	if *name == "" {
		fmt.Fprintln(os.Stderr, "chat: --name is required")
		flag.Usage()
		os.Exit(2)
	}

	fmt.Fprintf(os.Stderr, "chat: %q tcp=:%d udp=:%d downloads=%s plain=%v broadcast=%q\n",
		*name, *tcpPort, *udpPort, *downloads, *plain, *broadcast)
	fmt.Fprintln(os.Stderr, "chat: scaffold only — runtime behaviour is implemented in milestones M2–M4 (see PLAN.md §7)")
	os.Exit(1)
}
