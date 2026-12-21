package shared

import (
	"testing"
	"zonewiki/internal/layouttest"
)

// A page moved between a user's personal space and a private space of
// theirs asks nothing, as a move inside one space: nobody gains or loses
// it (docs/spec/spaces.md, Move to space… between spaces). Into another user's
// folder it still asks.
func TestAMoveBetweenOnesPrivateSpacesAsksNothing(t *testing.T) {
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	writeSpace(t, cn, "~alice/papers", "title = Papers\n")
	for from, to := range map[string]string{layouttest.Own("alice", "x"): layouttest.Own("alice", "journal/x"), layouttest.Own("alice", "journal/x"): layouttest.Own("alice", "papers/x")} {
		if ask := cn.MoveQuestion(map[string]string{from: to}, nil, nil); ask != nil {
			t.Errorf("%s → %s asks %q", from, to, ask.Said)
		}
	}
	if cn.MoveQuestion(map[string]string{layouttest.Own("alice", "journal/x"): layouttest.Own("bob", "x")}, nil, nil) == nil {
		t.Error("into bob's folder asks nothing")
	}
}
