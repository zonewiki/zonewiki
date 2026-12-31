package pages

import (
	"path/filepath"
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
// text in no version, is refused by each of its doors, naming that page. So are
// a conflict's Reload theirs, which writes over theirs before it puts it back,
// and its Keep mine.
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
		"set aside": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return cn.SetAsideOp(ph, alice, draftSaveRead(cn, "main/d/notes"), "# Notes\n\nMine.\n", meanwhileHand)
		},
		"keep mine": func(ph shared.PagesHeld, cn *Pages, _ string) error {
			return cn.KeepMineOp(ph, alice, draftSaveRead(cn, "main/d/notes"), "# Notes\n\nMine.\n")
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

// So is a move of it to another space, and nothing is written there.
func TestAMarkedPageStaysInItsSpace(t *testing.T) {
	storeOnDiskOnly(t, "a mark in git's index")
	for name, c := range movedAcrossDoors() {
		t.Run(name, func(t *testing.T) {
			pg := movedAcrossWiki(t, map[string]string{movedAcrossOld: "# N\n", noteAcrossNote: "# Idea\n"})
			marked := c.at + ".md"
			if name == "a folder" {
				marked = movedAcrossOld + ".md"
			}
			markedFile(t, pg, "~/alice/home", marked)
			markedFileRefused(t, c.move(pg), marked)
			if there, err := filepath.Glob(filepath.Join(pg.Cfg.Data, "dev", "[^.]*")); err != nil || len(there) != 1 || accesstest.Text(pg.Access, "dev/x.md") != "# X\n" {
				t.Errorf("dev holds %q %v, want its page x alone, as it was", there, err)
			}
		})
	}
}

// So is one that would write a page of the other space git was told not to look
// at, whose links to what moves it re-points or that a note is appended to:
// what moves stays, and that page is as it was.
func TestAMarkedPageRefusesAMoveThatWritesIt(t *testing.T) {
	storeOnDiskOnly(t, "a mark in git's index")
	for name, c := range movedAcrossDoors() {
		t.Run(name, func(t *testing.T) {
			const links = "# X\n[n](/page/~/alice/home/notes/n) [idea](/page/" + noteAcrossNote + ")\n"
			pg := movedAcrossWiki(t, map[string]string{movedAcrossOld: "# N\n", noteAcrossNote: "# Idea\n", "dev/x": links})
			markedFile(t, pg, "dev", "dev/x.md")
			markedFileRefused(t, c.move(pg), "dev/x.md")
			if there, err := filepath.Glob(filepath.Join(pg.Cfg.Data, "dev", "[^.]*")); err != nil || len(there) != 1 || accesstest.Text(pg.Access, "dev/x.md") != links {
				t.Errorf("dev holds %q %v, want its page x alone, as it was", there, err)
			}
			if accesstest.Text(pg.Access, movedAcrossOld+".md") == "" || accesstest.Text(pg.Access, noteAcrossNote+".md") == "" {
				t.Error("what was to move is gone")
			}
		})
	}
}
