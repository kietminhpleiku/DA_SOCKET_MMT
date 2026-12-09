package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/files"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/presence"
)

func (a *App) handleInput(line string) (quit bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}

	if !strings.HasPrefix(trimmed, "/") {
		a.sendChatMessage(line)
		return false
	}

	cmd, arg, _ := strings.Cut(trimmed, " ")
	cmd = strings.ToLower(cmd)
	arg = strings.TrimSpace(arg)

	switch cmd {
	case "/list":
		a.cmdList()
	case "/chat":
		a.cmdChat(arg)
	case "/send":
		a.cmdSend(arg)
	case "/leave":
		a.cmdLeave()
	case "/status":
		a.cmdStatus(arg)
	case "/help":
		a.cmdHelp()
	case "/quit", "/exit":
		return true
	default:
		a.ui.Printf("[!] Unknown command %q. Type /help to see all commands.", cmd)
	}
	return false
}

func (a *App) cmdList() {
	peers := a.disc.Table().Snapshot()
	a.state.SetLastList(peers)

	if len(peers) == 0 {
		a.ui.Printf("[*] No peers online.")
		return
	}

	for i, p := range peers {
		unread := a.state.UnreadCount(p.ID)
		if unread > 0 {
			a.ui.Printf("%d. %s (%s:%d) %s [%d unread]", i+1, sanitizeLine(p.Name), p.IP, p.TCPPort, sanitizeLine(string(p.Status)), unread)
		} else {
			a.ui.Printf("%d. %s (%s:%d) %s", i+1, sanitizeLine(p.Name), p.IP, p.TCPPort, sanitizeLine(string(p.Status)))
		}
	}
}

func (a *App) cmdChat(target string) {
	if target == "" {
		a.ui.Printf("[!] Usage: /chat <name|number>")
		return
	}

	peerID, name, addr, ok := a.resolveTarget(target)
	if !ok {
		return
	}

	a.state.EnsurePeer(peerID, name, addr)
	a.state.SetPartner(&Partner{PeerID: peerID, Name: name, Addr: addr})
	a.ui.SetPrompt("[" + sanitizeLine(name) + "]> ")

	unread := a.state.DrainUnread(peerID)
	sess := a.engine.Session(peerID)
	if sess != nil && sess.Connected() {
		if len(unread) > 0 {
			a.ui.Printf("[*] Switched to %s (%d unread):", sanitizeLine(name), len(unread))
			for _, m := range unread {
				a.ui.Printf("%s", chatLine(m.Sender, m.Text))
			}
		} else {
			a.ui.Printf("[*] Switched to %s (%s)", sanitizeLine(name), addr)
		}
		return
	}

	if len(unread) > 0 {
		a.ui.Printf("[*] Unread messages from %s (%d):", sanitizeLine(name), len(unread))
		for _, m := range unread {
			a.ui.Printf("%s", chatLine(m.Sender, m.Text))
		}
	}
	a.ui.Printf("[*] Connecting to %s (%s)...", sanitizeLine(name), addr)
	a.engine.ConnectAsync(peerID, name, addr)
}

func (a *App) resolveTarget(target string) (peerID, name, addr string, ok bool) {
	live := a.disc.Table().Snapshot()

	if idx, err := strconv.Atoi(target); err == nil {
		list := a.state.LastList()
		if len(list) == 0 {
			list = live
		}
		if idx < 1 || idx > len(list) {
			a.ui.Printf("[!] Invalid peer number %d. Use /list to check online users.", idx)
			return "", "", "", false
		}
		p := list[idx-1]
		return p.ID, p.Name, p.Addr(), true
	}

	var matches []discovery.Peer
	for _, p := range live {
		if p.Name == target {
			matches = append(matches, p)
		}
	}
	if len(matches) == 0 {
		for _, p := range live {
			if strings.EqualFold(p.Name, target) {
				matches = append(matches, p)
			}
		}
	}
	if len(matches) == 1 {
		p := matches[0]
		return p.ID, p.Name, p.Addr(), true
	}
	if len(matches) > 1 {
		a.ui.Printf("[!] Multiple users named %q are online. Use /list and /chat <number>.", target)
		return "", "", "", false
	}

	for _, ps := range a.state.KnownPeers() {
		if strings.EqualFold(ps.Name, target) && ps.Addr != "" {
			return ps.PeerID, ps.Name, ps.Addr, true
		}
	}

	a.ui.Printf("[!] User %q is offline or not found.", target)
	return "", "", "", false
}

func (a *App) sendChatMessage(text string) {
	partner := a.state.Partner()
	if partner == nil {
		a.ui.Printf("[!] No active chat. Use /list and /chat <name|number> first.")
		return
	}

	sess := a.engine.Session(partner.PeerID)
	if sess == nil || !sess.Connected() {
		a.ui.Printf("[!] Not connected to %s. Use /chat %s to reconnect.", sanitizeLine(partner.Name), sanitizeLine(partner.Name))
		return
	}

	req := sendRequest{Partner: *partner, Session: sess, Text: text}
	if a.sends == nil || !a.sends.enqueue(req) {
		a.ui.Printf("[!] Send queue is full; message to %s was not sent.", sanitizeLine(partner.Name))
	}
}

func (a *App) cmdSend(rawPath string) {
	path := strings.Trim(rawPath, `"'`)
	if path == "" {
		a.ui.Printf("[!] Usage: /send <file>")
		return
	}

	partner := a.state.Partner()
	if partner == nil {
		a.ui.Printf("[!] No active chat. Use /chat <name|number> before /send.")
		return
	}

	addr := partner.Addr
	for _, p := range a.disc.Table().Snapshot() {
		if p.ID == partner.PeerID {
			addr = p.Addr()
			break
		}
	}

	fcfg := files.Config{
		Name:     a.cfg.Name,
		ID:       a.cfg.ID,
		Port:     a.cfg.TCPPort,
		PeerID:   partner.PeerID,
		PeerName: partner.Name,
	}

	send := func(ctx context.Context) {
		// Send reports its own progress and failure through the UI; the returned
		// error is only for a caller that tracks the transfer.
		_ = files.Send(ctx, fcfg, addr, path, a.ui.Printf)
	}
	if a.transfers == nil {
		// Defensive only; Run always installs a tracker.
		files.SendAsync(fcfg, addr, path, a.ui.Printf)
		return
	}
	if !a.transfers.start(send) {
		a.ui.Printf("[!] Cannot send file: the app is shutting down.")
	}
}

func (a *App) cmdLeave() {
	partner := a.state.Partner()
	if partner == nil {
		a.ui.Printf("[*] You are not currently in a chat.")
		return
	}
	a.state.SetPartner(nil)
	a.ui.SetPrompt("> ")
	a.ui.Printf("[*] Left chat with %s.", sanitizeLine(partner.Name))
}

func (a *App) cmdStatus(raw string) {
	status := strings.ToLower(raw)
	if !presence.Status(status).Valid() {
		a.ui.Printf("[!] Usage: /status <online|away>")
		return
	}
	a.disc.SetStatus(status)
	a.ui.Printf("[*] Status set to %s.", status)
}

// helpText is deliberately multiline: the command help is trusted local text,
// so it is printed without the single-line message sanitizer.
const helpText = "Available commands:\n" +
	"  /list                  Show online users\n" +
	"  /chat <name|number>    Open chat with an online user\n" +
	"  <text>                 Send a message to the current chat partner\n" +
	"  /send <file>           Send a file to the current chat partner\n" +
	"  /leave                 Leave the current chat\n" +
	"  /status <online|away>  Change your presence status\n" +
	"  /help                  Show this help message\n" +
	"  /quit                  Exit the application"

func (a *App) cmdHelp() {
	a.ui.Printf("%s", helpText)
}
