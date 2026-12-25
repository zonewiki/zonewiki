package pages

import (
	"os"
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

// A folder whose listing skipped an entry it couldn't read is not moved:
// the check refuses it (saying nothing of the entry, which the log names),
// and so does the move itself; its pages stay where they are.
func TestPageThereFolderMoveRefusesASkippedEntry(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	moveCommitText(t, cn, "alice", "main/f/a.md", "# A\n", "Create a")
	pageThereSocket(t, cn, "main/f/m.md")
	var err error
	said := plaintest.StderrOf(t, func() { _, err = cn.checkFolderPages(alice, "main/f", "main/g", "") })
	if _, ok := refusal.RefusalOf(err); !ok || strings.Contains(err.Error(), "m.md") || !strings.Contains(said, "m.md") {
		t.Errorf("the check of a folder that skipped one: told %v, logged %q", err, said)
	}
	if _, _, err := cn.moveFolder(ph, alice, "main/f", "main/g", "Move f", "", func() error { return nil }, nil); err == nil {
		t.Error("a folder that skipped one moved")
	}
	if _, err := os.Stat(filepath.Join(cn.Cfg.Data, "main", "f", "a.md")); err != nil {
		t.Errorf("main/f/a.md: %v", err)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "f", "m.md")); err != nil {
		t.Fatal(err)
	}
	if paths, err := cn.checkFolderPages(alice, "main/f", "main/g", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder listed whole: %v, %v", paths, err)
	}
}

// A guard that writes where no page is (an import's home, a private home,
// a quick note's free name) writes nothing over a page it couldn't look at,
// and one that takes a page for its target (a note appended to it, a
// folder's page moved onto it) doesn't take it for missing or free: each
// stops with the store's error, the obstacle left as it was (review B4.3a2
// r1 M1).
func TestPageThereGuardsTakeNoFailedLookForFree(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	alice := access.AsUser("alice")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	guards := []struct {
		name string
		slug func(cn *Pages) string
		run  func(ph shared.PagesHeld, cn *Pages) error
	}{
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
		{"append a note", func(*Pages) string { return "main/d/memo" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, _, _, err := cn.AppendQuicknote(ph, alice, pageThereNote(t, ph, cn, alice), "main/d/memo", "Idea", "", "")
			return err
		}},
		{"folder move", func(*Pages) string { return "main/d/x" }, func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.checkFolderPages(alice, "main/f", "main/d", "")
			return err
		}},
	}
	for _, how := range []string{"a folder in its place", "a socket by its name"} {
		for _, g := range guards {
			t.Run(how+"/"+g.name, func(t *testing.T) {
				cn := moveHistoryContent(t)
				ph := sharedtest.HoldPages(t, cn)
				moveCommitText(t, cn, "alice", "main/f/x.md", "# X\n", "Create x")
				cn.Clock = func() time.Time { return at }
				unchanged := pageThereBlocked(t, cn, how, g.slug(cn))
				pageThereRefused(t, g.name, g.run(ph, cn))
				unchanged()
			})
		}
	}
}

// A folder's entry that couldn't be read is said only to who may move the
// folder: to one who sees none of its pages it is no folder, nor to one
// who doesn't see its place (spaces/~ itself, no one's: the name gate,
// design 6e-probe, check F1, before it is listed); so the refusal of what
// couldn't be read tells no outsider that a folder is there (review
// B4.3a2 r1 M2).
func TestPageThereFolderMoveSaysAnUnreadEntryLast(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := moveHistoryContent(t)
	bob := access.AsUser("bob")
	moveCommitText(t, cn, "alice", layouttest.Own("alice", "f/a.md"), "# A\n", "Create a")
	moveCommitText(t, cn, "bob", layouttest.Own("bob", "b.md"), "# B\n", "Create b")
	pageThereBlocked(t, cn, "a socket by its name", layouttest.Own("alice", "f/m"))
	_, err := cn.checkFolderPages(bob, layouttest.Own("alice", "f"), "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, msgNoFolder, layouttest.Own("alice", "f"))
	_, err = cn.checkFolderPages(bob, "~", "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, msgNoFolder, "~") // no folder holds the users' spaces now
	_, err = cn.checkFolderPages(access.AsUser("alice"), layouttest.Own("alice", "f"), "main/g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, msgFolderMoveUnread, layouttest.Own("alice", "f"))
}

// A missing page's links are pointed elsewhere only where it is missing:
// one the store couldn't look at is refused as one that is there (it may
// be a page the user doesn't see), its error in the log alone, and the
// page with the links is left as it was (review B4.3a2 r1 L2).
func TestPageThereRelinkRefusesAPageItCouldntLookAt(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WritePages(t, cn.Access, layouttest.Space("dev", "plan"))
	own := moveLinkPage(t, cn, layouttest.Own("alice", "notes"), "/main/plan")
	was := plaintest.FileText(t, own)
	pageThereBlocked(t, cn, "a socket by its name", "main/plan")
	var err error
	said := plaintest.StderrOf(t, func() {
		err = cn.RelinkOp(ph, &shared.Req{User: access.AsUser("alice")}, layouttest.Own("alice", "notes"), "main/plan", layouttest.Space("dev", "plan"))
	})
	if err == nil || err.Error() != msgPageNotLookedFor.With(layouttest.Space("dev", "plan"), "main/plan").String() || strings.Contains(err.Error(), "no file") {
		t.Errorf("relink from a page that couldn't be looked at: %v", err)
	}
	if !strings.Contains(said, "relink: main/plan couldn't be looked up") {
		t.Errorf("the log: %q", said)
	}
	if plaintest.FileText(t, own) != was {
		t.Errorf("the page changed: %q", plaintest.FileText(t, own))
	}
}

// What a page holds uncommitted is kept by the page its file is, whatever
// name the caller gives it (the commit's words): a file of a page with
// text not in git is committed first, under a name no page has too
// (review B4.3a2 r1 L6).
func TestPageThereKeepPendingLooksAtTheFilesPage(t *testing.T) {
	storeOnDiskOnly(t, "a hand edit of the page's file on disk, not in git")
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	moveCommitText(t, cn, "alice", "main/a.md", "# A\n", "Create a")
	file := filepath.Join(cn.Cfg.Data, "main", "a.md")
	if err := os.WriteFile(file, []byte("# A\n\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept, err := cn.KeepPending(ph, file, "nowhere"); !kept || err != nil {
		t.Errorf("a's text not in git: kept %v, %v", kept, err)
	}
}

// A path that is no page's file under the wiki (outside it, or not to
// be told apart from one) stops the write: it is not read as "nothing
// uncommitted", which would let the write go over text never in git
// (review B4.3a2 r2 L-a).
func TestKeepPendingStopsAtAPathNoPageHas(t *testing.T) {
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	ph := sharedtest.HoldPages(t, cn)
	outside := filepath.Join(filepath.Dir(cn.Cfg.Data), "elsewhere", "a.md")
	if kept, err := cn.KeepPending(ph, outside, "main/a"); kept || err == nil {
		t.Errorf("a path outside the wiki: kept %v, %v; want an error", kept, err)
	}
}
