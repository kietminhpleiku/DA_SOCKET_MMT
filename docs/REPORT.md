# Report outline (5–10 pages)

1. Introduction and objectives
2. Architecture: components, packages, data model
3. Thread/goroutine model and the single terminal writer
4. Protocol: UDP presence, TCP framing, handshake, file connection
5. Console UI: raw mode, redraw, portability
6. Problems and solutions (reuse-port, partial reads, dual connections, Windows console)
7. Testing: automated + manual matrix, Wireshark figures
8. Limitations and future work
9. References: Beej's Guide, Go `net` docs, RFC 768, RFC 793

Screenshots to collect: `/list` with 3 peers, unread notice, typing-preserved redraw,
file progress at 40% and 100%, UDP capture, TCP handshake.
