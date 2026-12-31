package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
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

// Reload theirs of a page git ignores, or where git can't say, is refused, as
// no version would keep the text: the page holds theirs and the draft stays.
func TestASetAsideOnAnIgnoredPageKeepsTheText(t *testing.T) {
	storeOnDiskOnly(t, "a .gitignore")
	cn := importOpContent(t)
	ph := sharedtest.HoldPages(t, cn)
	const mine = "# Notes\n\nMine.\n"
	accesstest.ByHand(t, cn.Access, "main/.gitignore", storeText("notes.md\n"))
	accesstest.ByHand(t, cn.Access, "main/notes.md", storeText(meanwhileHand))
	if err := cn.LeaveDraft(ph, "alice", "main/notes", mine, ""); err != nil {
		t.Fatal(err)
	}
	for _, untold := range []bool{false, true} {
		if untold {
			plaintest.FailingGit(t, "status")
		}
		err := cn.SetAsideOp(ph, access.AsUser("alice"), draftSaveRead(cn, "main/notes"), mine, meanwhileHand)
		if re, ok := refusal.RefusalOf(err); err == nil || !untold && (!ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "git keeps nothing of “main/notes.md”")) {
			t.Errorf("git failing %v: answers %v, want it refused", untold, err)
		}
		if got, _ := accesstest.DataFile(t, cn.Access, "main/notes.md"); got != meanwhileHand {
			t.Errorf("git failing %v: the page holds %q, want theirs", untold, got)
		}
		if d, ok := cn.DraftLeft("alice", "main/notes"); !ok || d.Content != mine {
			t.Errorf("git failing %v: the draft is %+v %v, want it kept", untold, d, ok)
		}
	}
}
