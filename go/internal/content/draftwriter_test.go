package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// Pages.DraftWriters on SQLite, whose writers are its entries' rows (the
// rest of who is told, store alike, in pages' TestDraftWriterIsToldWhoSeesThePage):
// bob's draft named to alice and to bob, a visitor's as the visitor's, a
// draft landed by no one named to no one, and where the writers can't be
// read no name, never a guess.
func TestOnSQLiteDraftWriterIsTheEntrysWriter(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	for _, rel := range []string{"a.md", "v.md", "h.md", "s.md"} {
		writersLand(t, cn, "carol", rel, "# Page\n", false)
	}
	writersLand(t, cn, "bob", "a.md", "# Page\n\nbob typed\n", true)
	writersLand(t, cn, store.Visitor, "v.md", "# Page\n\na visitor typed\n", true)
	writersLand(t, cn, "", "h.md", "# Page\n\nno one's\n", true)
	writersLand(t, cn, "alice", "s.md", "# Page\n\nalice typed\n", true)
	writersLand(t, cn, "bob", "s.md", "# Page\n\nalice typed\n\nbob typed\n", true)
	alice, bob := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("bob")}
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want string
	}{
		{"another's", alice, "a", "bob"},
		{"one's own", bob, "a", "bob"},
		{"a visitor's", alice, "v", store.Visitor},
		{"no one's", alice, "h", ""},
		{"two writers", alice, "s", "alice,bob"},
	} {
		if got := strings.Join(cn.DraftWriters(c.rq, c.slug), ","); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	*fail = true
	if got := cn.DraftWriters(alice, "s"); got != nil {
		t.Errorf("writers the store couldn't read: %q", got)
	}
}
