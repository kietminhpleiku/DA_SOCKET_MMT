# LAN Chat & File Sharing

A peer-to-peer chat and file-sharing client for the local network. Every user runs the same
console program: it discovers the other instances automatically, shows who is online, lets you
talk to one person at a time, and sends files with a progress indicator.

**Go standard library only — no third-party modules.** TCP is used for chat and files, UDP for
discovery and presence.

> **Status:** repository scaffold. Package boundaries, protocol and contracts are fixed; the
> runtime behaviour is implemented milestone by milestone (see [PLAN.md](PLAN.md) §7).

---

## Contents

- [Features](#features)
- [Requirements](#requirements)
- [Build](#build)
- [Run](#run)
- [Commands](#commands)
- [Three instances on one machine](#three-instances-on-one-machine)
- [How it works](#how-it-works)
- [Protocol](#protocol)
- [Project layout](#project-layout)
- [Testing](#testing)
- [Troubleshooting](#troubleshooting)
- [Team and milestones](#team-and-milestones)
- [Limitations](#limitations)

---

## Features

| Area | Behaviour |
|---|---|
| Discovery | Broadcasts a `HELLO` presence every 3 s on UDP `:9999`; peers silent for 10 s are removed |
| Presence | `online` / `away` status, shown in `/list`; online/offline notices in the console |
| Chat | 1-to-1 over TCP, both directions on one connection, message framing with explicit lengths |
| Multi-peer | Switch partners with `/chat`; messages from others are counted as unread |
| Files | Dedicated TCP connection per transfer, percentage progress, saved to `downloads/` |
| Console | Raw terminal mode; incoming output never destroys the half-typed line |
| Robustness | Handshake and dial timeouts, partial-read handling, `.part` cleanup, graceful shutdown |

---

## Requirements

- **Go 1.22 or newer** (the module pins `go 1.22`).
- Two or more computers on the same LAN/Wi-Fi, **or** two or three instances on one machine.
- Free ports: **UDP 9999** (shared by all peers) and one **TCP port per instance** (5000, 5001, …).
- Linux, macOS, or Windows 10+.

No `go get` is needed. `go.mod` has no `require` block, and `go mod tidy` keeps it that way.

---

## Build

```bash
git clone https://github.com/kietminhpleiku/DA_SOCKET_MMT.git DA_SOCKET_MMT
cd DA_SOCKET_MMT

go build -o bin/chat ./cmd/chat     # current platform
# or
make build
```

Cross-compile for the demo machines:

```bash
make cross      # bin/chat-linux-amd64, bin/chat-windows-amd64.exe, bin/chat-darwin-arm64
```

---

## Run

Start one instance per person:

```bash
# Laptop 1
./bin/chat --name Quan

# Laptop 2 (same flags, different name; port only needs to change on the same host)
./bin/chat --name Minh

# Windows
bin\chat.exe --name Lan
```

| Flag | Default | Meaning |
|---|---|---|
| `--name` | *(required)* | Display name. No spaces, max 32 characters, must be unique on the LAN. |
| `--port` | `5000` | TCP port this instance listens on. Omitted (or `0`): the first free port from 5000 upward, so several instances on one host work without passing ports. An explicit port that is taken still fails. |
| `--udp` | `9999` | UDP discovery port. **Must be identical on every peer.** |
| `--downloads` | `downloads` | Directory where received files are written (created if missing). |
| `--broadcast` | *(auto)* | Override the broadcast target, e.g. `192.168.1.255:9999`. Debugging only. |
| `--plain` | `false` | Disable raw terminal mode. Enabled automatically when stdin is not a TTY. |

Startup prints the name, TCP/UDP ports, download directory, and the machine's IPv4 addresses:

```
LAN Chat & File Sharing — Quan
[*] Listening on TCP :5000
[*] Discovery on UDP :9999 (broadcast)
[*] Downloads: /home/quan/DA_SOCKET_MMT/downloads
[*] Local IPv4: 192.168.1.12
Type /help for commands.
```

---

## Commands

Plain text is sent to the current partner. Anything starting with `/` is a command.

| Command | Description |
|---|---|
| `/help` | Show all commands |
| `/list` | Numbered online peers: name, `IP:port`, status; `*` marks the current partner |
| `/chat <name\|number>` | Open (or switch to) a chat with a peer |
| `<text>` | Send a message to the current partner |
| `/send <file>` | Send a file to the current partner; paths may contain spaces |
| `/leave` | Detach from the current chat; the connection stays open, so unread counting continues |
| `/status <online\|away>` | Change your status and broadcast it immediately |
| `/quit`, `/exit` | Send `BYE`, close sockets, restore the terminal |

Output prefixes: `[*]` informational, `[!]` error, `[Name]` chat line.

### Example

```
> /list
  1. Minh   (192.168.1.15:5000) online
  2. Lan    (192.168.1.20:5000) away
> /chat 1
[*] Connected to Minh (192.168.1.15:5000)
[Quan] Hi Minh, are you ready for the demo?
[Minh] Yes! Send me the slides
[*] New message from Lan (1 unread)
> /send slides.pdf
[*] Sending slides.pdf (2.4 MB) ... 100% done
```

When a message arrives while you are typing, the line is erased, the message is printed, and
your text is restored:

```
[Quan] it's not enough content
[Minh] ok, which part?          ← inserted above
> you can che_                  ← still here
```

---

## Three instances on one machine

```bash
./scripts/run3.sh          # builds, then starts Quan :5001, Minh :5002, Huy :5003
```

or manually, in three terminals:

```bash
./bin/chat --name Quan --port 5001
./bin/chat --name Minh --port 5002
./bin/chat --name Huy  --port 5003
```

All three bind UDP `9999` at the same time. That works because the socket sets
`SO_REUSEADDR` + `SO_REUSEPORT` before binding, and UDP broadcasts are delivered to every
socket in the reuse group. The TCP port must be unique per instance.

On a shared Wi-Fi where client isolation is enabled (hotel, some campus APs), broadcasts never
arrive. Use a phone hotspot or a switch with the laptops on the same subnet.

---

## How it works

```
┌────────────┐   UDP :9999 broadcast    ┌────────────┐
│  Peer A    │◄────────────────────────►│  Peer B    │
│            │  HELLO|name|port|status  │            │
│            │                          │            │
│            │   TCP :5000 / :5000      │            │
│            │◄────────────────────────►│            │
└────────────┘   HELLO, MSG, FILE, BYE  └────────────┘
```

- **Discovery** — every instance broadcasts its presence every 3 s and listens on the same UDP
  port. A peer not heard from for 10 s is dropped. The peer's IP is taken from the UDP source
  address, never from the payload.
- **Chat** — `/chat` dials the peer's TCP port and sends a `HELLO` handshake so the receiver
  knows who connected. The same socket carries both directions.
- **Files** — each transfer opens a **separate** TCP connection marked `mode=file`. A large
  `FILE` frame would otherwise block chat frames behind the connection's write lock.
- **Console** — one goroutine owns the terminal. Asynchronous output uses `\r` + `\033[K` to
  erase the input line, prints the message, then redraws `> ` plus the typed buffer.

---

## Protocol

Short version (full tables in [docs/PROTOCOL.md](docs/PROTOCOL.md)):

```
UDP  HELLO|<name>|<tcp_port>|<status>|<id>       every 3 s
     BYE|<name>|<id>

TCP  HELLO|<name>|<id>|<tcp_port>|<mode>|        first frame both ways: dialler, then acceptor
     MSG|<len>|<utf-8 bytes>|
     FILE|<filename>|<size>|<raw bytes>|         exactly <size> bytes, then the closing bar
     BYE|
```

Every length is a **byte** count, and every receiver loops until it has read exactly that many
bytes. `mode` is `chat` (MSG frames both ways) or `file` (one FILE frame per connection, then
BYE). Limits: 512 B per header field, 64 KiB per message, 180 B per filename, 4 GiB per file.
There is no error frame on the wire: a rejected frame closes the connection and the
receiver prints a local notice.

---

## Project layout

```
DA_SOCKET_MMT/
├── cmd/chat/main.go          flags, wiring, exit codes              [C]
├── internal/
│   ├── presence/                UDP presence codec                    [A]
│   ├── discovery/               broadcast, listen, peer table, sweep  [A]
│   ├── wire/                    TCP framing: Frame, Reader, Writer    [B]
│   ├── chat/                    engine, sessions, connections         [B]
│   ├── files/                   send/receive, progress, cleanup       [C]
│   ├── tui/                     raw mode, redraw, output lock         [C]
│   └── app/                     event loop, commands, unread state    [C]
├── docs/                        protocol, contracts, demo, report
├── scripts/                     run3.sh, demo.ps1
├── downloads/                   received files (git-ignored)
├── PLAN.md                      full project plan
└── go.mod                       module, zero dependencies
```

One owner per package (A/B/C — see [PLAN.md](PLAN.md) §6). The import graph is acyclic:
`app → {discovery, chat, files}`, `chat → wire`, `files → wire`, `discovery → presence`.

---

## Testing

```bash
go test ./...            # unit + integration tests
go test -race ./...      # race detector (required before the demo)
go vet ./...
gofmt -l .
```

The manual matrix for the report — 3 instances on one host, 3 machines on Wi-Fi, typing while
receiving, 0 B/1 KB/20 MB files, `kill -9` mid-chat, Wi-Fi unplugged mid-transfer — is in
[PLAN.md](PLAN.md) §8.2.

Wireshark evidence (A):

```text
udp.port == 9999
tcp.flags.syn == 1 && tcp.flags.ack == 0
tcp.port == 5000      → Follow → TCP Stream
```

---

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| Nobody appears in `/list` | Different `--udp` ports, different subnets, or AP client isolation. Allow the binary through the firewall (Windows prompts on first run). |
| Peers appear, `/chat` fails | TCP port blocked by the firewall, or the peer just quit. Check `--port` and retry `/chat`. |
| `address already in use` on UDP 9999 | Another program owns the port. Pick another `--udp` **on every peer**. |
| Garbled characters on Windows | Run `chcp 65001` before starting, or use ASCII names. |
| Prompt behaves strangely | Use `--plain`, or run in a real terminal rather than an IDE console. |
| Terminal broken after a crash | `reset` (Linux/macOS) or close and reopen the window. |
| Transfer stops at 99% | Peer disconnected; the partial `*.part` file is deleted automatically. |

---

## Team and milestones

| Member | Subsystem | Packages |
|---|---|---|
| **A** | Presence plane | `presence`, `discovery` |
| **B** | Control plane | `wire`, `chat` |
| **C** | Application + data plane | `files`, `tui`, `app`, `cmd` |

| Milestone | Gate |
|---|---|
| M1 | TCP echo and UDP send/receive spikes |
| M2 | Peers appear/disappear on 2+ machines; `/list`, `/status` |
| M3 | Bidirectional chat; unread from a third peer |
| M4 | File transfer with progress; typing survives incoming output |
| M5 | Error handling, report, Wireshark captures, 10-minute demo |

Details, estimates and the communication plan are in [PLAN.md](PLAN.md).

---

## Limitations

- LAN only. No NAT traversal; peers must be on the same broadcast domain.
- Plaintext traffic and no authentication — anyone on the LAN can read or spoof messages.
- No group chat, no delivery when the peer is offline, no transfer resume.
- History and unread counters live in memory and are lost on exit.
- Files larger than 4 GiB are rejected.
- Cursor math assumes one terminal column per rune; wide CJK/emoji input may misplace it.
