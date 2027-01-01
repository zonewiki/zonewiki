package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// draftWriterTold: cn's drafts, each asked of DraftWriters by who reads:
// bob's on a, a visitor's on v, Zonewiki's own (no writer) on h, alice's
// and then bob's on s, a visitor's and then bob's on w, and alice's on
// her private page; their writers told by each asker in turn, joined by
// commas.
func draftWriterTold(t *testing.T, cn *Pages) {
	t.Helper()
	for _, rel := range []string{"main/a.md", "main/v.md", "main/h.md", "main/s.md", "main/w.md", "main/wiki-guide.md", layouttest.Own("alice", "mine.md")} {
		versionsTestWrite(t, cn, rel, "# Page\n", "Create "+rel)
	}
	accesstest.LandDraft(t, cn.Access, "bob", "main/a.md", "# Page\n\nbob typed\n")
	accesstest.LandDraft(t, cn.Access, store.Visitor, "main/v.md", "# Page\n\na visitor typed\n")
	accesstest.LandDraft(t, cn.Access, "", "main/h.md", "# Page\n\nnamed by no one\n")
	accesstest.LandDraft(t, cn.Access, "alice", "main/s.md", "# Page\n\nalice typed\n")
	accesstest.LandDraft(t, cn.Access, "bob", "main/s.md", "# Page\n\nalice typed\n\nbob typed\n")
	accesstest.LandDraft(t, cn.Access, store.Visitor, "main/w.md", "# Page\n\na visitor typed\n")
	accesstest.LandDraft(t, cn.Access, "bob", "main/w.md", "# Page\n\na visitor typed\n\nbob typed\n")
	accesstest.LandDraft(t, cn.Access, "alice", layouttest.Own("alice", "mine.md"), "# Page\n\nalice typed\n")
	accesstest.LandDraft(t, cn.Access, "alice", "main/wiki-guide.md", "# Page\n\nalice typed\n")
	accesstest.LandDraft(t, cn.Access, "bob", "main/wiki-guide.md", "# Page\n\nalice typed\n\nbob typed\n")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	outside := func(name string) *shared.Req { // who reads the wiki's guide, and not its past
		return &shared.Req{User: access.Asker{Name: name, OnlySpaces: true, Spaces: []string{"dev"}}}
	}
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want string
	}{
		{"another's", &shared.Req{User: alice}, "main/a", "bob"},
		{"one's own", &shared.Req{User: bob}, "main/a", "bob"},
		{"a visitor's", &shared.Req{User: alice}, "main/v", store.Visitor},
		{"no writer noted", &shared.Req{User: alice}, "h", ""},
		{"two writers, to one of them", &shared.Req{User: alice}, "main/s", "alice,bob"},
		{"two writers, to another", &shared.Req{User: access.AsUser("carol")}, "main/s", "alice,bob"},
		{"a visitor and a user", &shared.Req{User: alice}, "main/w", store.Visitor + ",bob"},
		{"a visitor reading a visitor's and a user's", &shared.Req{User: access.AsUser(store.Visitor)}, "main/w", ""},
		{"sharing mode, two writers", &shared.Req{User: alice, Sharing: true}, "main/s", "alice,bob"},
		{"a visitor reading", &shared.Req{User: access.AsUser(store.Visitor)}, "main/a", ""},
		{"no user", &shared.Req{}, "main/a", ""},
		{"no request", nil, "main/a", ""},
		{"a page the reader doesn't see", &shared.Req{User: bob}, layouttest.Own("alice", "mine"), ""},
		{"the wiki's guide, in the main space", &shared.Req{User: access.AsUser("vera")}, "main/wiki-guide", "alice,bob"},
		{"the wiki's guide, outside", outside("vera"), "main/wiki-guide", ""},
		{"the wiki's guide, outside, one's own and another's", outside("alice"), "main/wiki-guide", "alice"},
		{"one's private page", &shared.Req{User: alice}, layouttest.Own("alice", "mine"), "alice"},
	} {
		if got := strings.Join(cn.DraftWriters(c.rq, c.slug), ","); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A draft's writer is told only a signed-in reader who sees the page and
// its past, in sharing mode too; a draft no one is noted for names no one (on
// SQLite: content's TestOnSQLiteDraftWriterIsTheEntrysWriter).
func TestDraftWriterIsToldWhoSeesThePage(t *testing.T) {
	draftWriterTold(t, importOpContent(t))
}
