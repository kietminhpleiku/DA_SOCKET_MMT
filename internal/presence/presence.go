package presence

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Kind string

const (
	KindHello Kind = "HELLO"
	KindBye   Kind = "BYE"
)

type Status string

const (
	StatusOnline Status = "online"
	StatusAway   Status = "away"
)

func (s Status) Valid() bool {
	return s == StatusOnline || s == StatusAway
}

type Presence struct {
	Kind    Kind
	Name    string
	TCPPort int
	Status  Status
	ID      string
}

func (p Presence) Validate() error {
	if !ValidName(p.Name) {
		return errors.New("presence: invalid name")
	}
	switch p.Kind {
	case KindHello:
		if p.TCPPort < 1 || p.TCPPort > 65535 {
			return errors.New("presence: invalid tcp port")
		}
		if !p.Status.Valid() {
			return errors.New("presence: invalid status")
		}
	case KindBye:
	default:
		return errors.New("presence: unknown kind")
	}
	if p.ID != "" && !validID(p.ID) {
		return errors.New("presence: invalid id")
	}
	return nil
}

func validID(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' ||
			c >= 'a' && c <= 'f' ||
			c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func ValidName(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	if n := utf8.RuneCountInString(s); n < 1 || n > 32 {
		return false
	}
	for _, r := range s {
		switch {
		case r == '|':
			return false
		case r == ' ':
			return false
		case !unicode.IsPrint(r):
			return false
		}
	}
	return true
}

// Encode renders p as a single UDP payload. Every field is terminated by '|',
// including the last one, matching docs/PROTOCOL.md §1.
func Encode(p Presence) string {
	p.ID = strings.ToLower(p.ID)

	switch p.Kind {
	case KindHello:
		// HELLO|<name>|<tcpPort>|<status>|<id>|
		return fmt.Sprintf("%s|%s|%d|%s|%s|", p.Kind, p.Name, p.TCPPort, p.Status, p.ID)
	case KindBye:
		// BYE|<name>|<id>|
		return fmt.Sprintf("%s|%s|%s|", p.Kind, p.Name, p.ID)
	}

	return ""
}

func decodeHello(parts []string) (Presence, error) {
	if len(parts) < 4 || len(parts) > 6 {
		return Presence{}, fmt.Errorf("presence: invalid number of parts in HELLO: %d", len(parts))
	}

	if len(parts) == 6 && parts[5] != "" {
		return Presence{}, errors.New("presence: HELLO kind has extra fields")
	}

	name := parts[1]
	if !ValidName(name) {
		return Presence{}, errors.New("presence: invalid name")
	}

	port, err := strconv.Atoi(parts[2])
	if err != nil || port < 1 || port > 65535 {
		return Presence{}, errors.New("presence: invalid tcp port")
	}

	status := Status(parts[3])
	if !status.Valid() {
		return Presence{}, fmt.Errorf("presence: invalid status %q", parts[3])
	}

	id := ""
	if len(parts) >= 5 {
		id = strings.ToLower(parts[4])
	}
	if id != "" && !validID(id) {
		return Presence{}, errors.New("presence: invalid id")
	}
	id = strings.ToLower(id)

	return Presence{Kind: KindHello, Name: name, TCPPort: port, Status: status, ID: id}, nil
}

func decodeBye(parts []string) (Presence, error) {
	if len(parts) < 2 || len(parts) > 4 {
		return Presence{}, fmt.Errorf("presence: invalid number of parts in BYE: %d", len(parts))
	}

	if len(parts) == 4 && parts[3] != "" {
		return Presence{}, errors.New("presence: BYE kind has extra fields")
	}

	name := parts[1]
	if !ValidName(name) {
		return Presence{}, errors.New("presence: invalid name")
	}

	id := ""
	if len(parts) >= 3 {
		id = strings.ToLower(parts[2])
	}
	if id != "" && !validID(id) {
		return Presence{}, errors.New("presence: invalid id")
	}
	id = strings.ToLower(id)

	return Presence{Kind: KindBye, Name: name, ID: id}, nil
}

// Choose 1200 because it is below the IPv6 minimum link MTU (1232), which means any path that can carry IPv6 at all
// can carry a 1200-byte UDP datagram unfragmented.
const MaxDatagram = 1200

func Decode(b []byte) (Presence, error) {
	if len(b) == 0 {
		return Presence{}, errors.New("presence: empty datagram")
	}

	if len(b) > MaxDatagram {
		return Presence{}, errors.New("presence: datagram too large")
	}

	s := strings.TrimRight(string(b), "\r\n")
	parts := strings.Split(s, "|")

	switch Kind(parts[0]) {
	case KindHello:
		return decodeHello(parts)
	case KindBye:
		return decodeBye(parts)
	default:
		return Presence{}, errors.New("presence: unknown kind")
	}
}
