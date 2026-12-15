package content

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
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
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
		slug func(cn *Content) string
		run  func(cn *Content) error
	}{
		{"rename onto it", func(*Content) string { return "d/memo" }, func(cn *Content) error {
			return cn.CheckTarget(alice, "draft", "d/memo", "")
		}},
		{"keep pending", func(*Content) string { return "d/memo" }, func(cn *Content) error {
			_, err := cn.KeepPending(filepath.Join(cn.Cfg.Data, "d", "memo.md"), "d/memo")
			return err
		}},
		{"import home", func(*Content) string { return "d/memo" }, func(cn *Content) error {
			_, _, err := cn.ImportHome(alice, pages.ImportInto{Folder: "d/vault", Home: "d/memo"})
			return err
		}},
		{"private home", func(cn *Content) string { return cn.PrivateHomeSlug(alice) }, func(cn *Content) error {
			_, err := cn.EnsurePrivateHome(alice, "")
			return err
		}},
		{"quick note", func(cn *Content) string {
			return cn.PrivateFolder(alice) + "/" + at.Format("2006-01-02_15-04-05") + "_idea"
		}, func(cn *Content) error {
			_, err := cn.CreateQuicknote(alice, "Idea", nil, "")
			return err
		}},
		{"append a note", func(*Content) string { return x5LookOnly + "d/memo" }, func(cn *Content) error {
			_, _, _, err := cn.AppendQuicknote(alice, note, "d/memo", "Idea", "")
			return err
		}},
		{"folder move", func(*Content) string { return "d/x" }, func(cn *Content) error {
			_, err := cn.CheckFolderPages(alice, "f", "d", "")
			return err
		}},
		{"upload plan", func(*Content) string { return "draft" }, func(cn *Content) error {
			_, err := cn.PlanUploads(map[string]string{"draft": "spaces/garden/draft"})
			return err
		}},
	}
	for _, g := range guards {
		t.Run(g.name, func(t *testing.T) {
			cn, slug, _ := x5FailingWiki(t)
			cn.Clock = func() time.Time { return at }
			writersLand(t, cn, "alice", "f/x.md", "# X\n", false)
			writersLand(t, cn, "alice", "draft.md", "# Draft\n\n![p](_assets/p.png)\n", false)
			note = pageThereNote(t, cn, alice)
			noteText := pageWritesText(t, cn, note)
			head := storeHead(t, cn)
			*slug = g.slug(cn)
			err := g.run(cn)
			*slug = ""
			if !errors.Is(err, errX5Failing) {
				t.Errorf("%s at a page the store couldn't look at: %v; want the store's error", g.name, err)
			}
			if now := storeHead(t, cn); now != head {
				t.Errorf("%s landed version %s", g.name, now)
			}
			if got := pageWritesText(t, cn, note); got != noteText || pageWritesText(t, cn, "d/memo") != "" {
				t.Errorf("%s: the note %q (was %q), d/memo %q", g.name, got, noteText, pageWritesText(t, cn, "d/memo"))
			}
		})
	}
	cn, _, _ := x5FailingWiki(t)
	if _, err := cn.PlanUploads(map[string]string{"gone": "spaces/garden/gone"}); err != nil {
		t.Errorf("a page that isn't there refused the plan: %v", err)
	}
}

// A folder whose listing skipped a page is not moved: the check refuses
// it, saying nothing of the page, and so does the move; its pages stay.
// The refusal of what couldn't be read is said last, to who may move the
// folder: to bob, who sees none of alice's pages, it is no folder, and of
// spaces/~ he sees not all; listed whole, the folder moves.
func TestOnSQLiteAFolderMoveRefusesASkippedPage(t *testing.T) {
	cn, _, skip := x5FailingWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	writersLand(t, cn, "alice", "f/a.md", "# A\n", false)
	writersLand(t, cn, "alice", "spaces/~/alice/f/a.md", "# A\n", false)
	writersLand(t, cn, "bob", "spaces/~/bob/b.md", "# B\n", false)
	*skip = "f/m"
	_, err := cn.CheckFolderPages(alice, "f", "g", "")
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != pages.MsgFolderMoveUnread.With("f").String() {
		t.Errorf("the check of a folder that skipped one: %v", err)
	}
	if _, _, err := cn.MoveFolder(alice, "f", "g", "Move f", func() error { return nil }); err == nil {
		t.Error("a folder that skipped one moved")
	}
	if pageWritesText(t, cn, "f/a") != "# A\n" || pageWritesText(t, cn, "g/a") != "" {
		t.Error("f/a moved")
	}
	*skip = "spaces/~/alice/f/m"
	_, err = cn.CheckFolderPages(bob, "spaces/~/alice/f", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, pages.MsgNoFolder, "spaces/~/alice/f")
	_, err = cn.CheckFolderPages(bob, "spaces/~", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, pages.MsgFolderMoveNotYours, "spaces/~")
	_, err = cn.CheckFolderPages(alice, "spaces/~/alice/f", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, pages.MsgFolderMoveUnread, "spaces/~/alice/f")
	*skip = ""
	if paths, err := cn.CheckFolderPages(alice, "f", "g", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder listed whole: %v, %v", paths, err)
	}
}

// A missing page's links are pointed elsewhere only where it is missing:
// one the store couldn't look at is refused as one that is there, its
// error in the log alone, and the page with the links is left as it was.
func TestOnSQLiteRelinkRefusesAPageItCouldntLookAt(t *testing.T) {
	cn, slug, _ := x5FailingWiki(t)
	writersLand(t, cn, "alice", "spaces/garden/plan.md", "# Plan\n", false)
	writersLand(t, cn, "alice", "spaces/~/alice/notes.md", "# Notes\n\nSee [[plan]].\n", false)
	*slug = "plan"
	var err error
	said := stderrOf(t, func() {
		err = cn.RelinkOp(&shared.Req{User: access.AsUser("alice")}, "spaces/~/alice/notes", "plan", "spaces/garden/plan")
	})
	*slug = ""
	if err == nil || err.Error() != pages.MsgPageNotLookedFor.With("spaces/garden/plan", "plan").String() || errors.Is(err, errX5Failing) {
		t.Errorf("relink from a page that couldn't be looked at: %v", err)
	}
	if !strings.Contains(said, "relink: plan couldn't be looked up") || !strings.Contains(said, errX5Failing.Error()) {
		t.Errorf("the log: %q", said)
	}
	if got := pageWritesText(t, cn, "spaces/~/alice/notes"); got != "# Notes\n\nSee [[plan]].\n" {
		t.Errorf("the page changed: %q", got)
	}
}
