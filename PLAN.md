# LAN Chat & File Sharing — Project Plan

**Course assignment:** Socket Programming Project — LAN Chat & File Sharing (Command-Line)
**Team size:** 3
**Language / dependencies:** Go only, **standard library only** (zero third-party modules)
**Target platforms:** Linux, Windows 10+, macOS
**Status:** Plan for review — no application code written yet.

---

## 1. Goal, constraints, scope

### 1.1 Goal

A single console binary that, when run by several people on the same LAN/Wi-Fi:

1. Discovers other running instances automatically (UDP broadcast).
2. Shows who is online, with their status.
3. Lets the user open a chat with a peer and exchange messages in both directions.
4. Transfers files with a percentage indicator, saving them to `downloads/`.
5. Keeps the input line usable while messages and file progress arrive.
6. Handles disconnects, timeouts, bad input, and interrupted transfers without crashing.

### 1.2 Hard constraints

| Constraint | Consequence for the design |
|---|---|
| Go standard library only | No `golang.org/x/term`, no TUI framework, no config libs. Raw terminal mode is implemented with `syscall` + `unsafe` (stdlib), behind build tags. |
| Command-line interface | No GUI, no web UI. ANSI escape sequences for redraw. |
| Native socket API | `net`, `net.PacketConn`, `net.TCPConn`; UDP broadcast; no wrappers. |
| Same binary for everyone | One `main`, flags for name/ports/paths. |
| 3 peers minimum for the demo | Multiple instances per machine must work (see §3.4). |

### 1.3 In scope

- Peer discovery, presence, status (`online`/`away`), offline timeout.
- 1-to-1 chat with message history, unread counters, partner switching.
- File send/receive with progress and partial-file cleanup.
- Typing-while-receiving redraw.
- Graceful shutdown, error handling, unit + integration tests.
- README, report, Wireshark evidence, demo script.

### 1.4 Out of scope (state this in the report)

- Encryption, authentication, identity verification.
- Group chat, message persistence across restarts, offline delivery.
- NAT traversal / internet-wide operation (LAN only).
- Resume of interrupted file transfers.
- NAT/firewall configuration automation.

---

## 2. Deliverables and grading map

| # | Deliverable | Owner | Evidence |
|---|---|---|---|
| D1 | Source code + README (install, run, test) | All | repo, `go build ./...`, `go test ./...` |
| D2 | Report, 5–10 pages | Member C (editor) + all | `REPORT.md` / PDF |
| D3 | Wireshark captures + explanation | Member A | `docs/captures/*.png`, notes in report |
| D4 | 10-minute live demo on 2+ computers | All | `docs/DEMO.md` |

| Rubric criterion | Points | Primary implementation | Where it is proven |
|---|---:|---|---|
| UDP discovery, online list, status | 15 | `internal/discovery`, `internal/presence` | unit tests, 3-instance run, `/list` |
| TCP chat, send/receive anytime, multiple peers | 20 | `internal/chat`, sessions | integration test, 3-peer demo |
| File transfer, progress, correct save | 15 | `internal/files`, dedicated data connection | hash comparison of sent/received files |
| Console UI, typing not broken | 15 | `internal/tui` | manual matrix + screen recording |
| Protocol design + framing | 10 | `internal/wire`, `internal/presence`, §4 | unit tests, report protocol section |
| Error handling + stability | 10 | timeouts, cleanup, `-race` tests | failure-injection checklist |
| Report | 10 | `REPORT.md` | review against §10 outline |
| Demo + code quality | 5 | `docs/DEMO.md`, `go vet`, `gofmt` | rehearsal |

---

## 3. Architecture

### 3.1 Shape

One process, one binary, seven internal packages, **one owner per package** (A/B/C are the team roles from §6). The import graph is acyclic and deliberately mirrors the team graph: `app` depends on `discovery`, `chat`, and `files`; `chat` and `files` depend on `wire`; `discovery` depends on `presence`. `chat` never imports `files` — the acceptor calls a function hook that `app` injects — so B never depends on C. That is also why the original single `protocol` package is split into `presence` and `wire`: a package edited by two people would create a permanent A↔B communication edge (see §6.1).

```
cmd/chat/main.go              flags, wiring, exit codes                [C]
        │
     internal/app                event loop, commands, unread policy        [C]
      │      │      │
      │      │      └── internal/tui        terminal UI, ANSI (~5 h)        [C]
      │      ├───────── internal/files      disk I/O, progress, cleanup     [C]
      │      │                  └── internal/wire   file frame framing     [B]
      │      └───────── internal/chat       sessions, conns, routing        [B]
      │                       └── internal/wire    TCP framing             [B]
      └──────────────── internal/discovery  UDP peers, timeout              [A]
                              └── internal/presence  UDP datagrams           [A]
```

### 3.2 Goroutine model (mirrors the brief §5.1)

| Goroutine | Blocks on | Responsibility | Shutdown |
|---|---|---|---|
| `main` / app loop | `select` over channels + signals | Commands, session state, printing decisions | returns |
| `tui` input reader | stdin | Turn keystrokes into edited line; submit on Enter | stdin closed / quit |
| UDP broadcaster | 3 s ticker | Send `HELLO` presence (and immediate send on `/status`) | `done` channel |
| UDP listener | `ReadFrom` | Parse presence, update table, emit events | socket closed |
| UDP sweeper | 1 s ticker | Remove peers silent > 10 s, emit offline | `done` channel |
| TCP acceptor | `Accept` | Read handshake, spawn per-connection reader | listener closed |
| TCP reader (per connection) | `Read` | `MSG`, `BYE`, EOF handling; hands the raw `FILE` body to the injected handler [C] | conn closed |
| File sender (per transfer) | disk + socket | Stream file on its own TCP connection, print progress [C] | transfer done |

Rules:

- **Exactly one writer to the terminal**: every print goes through `tui.UI`, which holds a mutex and redraws the prompt. No `fmt.Print*` anywhere else.
- Chat state (`current session`, `unread`, `history`) is mutated **only in the app loop**; network goroutines publish events on a buffered channel. This avoids locks around UI policy and keeps `-race` clean.
- Session connection lists and the peer table are mutex-protected because the acceptor and app loop both touch them.

### 3.3 Data model

```
Peer      { ID, Name, Status, IP, TCPPort, LastSeen }        // discovery table, keyed by ID
Session   { PeerID, Name, Addr, conns[], history[], unread }  // one per remote peer, kept after disconnect
Message   { From, Text, At, Read, Incoming }
Conn      { net.Conn, wire.Writer, fileOnly bool }
```

- Keying by **peer ID** (random 8 hex chars generated at startup) makes two instances with the same name, or two peers behind the same IP, behave correctly.
- History is a ring buffer capped at 300 messages per session.
- A session outlives its TCP connections so unread messages and history survive `/leave` and reconnects.

### 3.4 Key flows

**Discovery.** Bind UDP `:9999` with `SO_REUSEADDR` + `SO_REUSEPORT` (POSIX) / `SO_REUSEADDR` (Windows), set `SO_BROADCAST`, send to `255.255.255.255`, `127.255.255.255`, and the directed broadcast of every non-loopback IPv4 interface. Listen on the same socket; ignore datagrams whose ID equals ours. This is what allows 3 instances on one laptop plus real machines on the Wi-Fi.

**Chat.** `/chat` resolves a peer, then dials TCP `ip:tcp_port` (IP taken from the UDP source, not from the payload), sends a `HELLO` handshake frame, and registers the connection in the session. The acceptor reads the handshake and registers the same socket for the other direction, so one TCP connection carries both directions. If both peers dial simultaneously, two connections exist; sending always prefers the outbound one and receiving works on either (documented trade-off; no message duplication because each message is written once).

**File transfer.** A dedicated TCP connection (`HELLO … |file`) carries `FILE|name|size|` + bytes. Rationale: on a single connection, a multi-megabyte `FILE` frame would block chat frames behind the write lock and violate "chatting must keep working". A separate data connection (FTP-style) keeps the chat stream free, makes progress independent, and lets several transfers run at once. Ownership is split at the disk boundary: `wire` (B) writes/reads the frame and its bytes, `files` (C) decides where they go, tracks progress, and cleans up. The receiver never uses a `fileOnly` connection for chat.

**Typing while receiving.** Raw mode (no echo, no line buffering), the typed text lives in a rune buffer. On any asynchronous print: `\r` + `\033[K` → write the line → `\r\n` → redraw `"> " + buffer` and move the cursor back with `\033[<n>D`. All of it under the output mutex.

---

## 4. Wire protocol — the A/B contract (freeze before Sprint 2)

This section (plus `docs/PROTOCOL.md` once the repo exists) is the **only shared artifact between A and B**. `internal/presence` implements §4.1, `internal/wire` implements §4.2; neither imports the other.

### 4.1 UDP presence — port 9999 (owner: A)

```
HELLO|<name>|<tcp_port>|<status>|<id>        status = online | away
BYE|<name>|<id>                              sent on graceful quit
```

- Datagram ≤ 1200 bytes; parse defensively (field count, name validity, port range 1–65535).
- `id` is our extension (the brief's example has 4 fields) and is **required**: 8 hex chars, random per process, case-insensitive. Frames with a missing or malformed id are dropped. No trailing `|`; trailing CR/LF is tolerated on receive so hand-typed `nc` frames work.
- Peer IP is always the UDP source address, never an advertised field.
- Presence every 3 s; peer removed after 10 s of silence; sweeper runs every 1 s.

### 4.2 TCP framing — per-connection port (owner: B)

```
HELLO|<name>|<id>|<tcp_port>|<mode>|     first frame, both directions; mode = chat | file
MSG|<len>|<utf-8 bytes>|                  len = byte length, not rune count
FILE|<filename>|<size>|<raw bytes>|       exactly <size> bytes follow, then the closing bar
BYE|
```

Rules and limits:

| Item | Limit | Behaviour on violation |
|---|---|---|
| Header field | 512 bytes | close connection, print protocol error |
| Message text | 64 KiB | refuse to send; reject on receive |
| File name | 180 bytes, sanitized to a base name | rename/reject |
| File size | 4 GiB | reject before allocating |
| Handshake | 5 s deadline | close connection |
| Unknown frame type | — | close with a notice |

Receiver loops until it has read exactly `<len>` / `<size>` bytes (`io.CopyN` / `io.ReadFull`), never assumes one `Read` = one message. This is the core of the "framing" rubric item and gets dedicated tests with a one-byte-at-a-time reader.

### 4.3 Connection lifecycle

```
dial → HELLO → HELLO reply → (MSG)* → BYE → close                    mode=chat
dial → HELLO → HELLO reply → FILE|<name>|<size>|<bytes>| → BYE → close  mode=file
EOF / timeout → drop connection, keep session and history, print a local notice
```

Both sides send `HELLO` first: the dialler sends its own, then the acceptor
replies with its own on the same connection, echoing the requested `mode`
(`chat` or `file`). Anything other than `HELLO` first closes the connection.

---

## 5. Terminal UI — the only interface

**Decision:** the terminal *is* the UI. No GUI, no web view, no second window. The program owns the terminal while it runs: raw mode, ANSI escapes, one writer, and the prompt on the last line. Peer list, chat history, unread notices, and file progress are all rendered as scrolling text above that line.

We deliberately do **not** use the alternate screen buffer: the transcript stays in the terminal's own scrollback after exit, which is exactly what the demo and the report screenshots need.

### 5.1 Screen model

```
│ scrollback (normal terminal buffer, keeps history)
│ [*] Minh is online (192.168.1.12:5000)
│ [Quan] Hi Minh, are you ready for the demo?
│ [Minh] Yes! Send me the slides
│ [*] New message from Huy (1 unread)
│ [*] Sending slides.pdf ... 40%
└─────────────────────────────────────────────────────────
> you can che_                 ← always the last line
```

Rendering contract:

| # | Rule |
|---|---|
| 1 | Exactly one goroutine may hold the output lock; every print goes through `tui.UI`. No `fmt.Print*` elsewhere. |
| 2 | The last line is always `"> " + typed buffer` plus the cursor position inside it. |
| 3 | Asynchronous output: `\r` + `\033[K` → write the line → `\r\n` → redraw prompt and buffer → `\033[<n>D` to restore the cursor. |
| 4 | ANSI subset only: `\r`, `\n`, `\033[K`, `\033[<n>D`, `\033[2J\033[H` (Ctrl-L only). No colors, no cursor addressing, no scrolling regions. |
| 5 | Messages are single-line: `\r`/`\n` from the wire are replaced with spaces before display. |
| 6 | When stdin is not a TTY, switch to **plain mode** (line scanner, no redraw) so tests, pipes, and CI still work; this is a fallback, not the product UI. |

### 5.2 Commands

| Input | Behaviour |
|---|---|
| `<text>` | Send to current partner; echo `[Me] text` locally |
| `/list` | Numbered peers (name, IP:port, status); `*` marks current partner; remembers the numbering for `/chat <n>` |
| `/chat <name\|number>` | Attach to existing session or dial; prints connect progress/errors |
| `/send <path>` | Send file to current partner; path may contain spaces |
| `/leave` | Detach the view but keep the connection (so unread counting still works) |
| `/status <online\|away>` | Update local status and broadcast immediately |
| `/help` | Command list |
| `/quit`, `/exit` | Send `BYE` (UDP + TCP), close sockets, restore terminal |

### 5.3 Output conventions

```
[*] informational      [!] error      [Name] chat line
```

Startup banner prints: name, TCP port, UDP port, downloads directory, local IPv4 addresses, `/help` hint.

### 5.4 Terminal portability plan

| Platform | Raw mode | Notes |
|---|---|---|
| Linux | `ioctl(TCGETS/TCSETS)` via `syscall.Syscall`, `Termios` | ICANON/ECHO/ISIG off; handle Ctrl-C as a key |
| macOS | same, `TIOCGETA/TIOCSETA` | separate constants file |
| Windows 10+ | `GetConsoleMode` + `SetConsoleMode` through `kernel32` `NewLazyDLL`; enable VT input/processing | UTF-8 console (`chcp 65001`) recommended; ASCII names always safe |
| stdin not a TTY (pipes, CI, this sandbox) | automatic **plain mode**: line scanner, no prompt redraw | guarantees testability and a graceful demo fallback |

Line editing — **minimum**: Enter, backspace, Ctrl-C, Ctrl-D. **Optional if time remains**: ←/→, Home/End, Ctrl-A/E/U/K/W, Ctrl-L. Escape sequences are always consumed, never inserted into the buffer.

Known limitation to document: cursor math assumes one column per rune; wide CJK/emoji input can misplace the cursor. Vietnamese (precomposed) text is fine.

---

## 6. Team plan — 3 members, aligned with Conway's law

### 6.1 The rule, applied deliberately

Conway's law: a system's structure ends up mirroring the communication structure of the team that builds it. We use it in both directions:

- **Team → code.** Each member gets one subsystem with a single published contract, so the import graph *is* the team graph.
- **Code → team (inverse Conway maneuver).** Where the natural design would force two people to share a file, we change the design. The single `internal/protocol` package from the first draft is split into `internal/presence` (A) and `internal/wire` (B) for exactly this reason. A shared package would have created a permanent A↔B communication edge and a file-level merge hotspot.

```
                ┌────────── C: application + data plane ──────────┐
                │  app · files · tui (thin) · cmd · docs/release  │
                └───────▲───────────────────────────▲─────────────┘
        consumes discovery API          consumes chat/wire API
                  ┌───────┴────────┐        ┌────────┴─────────┐
                  │ A: presence    │        │ B: control plane │
                  │ presence ·     │        │ wire · chat      │
                  │ discovery      │        │ (sessions)       │
                  └────────────────┘        └──────────────────┘
                     no import edge, no shared file, no sync needed
```

Three properties follow, and they are the point of the split:

1. **A and B are independent.** They can work for days without talking. Their only common ground is §4, a document.
2. **C is the composition root and the only integrator.** All cross-subsystem knowledge lives in `app`; A and B never import C.
3. **Ownership is disjoint at file level.** No merge conflicts, and every change has exactly one accountable author.

The console UI is **not** a fourth plane. It is a small adapter inside C (§6.2), because the brief's 15% UI score is about not losing typed text — not about building a terminal framework.

### 6.2 Ownership charter

| | A — Presence | B — Control plane | C — Application + data plane |
|---|---|---|---|
| Mission | "Who is on the network, and are they reachable?" | "How do connections and messages move?" | "Where do files go, and what does the user type?" |
| Owns | `internal/presence`, `internal/discovery` | `internal/wire`, `internal/chat` | `internal/files`, `internal/app`, `internal/tui`, `cmd/chat` |
| Publishes | `presence.Decode/Encode`, `discovery.Start/Service/Event/Table` | `wire.Reader/Writer/Frame`, `chat.Engine/Event/Session` | nothing above it; implements the file hook that `app` injects into `chat` |
| Consumes | stdlib only | `wire` + stdlib | all three contracts |
| Never edits | `wire`, `chat`, `files`, `tui`, `app` | `presence`, `discovery`, `files`, `tui`, `app` | internals of A/B without owner review |
| Gate owner | M2 | M3 | M4 (files + typing), M5 |
| Estimate | 22 h | 24 h | 26 h |

**UI scope is fixed at "minimal and compliant".** `tui` is ~5 person-hours and has no milestone of its own (it is a 5-minute check inside M4):

| Must have (rubric) | Optional, only if time remains | Explicitly dropped |
|---|---|---|
| raw mode, `\r` + `\033[K` redraw, buffer preserved | ←/→, Home/End, Ctrl-A/E/U/K/W | history, tab completion, colors |
| Enter, backspace, Ctrl-C, Ctrl-D | Unicode display width for CJK/emoji | resize handling, multi-line editing |
| plain fallback when stdin is not a TTY | Ctrl-L clear screen | alternate screen buffer, mouse, any GUI |

If the schedule slips, drop the optional row first. Never drop the redraw — that is the graded behaviour.

`cmd/chat/main.go` is only flag parsing and construction; business logic stays in `app`, which keeps C's public surface at the binary edge.

### 6.3 Communication topology

Conway's law is about *who must talk to whom*, so we make that explicit instead of leaving it to chance:

| Channel | Participants | Cadence | Topic | Artifact |
|---|---|---|---|---|
| Daily standup | A, B, C | 10 min/day | done / next / blocked | notes in `docs/STANDUP.md` |
| Contract sync | A ↔ C | on demand, ≤ 15 min | discovery events, table snapshot semantics, status timing | `docs/CONTRACTS.md` |
| Contract sync | B ↔ C | on demand, ≤ 15 min | engine events, session lifecycle, file hooks | `docs/CONTRACTS.md` |
| **No scheduled channel** | A ↔ B | — | if it is ever needed, it is a boundary leak | raise in standup |
| Gate review | A, B, C | end of each phase, 30 min | live demo of the gate | checklist in §7 |
| Code review | consumer → producer | per PR | C reviews A and B; A/B review C's use of their API | PR review |

A and B reviewing each other's code is *not* required — they share no dependency. This is the practical payoff: fewer meetings, fewer reviewers, fewer conflicts.

### 6.4 Contract-first bootstrap (how C is not blocked on day 3)

At the end of S0, each owner commits **compiling stubs with final signatures** plus doc comments:

- A: `presence` fully implemented (it is small and pure) + a `discovery.Service` that starts, emits nothing, and closes.
- B: `wire` reader/writer implemented + partial-read tests + a `chat.Engine` that accepts events but never emits.
- C: app skeleton + files stub + flag parsing + `tui` spike **time-boxed to 3 h** + 3-instance launch script, wiring the stubs.

From then on, C builds the CLI against stable stubs while A and B fill in behaviour. Signatures freeze at the end of S0; behaviour may evolve freely. Any signature change needs a one-line entry in `docs/CONTRACTS.md` and a 5-minute sync with C.

### 6.5 Contracts frozen at the end of S0

```go
// presence — owner A
Encode(Presence) string
Decode([]byte) (Presence, error)
ValidName(string) bool

// discovery — owner A
Start(Config) (*Service, error)
(*Service).Events() <-chan Event
(*Service).Table() *Table
(*Service).SetStatus(string)
(*Service).Close() error

// wire — owner B
NewReader(io.Reader) *Reader; (*Reader).Read() (Frame, error)
NewWriter(io.Writer) *Writer
(*Writer).Hello(name, id string, port int, mode string) error
(*Writer).Msg(string) error
(*Writer).File(name string, size int64, src io.Reader, progress func(done, total int64)) error
(*Writer).Bye() error

// chat — owner B
New(Config, logf func(string, ...any)) (*Engine, error)
(*Engine).ConnectAsync(peerID, name, addr string)
(*Engine).Send(*Session, string) error
(*Engine).Events() <-chan Event
(*Engine).Close() error
// Config carries the seam C implements:
OnFile func(peerID, peerName string, r *bufio.Reader, name string, size int64) error

// files — owner C
SendAsync(cfg Config, addr, path string, logf func(string, ...any))
Receive(downloads string, r io.Reader, name string, size int64, progress func(done, total int64)) (string, error)

// tui — owner C (thin adapter)
New(prompt string) *UI
(*UI).Printf(format string, args ...any)
(*UI).ReadLines() <-chan string
(*UI).Close()
```

The first commits are `docs/CONTRACTS.md` (these signatures) and `docs/PROTOCOL.md` (the tables from §4). They are the only two artifacts all three members read.

### 6.6 Task split by phase

| Phase | A — Presence | B — Control plane | C — Application + data plane |
|---|---|---|---|
| **S0** Foundation | presence codec + validation tests; UDP echo spike; discovery stub | wire framing + one-byte-reader tests; TCP echo spike; chat stub + file hook signature | repo, `go.mod`, flags, files stub, app skeleton, **tui spike time-boxed to 3 h**, 3-instance script |
| **S1** Discovery | broadcast/listen with reuse-port, peer table, sweep, self-ignore, 2-service integration test | finish framing limits/errors; session + conn skeleton; handshake read/write | `/list`, `/status`, online/offline notices, startup banner |
| **S2** Chat | status propagation, offline events, edge cases, Wireshark capture #1 | acceptor, per-conn readers, MSG routing, dual-dial handling, `ConnectAsync` | `/chat`, `/leave`, unread + history, switch replay, command errors; file receive/send skeleton |
| **S3** Files + console | invalid datagrams, interface changes, coverage | hook integration, reconnect, transfer teardown | file send/receive complete: progress, `.part` cleanup, parallel transfers, hash test; minimum redraw + `/send` |
| **S4** Hardening | TCP capture #2, README network section, report §4.1/§6 | `-race`, timeouts, README protocol section, report §4.2/§6 | error paths, terminal restore, README main, report assembly, demo script |

Docs are split by ownership, not dumped on C: A and B write the sections about their own subsystems; C writes architecture/UI/integration and does the final edit. Same for the demo: each member drives their own subsystem's part.

### 6.7 Gate ownership (one accountable name per gate)

| Gate | Accountable | Contributors | Pass condition |
|---|---|---|---|
| M1 echo spike | A + B (paired; one spike each) | C (launch script) | both echo paths work; 3 instances launch |
| M2 discovery | **A** | C (`/list`, `/status`) | peers appear ≤ 3 s, disappear ≤ 10 s across machines |
| M3 chat | **B** | C (commands, unread) | bidirectional chat, third peer sees unread |
| M4a file transfer | **C** | B (file hook), A (nothing) | hashes match, chat stays responsive |
| M4b typing check | **C** | — | 5-minute check: typed text survives a message and a progress line |
| M5 release | **C** | A, B (docs, captures) | §11 checklist green, demo rehearsed |

### 6.8 Trade-offs of this split (use this in the report)

**Buys:** disjoint file ownership, no merge conflicts, parallel progress from week 1, review edges that follow dependencies, and an architecture that stays modular because the module boundaries are the team boundaries.

**Costs:** C is the single integrator and the only place where cross-subsystem bugs surface; a contract change touches two people. Mitigations: stubs from day 1, A and B own their own boundary-level integration tests (two discovery services; two chat engines), C's integration work is time-boxed to the first hour of each day, and no member "helps" inside another's package without an explicit handoff.

**UI risk, accepted:** demoting the console means the 15% "typing is not broken" item rests on ~5 hours of work. We keep the minimum compliant redraw and drop only optional editing keys, so the downside is bounded; if it slips entirely we still pass the other 85% and say so in the report's limitations.

**Rejected alternatives:**

| Split | Why not |
|---|---|
| Everyone owns everything | maximum coupling, merge conflicts, no accountability — the anti-Conway baseline |
| By artifact (one writes all tests, one all docs, one all code) | creates a review/test bottleneck and leaves the code author owning three subsystems |
| By layer with a shared `protocol` package | forces A and B to co-edit one package → permanent A↔B edge and merge hotspot |
| UI as a fourth subsystem / one owner | ~5 h of work; would over-allocate a person and starve the network core |
| Split chat vs. files across A and B | introduces an A↔B runtime dependency and blurs the session model |

### 6.9 Boundary-change protocol

When reality disagrees with the contract (it will, around S3):

1. Propose in `docs/CONTRACTS.md` as a short ADR: context, change, impact on consumers.
2. 24-hour comment window; the consumer (C, or A/B if the change is in `app`) must approve.
3. The owning member implements it; the consumer updates in the same PR series.
4. Record it in the report's "problems and solutions" section — boundary changes make good material.

Nothing crosses a package boundary without going through this loop; that is what keeps the Conway mapping from eroding under deadline pressure.

### 6.10 Working agreement

- `main` always builds: nobody merges a red build.
- One feature branch per milestone item; small commits; `gofmt` + `go vet` before push.
- Every package has tests at the boundary it owns (presence bytes, table timing, wire frames, session routing, file hashing).
- Daily 10-minute sync: done / next / blocked.
- Integration happens **every second day**, not only at the end.

---

## 7. Schedule and gates

Assumes ~3 weeks (≈ 20–25 focused hours per member). Adjust dates to the real deadline.

| Phase | Days | Work | Gate (demo-able) |
|---|---|---|---|
| **S0 — Foundation** | 1–2 | Repo, `go.mod`, contracts, echo client/server, 3-instance run script, flags | M1: echo works; 3 instances launch on ports 5001–5003 |
| **S1 — Discovery** | 3–6 | UDP broadcast/listen, reuse-port, peer table, sweep, `/list`, `/status`, online/offline notices | M2: peers appear/disappear across 2 machines within 10 s |
| **S2 — Chat** | 7–10 | Framing, handshake, acceptor, per-conn reader, sessions, `/chat`, `/leave`, unread | M3: two users chat in both directions; third user seen as unread |
| **S3 — Files + console** | 11–14 | File send/receive, progress, cleanup, hash test; minimum redraw (time-boxed); `/send`; plain fallback | M4: send a file mid-chat, hashes match; typed text survives a message |
| **S4 — Hardening + docs** | 15–18 | Error paths, `-race`, timeouts, Wireshark, report, README, demo rehearsal | M5: full 3-machine demo under 10 min, failure injection passes |

Buffer: 2 days before the deadline for the report PDF and a full rehearsal.

Effort estimate: A ≈ 22 h, B ≈ 24 h, C ≈ 26 h, plus ~6 h shared integration/demo. UI is ~5 h of C's 26 h.

---

## 8. Test plan

### 8.1 Automated (stdlib `testing` only)

| Layer | Tests |
|---|---|
| `presence` (A) | encode/decode round-trip; field count and port range; malformed datagram rejected; name validation; missing/malformed id rejected |
| `wire` (B) | round-trip every frame type; UTF-8 length vs rune count; `iotest.OneByteReader` (framing under partial reads); truncated header/body; oversized field/message; file-name sanitization; empty file |
| `discovery` | upsert/idempotence; sweep at 9.9 s vs 10.1 s; snapshot ordering; self-ignore; invalid datagram ignored; two services on one port discover each other (broadcast loopback, skip if the sandbox blocks broadcast) |
| `chat` (B) | session routing (current vs unread vs history); conn selection (chat vs fileOnly); two engines exchange messages over loopback; handshake timeout; file hook invoked with the exact body bytes |
| `files` (C) | byte-for-byte transfer via SHA-256; interrupted transfer deletes `.part`; filename sanitization/collision suffix; progress monotonic; 0-byte file |
| `app` (C) | command parser table (valid, invalid, missing args, numbers, paths with spaces) |

Commands: `go test ./...`, `go test -race ./...`, `go vet ./...`, `gofmt -l .`.

### 8.2 Manual matrix (must be recorded for the report)

1. **3 instances, one laptop**: ports 5001/5002/5003, shared UDP 9999.
2. **3 machines on Wi-Fi**: two laptops + one phone hotspot; note firewall prompts on Windows.
3. **Typing test**: receive a message at each cursor position, with a half-typed Vietnamese name; check no characters are lost or duplicated.
4. **Status**: away appears in others' `/list`, updates within one broadcast interval.
5. **Files**: 0 B, 1 KB, 20 MB, a file with spaces and Unicode in the name, two simultaneous transfers in both directions.
6. **Failures**: `kill -9` mid-chat; unplug Wi-Fi mid-transfer; `/chat` to a peer that just went offline; `/send` a missing file; send to no current partner; invalid commands; duplicate names; `/quit` while a transfer runs.
7. **Terminal**: 80-column window, resize during chat, Ctrl-C, Ctrl-D, piped stdin (`--plain`).

### 8.3 Wireshark evidence (Member A)

- `udp.port == 9999` → presence every 3 s from each peer, 10 s disappearance.
- `tcp.flags.syn == 1 && tcp.flags.ack == 0` → three-way handshake on `/chat`.
- Follow TCP stream → readable `HELLO` / `MSG` / `FILE` framing.
- One capture with `FILE` showing throughput and the separate data connection.
- Save `.pcapng` + annotated PNGs in `docs/captures/`.

---

## 9. Risks and mitigations

| Risk | Impact | Mitigation |
|---|---|---|
| No raw-mode API in stdlib on some OS | UI criterion | `syscall` per-OS files + plain fallback; test on Windows early (S3 start) |
| Two instances on one host fight over UDP 9999 | Demo fails | `SO_REUSEADDR`+`SO_REUSEPORT`, bind `:9999`; verified with 2 sockets receiving one broadcast |
| Wi-Fi blocks broadcast / firewall blocks Go binary | Peers invisible | directed broadcast per interface + 127.255.255.255 + `255.255.255.255`; README firewall steps |
| Chat freezes during file transfer | Rubric loss | separate `file` connection; never hold the chat writer for a transfer |
| File bytes corrupt the chat stream | Crash | strict `io.CopyN` framing, `.part` + rename, hash check in tests |
| Simultaneous dial creates 2 connections | Confusing duplicates | prefer outbound for sending, receive on all, dedupe sessions by peer ID |
| Raw mode leaves the shell broken after a crash | Bad demo | restore in `defer`, handle SIGINT/SIGTERM, `os.Exit` only after restore |
| UTF-8/console encoding on Windows | Garbled names | recommend ASCII names, document `chcp 65001`, flag accepts UTF-8 |
| Scope creep (group chat, GUI) | Missed deadline | §1.4 non-goals are enforced at review |
| Team blocked on interfaces | Idle time | contracts frozen Day 1; mock-free package boundaries |

---

## 10. Report and demo plan

### 10.1 Report (5–10 pages)

1. Introduction & objectives (0.5 p)
2. Architecture: component diagram, package responsibilities, data model (1.5 p)
3. Thread/goroutine model: table from §3.2, why one terminal writer, why events go through one loop (1 p)
4. Protocol: UDP presence and TCP framing tables, handshake, limits, **why the file transfer uses a second connection** (1.5 p)
5. Console UI: raw mode, redraw sequence, line editing, portability matrix (1 p)
6. Problems encountered and solutions: reuse-port, framing under partial reads, dual connections, Windows console, Unicode width (1.5 p)
7. Testing: automated + manual matrix, results, Wireshark figures (1 p)
8. Limitations and future work (0.5 p)
9. References: Beej's Guide, Go `net` docs, RFC 768/793 (0.25 p)

Screenshots needed: `/list` with 3 peers, a chat with an unread notice, the typing-preserved redraw pair, file progress at 40% and 100%, Wireshark UDP and handshake.

### 10.2 Demo script (10 minutes)

1. 0:00 — Three machines, three names, show `/list` on each (discovery + status).
2. 1:30 — A↔B chat, C sends to A → unread badge; A switches to C and sees the backlog.
3. 3:30 — Type a sentence on A while B sends two messages; text is preserved (the key UI moment).
4. 5:00 — `/send` a 20 MB file from A to B while continuing to chat; show percentage and `downloads/`, compare hashes.
5. 7:00 — `/status away`; `/chat` a peer that just quit (error, no crash); `kill -9` the third peer (offline notice).
6. 8:30 — Wireshark: broadcast cadence and one three-way handshake; 30-second protocol explanation.
7. 9:30 — `/quit` on all; shells restored.

---

## 11. Definition of done

- [ ] `go build ./...`, `go vet ./...`, `gofmt -l .` clean; `go test -race ./...` green.
- [ ] `go list -m all` shows only `github.com/kietminhpleiku/DA_SOCKET_MMT` (proof of stdlib-only).
- [ ] All commands in §5.2 implemented with the specified error messages.
- [ ] 3 peers on 2+ machines: discovery ≤ 3 s, offline ≤ 10 s, status updates visible.
- [ ] Chat works in both directions with any combination of who dialled.
- [ ] File transfer: progress, correct SHA-256, `.part` removed on failure, chat responsive throughout.
- [ ] Typing is never lost when a message, a peer event, or file progress arrives.
- [ ] `/quit` restores the terminal on all three platforms.
- [ ] README covers install, run, 3-instance testing, firewall notes, protocol summary.
- [ ] Report PDF, Wireshark captures, and a rehearsed 10-minute demo.

---

## 12. Decisions to confirm before coding

| # | Decision | Proposed default |
|---|---|---|
| 1 | Delivery OS for the demo | Windows laptops + Linux fallback; build both binaries |
| 2 | `/leave` semantics | Detach view, keep TCP connection alive (unread keeps working) |
| 3 | File transfer transport | Dedicated TCP connection per transfer (FTP-style) |
| 4 | Simultaneous dialling | Allow both connections; send on outbound, receive on either |
| 5 | Peer identity | Random 8-hex ID at startup; display name is not unique-constrained |
| 6 | Max file size | 4 GiB; reject larger with a clear message |
| 7 | History persistence | In-memory only, 300 messages per peer |
| 8 | Report language | English (can be translated to Vietnamese) |
| 9 | Timeline | 3 weeks as in §7; confirm the real deadline |
| 10 | Package split `presence` / `wire` instead of one `protocol` | Accepted; required for one-owner-per-package under Conway (§6.1) |
| 11 | Interface | Terminal only: raw mode + ANSI, no GUI, plain fallback for non-TTY; ~5 h adapter, not a subsystem (§5, §6.2) |
