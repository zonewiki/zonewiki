package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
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
	for _, rel := range []string{"main/a.md", "main/v.md", "main/h.md", "main/s.md"} {
		accesstest.LandEdit(t, cn.Access, "carol", rel, "# Page\n", false)
	}
	accesstest.LandEdit(t, cn.Access, "bob", "main/a.md", "# Page\n\nbob typed\n", true)
	accesstest.LandEdit(t, cn.Access, store.Visitor, "main/v.md", "# Page\n\na visitor typed\n", true)
	accesstest.LandEdit(t, cn.Access, "", "main/h.md", "# Page\n\nno one's\n", true)
	accesstest.LandEdit(t, cn.Access, "alice", "main/s.md", "# Page\n\nalice typed\n", true)
	accesstest.LandEdit(t, cn.Access, "bob", "main/s.md", "# Page\n\nalice typed\n\nbob typed\n", true)
	alice, bob := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("bob")}
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want string
	}{
		{"another's", alice, "main/a", "bob"},
		{"one's own", bob, "main/a", "bob"},
		{"a visitor's", alice, "main/v", store.Visitor},
		{"no one's", alice, "main/h", ""},
		{"two writers", alice, "main/s", "alice,bob"},
	} {
		if got := strings.Join(cn.DraftWriters(c.rq, c.slug), ","); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	*fail = true
	if got := cn.DraftWriters(alice, "main/s"); got != nil {
		t.Errorf("writers the store couldn't read: %q", got)
	}
}
