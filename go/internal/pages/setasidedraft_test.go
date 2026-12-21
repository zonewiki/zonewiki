package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// setAsideDraftStores: the wikis a set aside's draft is tried on, each
// with the page notes alice may write: on git and on SQLite (skipped
// without the tag sqlitestore).
var setAsideDraftStores = map[string]func(t *testing.T) *Pages{
	"git": func(t *testing.T) *Pages {
		cn, _ := meanwhileContent(t)
		return cn
	},
	"sqlite": func(t *testing.T) *Pages {
		cn, _, _ := pageWritesWiki(t)
		return cn
	},
}

// Reload theirs of a draft left with no base (no offered hash names it)
// drops the draft whose text it just set aside, its words now in the
// page's history; a draft of other words (another tab's) stays.
func TestASetAsideDropsTheDraftOfNoBaseItSetAside(t *testing.T) {
	for name, open := range setAsideDraftStores {
		t.Run(name, func(t *testing.T) {
			for _, c := range []struct {
				draft string
				kept  bool
			}{{"# Notes\n\nMine.\n", false}, {"# Notes\n\nTab 2's.\n", true}} {
				cn := open(t)
				ph := sharedtest.HoldPages(t, cn)
				if err := cn.LeaveDraft(ph, "alice", "main/notes", c.draft, ""); err != nil {
					t.Fatal(err)
				}
				s, err := cn.EditorRead("main/notes")
				if err != nil {
					t.Fatal(err)
				}
				if err := cn.SetAsideOp(ph, access.AsUser("alice"), s, "# Notes\n\nMine.\n", *s.Current); err != nil {
					t.Fatal(err)
				}
				if d, ok := cn.DraftLeft("alice", "main/notes"); ok != c.kept || ok && d.Content != c.draft {
					t.Errorf("draft %q after setting aside Mine: %v %+v, want kept %v", c.draft, ok, d, c.kept)
				}
			}
		})
	}
}
