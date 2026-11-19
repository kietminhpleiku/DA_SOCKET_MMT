package presence

import (
	"strings"
	"testing"
)

const testID = "0011aabb"

func TestDecodeAccepts(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Presence
	}{
		{"hello", "HELLO|alice|9999|online|" + testID, Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"hello with lf", "HELLO|alice|9999|online|" + testID + "\n", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"hello with crlf", "HELLO|alice|9999|online|" + testID + "\r\n", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"uppercase id normalized", "HELLO|alice|9999|online|0011AABB", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"away status", "HELLO|alice|9999|away|" + testID, Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusAway, ID: testID}},
		{"multibyte name", "HELLO|Nguyễn|9999|online|deadbeef", Presence{Kind: KindHello, Name: "Nguyễn", TCPPort: 9999, Status: StatusOnline, ID: "deadbeef"}},
		{"bye", "BYE|alice|" + testID, Presence{Kind: KindBye, Name: "alice", ID: testID}},
		{"bye with crlf", "BYE|alice|" + testID + "\r\n", Presence{Kind: KindBye, Name: "alice", ID: testID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode([]byte(tt.in))
			if err != nil {
				t.Fatalf("Decode(%q) returned error: %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("Decode(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestDecodeRejects(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"empty datagram", ""},
		{"unknown kind", "PING|x"},
		{"lowercase kind", "hello|alice|9999|online|" + testID},

		{"port zero", "HELLO|alice|0|online|" + testID},
		{"port too large", "HELLO|alice|65536|online|" + testID},
		{"port not a number", "HELLO|alice|nope|online|" + testID},
		{"bad status", "HELLO|alice|9999|busy|" + testID},
		{"space in name", "HELLO|a b|9999|online|" + testID},
		{"pipe in name", "HELLO|a|b|9999|online|" + testID},
		{"empty name", "HELLO||9999|online|" + testID},
		{"name too long", "HELLO|" + strings.Repeat("a", 33) + "|9999|online|" + testID},

		{"hello without id field", "HELLO|alice|9999|online"},
		{"hello empty id", "HELLO|alice|9999|online|"},
		{"hello trailing pipe", "HELLO|alice|9999|online|" + testID + "|"},
		{"hello two trailing pipes", "HELLO|alice|9999|online|" + testID + "||"},
		{"non-hex id", "HELLO|alice|9999|online|0011aabz"},
		{"short id", "HELLO|alice|9999|online|0011aab"},
		{"extra field", "HELLO|alice|9999|online|" + testID + "|x"},

		{"bye without id field", "BYE|alice"},
		{"bye empty id", "BYE|alice|"},
		{"bye trailing pipe", "BYE|alice|" + testID + "|"},
		{"bye bad id", "BYE|alice|0011aabz"},
		{"bye space in name", "BYE|a b|" + testID},
		{"bye extra field", "BYE|alice|" + testID + "|x"},
		{"bye missing name", "BYE"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if p, err := Decode([]byte(tt.in)); err == nil {
				t.Errorf("Decode(%q) accepted as %+v, want error", tt.in, p)
			}
		})
	}
}

func TestDecodeSizeBounds(t *testing.T) {
	if _, err := Decode(make([]byte, MaxDatagram+1)); err == nil {
		t.Error("oversized datagram accepted")
	}
	// Exactly MaxDatagram bytes is within the limit; it must fail on content, not on size.
	if _, err := Decode(make([]byte, MaxDatagram)); err == nil {
		t.Error("datagram of non-hex bytes accepted")
	}
}

func TestValidName(t *testing.T) {
	tests := []struct {
		name string
		s    string
		want bool
	}{
		{"one rune", "a", true},
		{"32 runes", strings.Repeat("a", 32), true},
		{"33 runes", strings.Repeat("a", 33), false},
		{"32 multibyte runes", strings.Repeat("ệ", 32), true},
		{"empty", "", false},
		{"space", "a b", false},
		{"pipe", "a|b", false},
		{"newline", "a\nb", false},
		{"tab", "a\tb", false},
		{"nul", "a\x00b", false},
		{"bidi override", "a\u202eb", false},
		{"invalid utf-8", "a\xffb", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidName(tt.s); got != tt.want {
				t.Errorf("ValidName(%q) = %v, want %v", tt.s, got, tt.want)
			}
		})
	}
}

func TestEncode(t *testing.T) {
	tests := []struct {
		name string
		p    Presence
		want string
	}{
		{
			"hello",
			Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: "0011AABB"},
			"HELLO|alice|9999|online|0011aabb",
		},
		{
			"hello away",
			Presence{Kind: KindHello, Name: "alice", TCPPort: 1, Status: StatusAway, ID: "deadbeef"},
			"HELLO|alice|1|away|deadbeef",
		},
		{
			"bye",
			Presence{Kind: KindBye, Name: "alice", ID: "0011AABB"},
			"BYE|alice|0011aabb",
		},
		{
			"unknown kind yields empty string",
			Presence{Kind: Kind("NOPE"), Name: "alice", ID: testID},
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Encode(tt.p); got != tt.want {
				t.Errorf("Encode(%+v) = %q, want %q", tt.p, got, tt.want)
			}
		})
	}
}

func TestEncodeHasNoTrailingSeparator(t *testing.T) {
	for _, p := range []Presence{
		{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID},
		{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusAway, ID: testID},
		{Kind: KindBye, Name: "alice", ID: testID},
	} {
		enc := Encode(p)
		if strings.HasSuffix(enc, "|") {
			t.Errorf("Encode(%+v) = %q, must not end with a separator", p, enc)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		p    Presence
	}{
		{"hello upper id", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: "0011AABB"}},
		{"hello away", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusAway, ID: testID}},
		{"hello multibyte name", Presence{Kind: KindHello, Name: "Nguyễn", TCPPort: 54321, Status: StatusOnline, ID: "deadbeef"}},
		{"bye upper id", Presence{Kind: KindBye, Name: "alice", ID: "0011AABB"}},
		{"bye", Presence{Kind: KindBye, Name: "alice", ID: testID}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			want := tt.p
			want.ID = strings.ToLower(want.ID) // Encode and Decode both normalize

			enc := Encode(tt.p)
			got, err := Decode([]byte(enc))
			if err != nil {
				t.Fatalf("Encode(%+v) = %q does not decode: %v", tt.p, enc, err)
			}
			if got != want {
				t.Errorf("round-trip %q = %+v, want %+v", enc, got, want)
			}
		})
	}
}

func TestValidate(t *testing.T) {
	bad := []struct {
		name string
		p    Presence
	}{
		{"pipe in name", Presence{Kind: KindHello, Name: "a|b", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"port zero", Presence{Kind: KindHello, Name: "alice", TCPPort: 0, Status: StatusOnline, ID: testID}},
		{"port too large", Presence{Kind: KindHello, Name: "alice", TCPPort: 65536, Status: StatusOnline, ID: testID}},
		{"bad status", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: "busy", ID: testID}},
		{"unknown kind", Presence{Kind: Kind("NOPE"), Name: "alice", ID: testID}},
		{"missing id", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline}},
		{"empty id", Presence{Kind: KindBye, Name: "alice"}},
		{"bad id", Presence{Kind: KindBye, Name: "alice", ID: "xyz"}},
	}
	for _, tt := range bad {
		t.Run("reject "+tt.name, func(t *testing.T) {
			if err := tt.p.Validate(); err == nil {
				t.Errorf("%+v passed Validate, want error", tt.p)
			}
		})
	}

	good := []struct {
		name string
		p    Presence
	}{
		{"hello minimum", Presence{Kind: KindHello, Name: "a", TCPPort: 1, Status: StatusAway, ID: testID}},
		{"hello", Presence{Kind: KindHello, Name: "alice", TCPPort: 9999, Status: StatusOnline, ID: testID}},
		{"bye", Presence{Kind: KindBye, Name: "alice", ID: testID}},
	}
	for _, tt := range good {
		t.Run("accept "+tt.name, func(t *testing.T) {
			if err := tt.p.Validate(); err != nil {
				t.Errorf("%+v rejected: %v", tt.p, err)
			}
		})
	}
}

// FuzzDecode checks that anything accepted survives a re-encode and remains
// valid; the two sides must never drift apart.
func FuzzDecode(f *testing.F) {
	f.Add([]byte("HELLO|alice|9999|online|0011aabb"))
	f.Add([]byte("HELLO|alice|9999|away|deadbeef"))
	f.Add([]byte("BYE|alice|0011aabb"))
	f.Add([]byte(""))

	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := Decode(b)
		if err != nil {
			return
		}
		if p.Kind != KindHello && p.Kind != KindBye {
			t.Fatalf("accepted unknown kind %q from %q", p.Kind, b)
		}
		if err := p.Validate(); err != nil {
			t.Fatalf("accepted %q but Validate rejects it: %v", b, err)
		}
		enc := Encode(p)
		if strings.HasSuffix(enc, "|") {
			t.Fatalf("accepted %q, but Encode ends with a separator: %q", b, enc)
		}
		if _, err := Decode([]byte(enc)); err != nil {
			t.Fatalf("accepted %q, but Encode(%+v) = %q does not decode: %v", b, p, enc, err)
		}
	})
}
