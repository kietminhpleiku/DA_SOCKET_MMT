package app

import (
	"errors"
	"testing"
)

func TestSendResultRecordsHistoryOnlyOnSuccess(t *testing.T) {
	a := &App{cfg: Config{Name: "me"}, state: NewState()}
	partner := Partner{PeerID: "p", Name: "Peer", Addr: "addr"}

	if a.recordSendResult(sendResult{Partner: partner, Text: "lost", Err: errors.New("write failed")}) {
		t.Fatal("failed send was recorded")
	}
	if ps := a.state.EnsurePeer("p", "", ""); len(ps.History) != 0 {
		t.Fatalf("failed send added history: %#v", ps.History)
	}

	if !a.recordSendResult(sendResult{Partner: partner, Text: "ok"}) {
		t.Fatal("successful send was not recorded")
	}
	ps := a.state.EnsurePeer("p", "", "")
	if len(ps.History) != 1 {
		t.Fatalf("history length = %d, want 1", len(ps.History))
	}
	got := ps.History[0]
	if got.Text != "ok" || !got.Self || got.Sender != "me" {
		t.Fatalf("history entry = %#v, want self message from me", got)
	}
}

func TestSendResultUsesCapturedPartner(t *testing.T) {
	a := &App{cfg: Config{Name: "me"}, state: NewState()}
	first := Partner{PeerID: "p1", Name: "First", Addr: "a1"}
	second := Partner{PeerID: "p2", Name: "Second", Addr: "a2"}

	a.state.SetPartner(&second)
	a.recordSendResult(sendResult{Partner: first, Text: "for first"})

	firstState := a.state.EnsurePeer("p1", "", "")
	secondState := a.state.EnsurePeer("p2", "", "")
	if len(firstState.History) != 1 || firstState.History[0].Text != "for first" {
		t.Fatalf("captured partner history = %#v", firstState.History)
	}
	if len(secondState.History) != 0 {
		t.Fatalf("result was recorded against the current partner instead: %#v", secondState.History)
	}
}
