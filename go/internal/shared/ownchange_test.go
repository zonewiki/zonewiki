package shared

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
)

// A version is alice's own doing, no news to her, only where Zonewiki
// wrote it for her, no assistant did and no one but her co-wrote it;
// Newer tells her of the rest on a page she watches.
func TestOwnChangeCountsTheCoWriters(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	email := history.AuthorEmail("alice")
	w := Watched{Watch: map[string]int64{"p": 1}}
	for _, c := range []struct {
		name string
		m    history.CommitMark
		own  bool
	}{
		{"no mark", history.CommitMark{}, true},
		{"her assistant's", history.CommitMark{Assistant: "Claude"}, false},
		{"bob co-wrote it", history.CommitMark{With: []string{"bob"}}, false},
		{"she is her own co-writer", history.CommitMark{With: []string{"alice"}}, true},
	} {
		if got := OwnChange(alice, "alice", email, c.m); got != c.own {
			t.Errorf("%s: OwnChange %v, want %v", c.name, got, c.own)
		}
		if got := w.Newer(alice, "p", 2, "abc", "alice", email, c.m); got == c.own {
			t.Errorf("%s: Newer %v, want %v", c.name, got, !c.own)
		}
		if got := (Watched{}).Unseen(alice, "p", 2, "abc", "alice", email, c.m); got == c.own {
			t.Errorf("%s, not watched: Unseen %v, want %v", c.name, got, !c.own)
		}
	}
}
