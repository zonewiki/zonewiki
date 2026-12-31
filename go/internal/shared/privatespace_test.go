package shared

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
)

// A page moved between a user's personal space and a private space of
// theirs asks nothing, as a move inside one space: nobody gains or loses
// it (docs/spec/spaces.md, Move to space… between spaces). Into another user's
// folder it is refused.
func TestAMoveBetweenOnesPrivateSpacesAsksNothing(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/papers", "title = Papers\n")
	for from, to := range map[string]string{layouttest.Own("alice", "x"): layouttest.Own("alice", "journal/x"), layouttest.Own("alice", "journal/x"): layouttest.Own("alice", "papers/x")} {
		if ask := moveAskedOf(t, cn, map[string]string{from: to}, nil, nil); ask != nil {
			t.Errorf("%s → %s asks %q", from, to, ask.Said)
		}
	}
	if ask, err := cn.MoveQuestion(access.AsUser("alice"), map[string]string{layouttest.Own("alice", "journal/x"): layouttest.Own("bob", "x")}, nil, nil, nil); ask != nil || err == nil {
		t.Errorf("into bob's folder, which alice doesn't see: %v, %v, want it refused", ask, err)
	}
}
