package pages

// "Is a page there?" on the SQLite store, which keeps no file a disk
// can't show: a look the store couldn't answer (x5Failing) is never "not
// there" to a guard, and a listing that skipped a page refuses a folder's
// move, said last to who may not move it (pagethere_test.go's on disk).

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// Each guard that takes a page's name for free, missing or its target
// stops with the store's error where the store couldn't look at the page,
// and nothing lands: a rename onto it, keeping its pending text, an
// import's home, a private home, a quick note's name, a note appended to
// it, a folder's page moved onto it, and the upload plan of a page moving
// to another space (its links unknown). A page that isn't there is
// planned (no error for "not there").
func TestOnSQLiteAFailedLookIsNeverFree(t *testing.T) {
	alice := access.AsUser("alice")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	var note string // the quick note appended, made before the head is read
	guards := []struct {
		name string
		slug func(cn *Pages) string
		run  func(ph shared.PagesHeld, cn *Pages) error
	}{
		{"rename onto it", func(*Pages) string { return "main/d/memo" }, func(ph shared.PagesHeld, cn *Pages) error {
			return cn.CheckTarget(alice, "main/draft", "main/d/memo", "")
		}},
		{"keep pending", func(*Pages) string { return "main/d/memo" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.KeepPending(ph, filepath.Join(cn.Cfg.Data, "main", "d", "memo.md"), "main/d/memo")
			return err
		}},
		{"import home", func(*Pages) string { return "main/d/memo" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, _, _, err := cn.importHome(ph, alice, ImportInto{folder: "main/d/vault", home: "main/d/memo"})
			return err
		}},
		{"private home", func(cn *Pages) string { return cn.PrivateHomeSlug(alice) }, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.EnsurePrivateHome(ph, alice, "")
			return err
		}},
		{"quick note", func(cn *Pages) string {
			return cn.PrivateFolder(alice) + "/" + at.Format("2006-01-02_15-04-05") + "_idea"
		}, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.CreateQuicknote(ph, alice, "Idea", nil, "")
			return err
		}},
		{"append a note", func(*Pages) string { return x5LookOnly + "main/d/memo" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/d/memo", "Idea", "", "")
			return err
		}},
		{"folder move", func(*Pages) string { return "main/d/x" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.checkFolderPages(alice, "main/f", "main/d", "")
			return err
		}},
		{"upload plan", func(*Pages) string { return "main/draft" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.PlanUploads(map[string]string{"main/draft": layouttest.Space("garden", "draft")})
			return err
		}},
	}
	for _, g := range guards {
		t.Run(g.name, func(t *testing.T) {
			cn, slug, _ := x5FailingWiki(t)
			ph := sharedtest.HoldPages(t, cn)
			cn.Clock = func() time.Time { return at }
			accesstest.LandEdit(t, cn.Access, "alice", "main/f/x.md", "# X\n", false)
			accesstest.LandEdit(t, cn.Access, "alice", "main/draft.md", "# Draft\n\n![p](_assets/p.png)\n", false)
			note = pageThereNote(t, ph, cn, alice)
			noteText := accesstest.PageIfThere(t, cn.Access, note)
			head := accesstest.Head(t, cn.Access)
			*slug = g.slug(cn)
			err := g.run(ph, cn)
			*slug = ""
			if !errors.Is(err, errX5Failing) {
				t.Errorf("%s at a page the store couldn't look at: %v; want the store's error", g.name, err)
			}
			if now := accesstest.Head(t, cn.Access); now != head {
				t.Errorf("%s landed version %s", g.name, now)
			}
			if got := accesstest.PageIfThere(t, cn.Access, note); got != noteText || accesstest.PageIfThere(t, cn.Access, "main/d/memo") != "" {
				t.Errorf("%s: the note %q (was %q), main/d/memo %q", g.name, got, noteText, accesstest.PageIfThere(t, cn.Access, "main/d/memo"))
			}
		})
	}
	cn, _, _ := x5FailingWiki(t)
	if _, err := cn.PlanUploads(map[string]string{"main/gone": layouttest.Space("garden", "gone")}); err != nil {
		t.Errorf("a page that isn't there refused the plan: %v", err)
	}
}

// A folder whose listing skipped a page is not moved: the check refuses
// it, saying nothing of the page, and so does the move; its pages stay.
// The refusal of what couldn't be read is said last, to who may move the
// folder: to bob, who sees none of alice's pages, it is no folder, nor is
// ~, no one's (the name gate, design 6e-probe, check F1); listed
// whole, the folder moves.
func TestOnSQLiteAFolderMoveRefusesASkippedPage(t *testing.T) {
	cn, _, skip := x5FailingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	accesstest.LandEdit(t, cn.Access, "alice", "main/f/a.md", "# A\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Own("alice", "f/a.md"), "# A\n", false)
	accesstest.LandEdit(t, cn.Access, "bob", layouttest.Own("bob", "b.md"), "# B\n", false)
	*skip = "main/f/m"
	_, err := cn.checkFolderPages(alice, "main/f", "main/g", "")
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != msgFolderMoveUnread.With("main/f").String() {
		t.Errorf("the check of a folder that skipped one: %v", err)
	}
	if _, _, err := cn.moveFolder(ph, alice, "main/f", "main/g", "Move f", "", func() error { return nil }, nil); err == nil {
		t.Error("a folder that skipped one moved")
	}
	if accesstest.PageIfThere(t, cn.Access, "main/f/a") != "# A\n" || accesstest.PageIfThere(t, cn.Access, "main/g/a") != "" {
		t.Error("f/a moved")
	}
	*skip = layouttest.Own("alice", "f/m")
	_, err = cn.checkFolderPages(bob, layouttest.Own("alice", "f"), "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, msgNoFolder, layouttest.Own("alice", "f"))
	_, err = cn.checkFolderPages(bob, "~", "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, msgNoFolder, "~") // no folder holds the users' spaces now
	_, err = cn.checkFolderPages(alice, layouttest.Own("alice", "f"), "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, msgFolderMoveUnread, layouttest.Own("alice", "f"))
	*skip = ""
	if paths, err := cn.checkFolderPages(alice, "main/f", "main/g", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder listed whole: %v, %v", paths, err)
	}
}

// A missing page's links are pointed elsewhere only where it is missing:
// one the store couldn't look at is refused as one that is there, its
// error in the log alone, and the page with the links is left as it was.
func TestOnSQLiteRelinkRefusesAPageItCouldntLookAt(t *testing.T) {
	cn, slug, _ := x5FailingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Space("garden", "plan.md"), "# Plan\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Own("alice", "notes.md"), "# Notes\n\nSee [[/main/plan]].\n", false)
	*slug = "main/plan"
	var err error
	said := plaintest.StderrOf(t, func() {
		err = cn.RelinkOp(ph, &shared.Req{User: access.AsUser("alice")}, layouttest.Own("alice", "notes"), "main/plan", layouttest.Space("garden", "plan"))
	})
	*slug = ""
	if err == nil || err.Error() != msgPageNotLookedFor.With(layouttest.Space("garden", "plan"), "main/plan").String() || errors.Is(err, errX5Failing) {
		t.Errorf("relink from a page that couldn't be looked at: %v", err)
	}
	if !strings.Contains(said, "relink: main/plan couldn't be looked up") || !strings.Contains(said, errX5Failing.Error()) {
		t.Errorf("the log: %q", said)
	}
	if got := accesstest.PageIfThere(t, cn.Access, layouttest.Own("alice", "notes")); got != "# Notes\n\nSee [[/main/plan]].\n" {
		t.Errorf("the page changed: %q", got)
	}
}
