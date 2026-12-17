package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// draftWriterTold: cn's drafts, each asked of DraftWriter by who reads:
// bob's on a, a visitor's on v, Zonewiki's own (no writer) on h, and
// alice's on her private page; a told a's writer by each asker in turn.
func draftWriterTold(t *testing.T, cn *Pages) {
	t.Helper()
	for _, rel := range []string{"a.md", "v.md", "h.md", "spaces/~/alice/mine.md"} {
		versionsTestWrite(t, cn, rel, "# Page\n", "Create "+rel)
	}
	x1LandDraft(t, cn, "a.md", "bob", "# Page\n\nbob typed\n")
	x1LandDraft(t, cn, "v.md", store.Visitor, "# Page\n\na visitor typed\n")
	x1LandDraft(t, cn, "h.md", "", "# Page\n\nnamed by no one\n")
	x1LandDraft(t, cn, "spaces/~/alice/mine.md", "alice", "# Page\n\nalice typed\n")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	for _, c := range []struct {
		name string
		rq   *shared.Req
		slug string
		want string
	}{
		{"another's", &shared.Req{User: alice}, "a", "bob"},
		{"one's own", &shared.Req{User: bob}, "a", "bob"},
		{"a visitor's", &shared.Req{User: alice}, "v", store.Visitor},
		{"no writer noted", &shared.Req{User: alice}, "h", ""},
		{"a visitor reading", &shared.Req{User: access.AsUser(store.Visitor)}, "a", ""},
		{"sharing mode", &shared.Req{User: alice, Sharing: true}, "a", ""},
		{"no user", &shared.Req{}, "a", ""},
		{"no request", nil, "a", ""},
		{"a page the reader doesn't see", &shared.Req{User: bob}, "spaces/~/alice/mine", ""},
		{"one's private page", &shared.Req{User: alice}, "spaces/~/alice/mine", "alice"},
	} {
		if got := cn.DraftWriter(c.rq, c.slug); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A draft's writer is told only a signed-in reader who sees the page,
// never in sharing mode; a draft no one is noted for names no one (on
// SQLite: content's TestOnSQLiteDraftWriterIsTheEntrysWriter).
func TestDraftWriterIsToldWhoSeesThePage(t *testing.T) {
	draftWriterTold(t, importOpContent(t))
}
