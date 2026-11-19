# Wire protocol

This is the contract between the presence plane (A) and the control/data planes (B, C).
It is implemented by `internal/presence` (UDP) and `internal/wire` (TCP).

## 1. UDP presence — port 9999

```
HELLO|<name>|<tcp_port>|<status>|<id>
BYE|<name>|<id>
```

| Field | Rule |
|---|---|
| `name` | 1–32 runes, no space, no `|`, no control characters |
| `tcp_port` | 1–65535 |
| `status` | `online` or `away` |
| `id` | 8 hex chars, required, random per process; case-insensitive, normalized to lowercase |
| datagram | ≤ 1200 bytes |

- Exactly the fields above, separated by `|`, with no trailing separator. Frames with a
  missing or malformed `id` are dropped.
- Receivers tolerate trailing CR/LF so hand-typed `nc` tests work.
- Sent every 3 s, plus immediately on `/status` and once at startup.
- A peer is removed after 10 s without a `HELLO`.
- The peer IP is the UDP source address, never a payload field.
- `BYE` removes the peer immediately on a graceful `/quit`.

## 2. TCP framing — per-connection port

```
HELLO|<name>|<id>|<tcp_port>|<mode>|
MSG|<len>|<utf-8 bytes>|
FILE|<filename>|<size>|<raw bytes>|
BYE|
```

| Field | Limit | On violation |
|---|---|---|
| header field | 512 bytes | close with a protocol notice |
| message | 64 KiB | refuse to send / reject on receive |
| filename | 180 bytes | sanitize or reject |
| file size | 4 GiB | reject before reading |
| handshake | 5 s deadline | close |
| unknown type | — | close with a notice |

- `HELLO` is always the first frame, sent by the dialler; `mode=chat` or `mode=file`.
- Lengths count **bytes**, not runes. The receiver loops until it has read exactly that many.
- A `FILE` frame is followed by exactly `<size>` raw bytes; the next frame starts after them.
- File transfers use their own connection (`mode=file`) so chat is never blocked behind a
  multi-megabyte frame. The receiver never uses a `fileOnly` connection for messages.

## 3. Lifecycle

```
dial → HELLO → (MSG | FILE)* → BYE → close
EOF / timeout → drop connection, keep session and history, notify the user
```
