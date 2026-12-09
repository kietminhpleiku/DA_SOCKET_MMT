package app

import (
	"bufio"
	"context"
	"fmt"
	"time"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/files"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/tui"
)

type Config struct {
	Name      string
	ID        string
	TCPPort   int // 0 = not chosen: listen on the first free port from 5000
	UDPPort   int
	Downloads string
	Broadcast string
	Plain     bool
}

// uiPrinter is the small display surface the app loop needs. *tui.UI
// implements it; tests use a fake to exercise the real loop.
type uiPrinter interface {
	Printf(format string, args ...any)
	SetPrompt(prompt string)
}

type App struct {
	cfg       Config
	ui        uiPrinter
	disc      *discovery.Service
	engine    *chat.Engine
	state     *State
	sends     *sendQueue
	transfers *transferTracker
}

// sendDrainTimeout bounds graceful shutdown after input ends. On timeout the
// worker is cancelled; Engine.Close then interrupts any stalled write.
var sendDrainTimeout = 5 * time.Second

func Run(ctx context.Context, cfg Config) error {
	if cfg.Downloads == "" {
		cfg.Downloads = "downloads"
	}

	ui := tui.NewWithOptions("> ", cfg.Plain)
	defer ui.Close()

	state := NewState()

	chatCfg := chat.Config{
		Name: cfg.Name,
		ID:   cfg.ID,
		Port: cfg.TCPPort,
		OnFile: func(peerID, peerName string, r *bufio.Reader, name string, size int64) error {
			ui.Printf("[*] Receiving %s (%s) from %s...", name, files.FormatBytes(size), peerName)
			lastBucket := 0
			savedPath, err := files.Receive(cfg.Downloads, r, name, size, func(done, total int64) {
				if total <= 0 {
					return
				}
				pct := int((done * 100) / total)
				bucket := pct / 25
				if bucket > lastBucket && pct < 100 && total >= 256<<10 {
					lastBucket = bucket
					ui.Printf("[*] Receiving %s: %d%% (%s / %s)", name, bucket*25, files.FormatBytes(done), files.FormatBytes(total))
				}
			})
			if err != nil {
				return err
			}
			ui.Printf("[*] Saved %s from %s -> %s (100%% Done.)", name, peerName, savedPath)
			return nil
		},
	}

	// TCPPort 0 means "not chosen": listen on the first free port from 5000
	// so instances sharing a host do not have to pick ports by hand. An
	// explicit port that is taken still fails loudly.
	var (
		engine *chat.Engine
		err    error
	)
	if cfg.TCPPort == 0 {
		engine, cfg.TCPPort, err = startEngine(chatCfg, ui.Printf, autoPortStart, autoPortTries)
	} else {
		engine, err = chat.New(chatCfg, ui.Printf)
	}
	if err != nil {
		return err
	}
	defer engine.Close()

	sends := newSendQueue(sendQueueCapacity, engine.Send)
	// Registered after engine.Close so cancellation runs first.
	defer sends.cancel()

	// Outgoing file transfers belong to this run: shutdown cancels them and waits
	// (bounded) before the send queue and the engine are torn down. Registered
	// after sends.cancel so it runs before the queue cancellation and before
	// Engine.Close closes inbound connections.
	transfers := newTransferTracker(ctx)
	defer func() { _ = transfers.shutdown(transferDrainTimeout) }()

	disc, err := discovery.Start(discovery.Config{
		Name:      cfg.Name,
		ID:        cfg.ID,
		TCPPort:   cfg.TCPPort,
		UDPPort:   cfg.UDPPort,
		Broadcast: cfg.Broadcast,
	})
	if err != nil {
		return err
	}
	defer disc.Close()

	a := &App{
		cfg:       cfg,
		ui:        ui,
		disc:      disc,
		engine:    engine,
		state:     state,
		sends:     sends,
		transfers: transfers,
	}

	ui.Printf("[*] %s (id=%s) listening on TCP :%d, UDP :%d", cfg.Name, cfg.ID, cfg.TCPPort, cfg.UDPPort)
	ui.Printf("[*] Downloads directory: %s | Type /help for commands.", cfg.Downloads)

	lines := ui.ReadLines()
	discEvents := disc.Events()
	chatEvents := engine.Events()

	a.runLoop(ctx, lines, discEvents, chatEvents, ui.RawMode)
	return nil
}

// runLoop processes user input and network events. Explicit /quit or /exit,
// raw input ending (Ctrl-C, Ctrl-D, or a read error), and context cancellation
// stop the send queue immediately. Only a plain-mode EOF drains sends that were
// already accepted, bounded by sendDrainTimeout.
func (a *App) runLoop(ctx context.Context, lines <-chan string, discEvents <-chan discovery.Event, chatEvents <-chan chat.Event, rawMode func() bool) {
	sends := a.sends

	var drainC <-chan time.Time
	draining := false
	startDrain := func() {
		if draining {
			return
		}
		draining = true
		lines = nil
		sends.closeInput()
		drainC = time.After(sendDrainTimeout)
	}

	for {
		select {
		case <-ctx.Done():
			sends.cancel()
			return

		case <-drainC:
			sends.cancel()
			a.ui.Printf("[!] Timed out waiting for queued messages to send.")
			return

		case line, ok := <-lines:
			if !ok {
				if rawMode != nil && rawMode() {
					sends.cancel()
					return
				}
				startDrain()
				continue
			}
			if a.handleInput(line) {
				sends.cancel()
				return
			}

		case res, ok := <-sends.results():
			if !ok {
				return
			}
			a.handleSendResult(res)

		case ev, ok := <-discEvents:
			if !ok {
				discEvents = nil
				continue
			}
			a.handleDiscoveryEvent(ev)

		case ev, ok := <-chatEvents:
			if !ok {
				chatEvents = nil
				continue
			}
			a.handleChatEvent(ev)
		}
	}
}

// handleDiscoveryEvent prints one notice per status transition: "is now
// online", "is now away", "is now offline". Updates that do not change the
// peer's status (name or port edits, repeated same-value announcements) stay
// silent.
func (a *App) handleDiscoveryEvent(ev discovery.Event) {
	switch ev.Kind {
	case discovery.PeerOnline:
		a.state.EnsurePeer(ev.Peer.ID, ev.Peer.Name, ev.Peer.Addr())
		a.state.SetPeerStatus(ev.Peer.ID, string(ev.Peer.Status))
		a.ui.Printf("[*] %s is now %s", sanitizeLine(ev.Peer.Name), sanitizeLine(string(ev.Peer.Status)))
	case discovery.PeerUpdated:
		a.state.EnsurePeer(ev.Peer.ID, ev.Peer.Name, ev.Peer.Addr())
		if a.state.SetPeerStatus(ev.Peer.ID, string(ev.Peer.Status)) {
			a.ui.Printf("[*] %s is now %s", sanitizeLine(ev.Peer.Name), sanitizeLine(string(ev.Peer.Status)))
		}
	case discovery.PeerOffline:
		// Clear the recorded status so a later HELLO counts as a transition.
		a.state.SetPeerStatus(ev.Peer.ID, "")
		a.ui.Printf("[*] %s is now offline", sanitizeLine(ev.Peer.Name))
	}
}

func (a *App) handleChatEvent(ev chat.Event) {
	switch ev.Kind {
	case chat.Connected:
		if ev.Session == nil {
			return
		}
		a.state.EnsurePeer(ev.Session.PeerID, ev.Session.Name, ev.Session.Addr)
		if p := a.state.Partner(); p != nil && p.PeerID == ev.Session.PeerID {
			a.ui.Printf("[*] Connected to %s (%s)", sanitizeLine(ev.Session.Name), ev.Session.Addr)
		} else {
			a.ui.Printf("[*] %s connected (%s)", sanitizeLine(ev.Session.Name), ev.Session.Addr)
		}

	case chat.Disconnected:
		if ev.Session == nil {
			return
		}
		if p := a.state.Partner(); p != nil && p.PeerID == ev.Session.PeerID {
			a.state.SetPartner(nil)
			a.ui.SetPrompt("> ")
			a.ui.Printf("[*] %s disconnected. Returned to main prompt.", sanitizeLine(ev.Session.Name))
		} else {
			a.ui.Printf("[*] %s disconnected.", sanitizeLine(ev.Session.Name))
		}

	case chat.Message:
		if ev.Session == nil {
			return
		}
		isCurrent, unread := a.state.RecordIncoming(
			ev.Session.PeerID,
			ev.Session.Name,
			ev.Session.Addr,
			ev.Text,
			ev.At,
		)
		if isCurrent {
			a.ui.Printf("%s", chatLine(ev.Session.Name, ev.Text))
		} else {
			a.ui.Printf("[*] New message from %s (%d unread)", sanitizeLine(ev.Session.Name), unread)
		}

	case chat.Error:
		if ev.Err != nil {
			a.ui.Printf("[!] %s", sanitizeLine(fmt.Sprint(ev.Err)))
		}
	}
}

// handleSendResult applies a worker result on the event loop. History is
// recorded only after the network write succeeded, and the selected partner is
// the one captured with the request even if the user has switched chats.
func (a *App) handleSendResult(res sendResult) {
	if res.Err != nil {
		a.ui.Printf("[!] Failed to send message to %s: %v", sanitizeLine(res.Partner.Name), res.Err)
		return
	}
	a.recordSendResult(res)
	a.ui.Printf("%s", chatLine(a.cfg.Name, res.Text))
}

// recordSendResult is the state-only half of handleSendResult so the
// success-only history policy can be tested without the terminal UI.
func (a *App) recordSendResult(res sendResult) bool {
	if res.Err != nil {
		return false
	}
	a.state.RecordOutgoing(
		res.Partner.PeerID,
		res.Partner.Name,
		res.Partner.Addr,
		a.cfg.Name,
		res.Text,
		time.Now(),
	)
	return true
}
