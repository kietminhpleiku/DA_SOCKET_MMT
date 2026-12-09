package app

import (
	"bufio"
	"context"
	"fmt"

	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/chat"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/discovery"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/files"
	"github.com/kietminhpleiku/DA_SOCKET_MMT/internal/tui"
)

type Config struct {
	Name      string
	ID        string
	TCPPort   int
	UDPPort   int
	Downloads string
	Broadcast string
	Plain     bool
}

type App struct {
	cfg    Config
	ui     *tui.UI
	disc   *discovery.Service
	engine *chat.Engine
	state  *State
}

func Run(ctx context.Context, cfg Config) error {
	if cfg.Downloads == "" {
		cfg.Downloads = "downloads"
	}

	ui := tui.NewWithOptions("> ", cfg.Plain)
	defer ui.Close()

	state := NewState()

	engine, err := chat.New(chat.Config{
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
	}, ui.Printf)
	if err != nil {
		return err
	}
	defer engine.Close()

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
		cfg:    cfg,
		ui:     ui,
		disc:   disc,
		engine: engine,
		state:  state,
	}

	ui.Printf("[*] %s (id=%s) listening on TCP :%d, UDP :%d", cfg.Name, cfg.ID, cfg.TCPPort, cfg.UDPPort)
	ui.Printf("[*] Downloads directory: %s | Type /help for commands.", cfg.Downloads)

	lines := ui.ReadLines()
	discEvents := disc.Events()
	chatEvents := engine.Events()

	for {
		select {
		case <-ctx.Done():
			return nil

		case line, ok := <-lines:
			if !ok {
				return nil
			}
			if a.handleInput(line) {
				return nil
			}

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

func (a *App) handleDiscoveryEvent(ev discovery.Event) {
	switch ev.Kind {
	case discovery.PeerOnline:
		a.state.EnsurePeer(ev.Peer.ID, ev.Peer.Name, ev.Peer.Addr())
		a.ui.Printf("[*] %s (%s:%d) is online", ev.Peer.Name, ev.Peer.IP, ev.Peer.TCPPort)
	case discovery.PeerUpdated:
		a.state.EnsurePeer(ev.Peer.ID, ev.Peer.Name, ev.Peer.Addr())
		a.ui.Printf("[*] %s is now %s", ev.Peer.Name, ev.Peer.Status)
	case discovery.PeerOffline:
		a.ui.Printf("[*] %s went offline", ev.Peer.Name)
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
			a.ui.Printf("[*] Connected to %s (%s)", ev.Session.Name, ev.Session.Addr)
		} else {
			a.ui.Printf("[*] %s connected (%s)", ev.Session.Name, ev.Session.Addr)
		}

	case chat.Disconnected:
		if ev.Session == nil {
			return
		}
		if p := a.state.Partner(); p != nil && p.PeerID == ev.Session.PeerID {
			a.state.SetPartner(nil)
			a.ui.SetPrompt("> ")
			a.ui.Printf("[*] %s disconnected. Returned to main prompt.", ev.Session.Name)
		} else {
			a.ui.Printf("[*] %s disconnected.", ev.Session.Name)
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
			a.ui.Printf("[%s] %s", ev.Session.Name, ev.Text)
		} else {
			a.ui.Printf("[*] New message from %s (%d unread)", ev.Session.Name, unread)
		}

	case chat.Error:
		if ev.Err != nil {
			a.ui.Printf("[!] %s", fmt.Sprint(ev.Err))
		}
	}
}
