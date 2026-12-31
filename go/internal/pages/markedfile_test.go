package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// markedFile: the wiki's file rel, in the store key, told git not to look at.
func markedFile(t *testing.T, pg *Pages, key, rel string) {
	t.Helper()
	if r := storetest.GitIn(t, pg.Store, key, "update-index", "--assume-unchanged", strings.TrimPrefix(rel, key+"/")); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

// markedFileRefused: err is the refusal that names the marked file rel and
// says that nothing was changed.
func markedFileRefused(t *testing.T, err error, rel string) {
	t.Helper()
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "Nothing was changed: git was told not to look at “"+rel+"”") {
		t.Errorf("answers %v, want a refusal that names %s", err, rel)
	}
}

// What would take a page git was told not to look at away, or restore it over
// text in no version, is refused by each of its doors, naming that page.
func TestAMarkedPageIsRefusedByItsName(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a mark in git's index")
	alice := access.AsUser("alice")
	for name, op := range map[string]func(ph shared.PagesHeld, cn *Pages, first string) error{
		"rename": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return pageWritesErr(cn.RenamePageOp(ph, alice, "main/d/notes", "main/other", "", ""))
		},
		"folder": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return pageWritesErr(cn.MoveFolderOp(ph, alice, "main/d", "main/e", "", ""))
		},
		"delete": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return pageWritesErr(cn.DeletePageOp(ph, alice, "main/d/notes", ""))
		},
		"restore": func(ph shared.PagesHeld, cn *Pages, first string) error {
			return pageWritesErr(cn.RestorePageOp(ph, alice, "main/d/notes", first, ""))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := importOpContent(t)
			moveCommitText(t, cn, "alice", "main/d/a.md", "# A\n", "Create a")
			first := moveCommitText(t, cn, "alice", "main/d/notes.md", "# Notes\n\nOne.\n", "Create notes")
			moveCommitText(t, cn, "alice", "main/d/notes.md", "# Notes\n\nTwo.\n", "Update notes")
			markedFile(t, cn, "main", "main/d/notes.md")
			accesstest.ByHand(t, cn.Access, "main/d/notes.md", storeText(meanwhileHand))
			markedFileRefused(t, op(sharedtest.HoldPages(t, cn), cn, first), "main/d/notes.md")
			if got, _ := accesstest.DataFile(t, cn.Access, "main/d/notes.md"); got != meanwhileHand {
				t.Errorf("it holds %q, want what no version has", got)
			}
		})
	}
}
