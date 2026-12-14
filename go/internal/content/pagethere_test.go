package content

// "Is a page there?" asked of the store (PageInStore): what couldn't be
// told is never "not there", so no write goes over a page it couldn't
// look at; and a folder's move lists its pages whole or refuses.

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/refusal"
)

// pageThereUnsayable makes a look at the page d/memo fail, and not as
// "not there": no permission on its folder d (as a test run as root
// with its DAC capabilities can't, skipped then), a link d that leads to
// itself, which no look can follow, as root too, or a folder in the
// page's file's place. (A file d where its folder would be is no page:
// not there, B4.4a's throughAFile.)
func pageThereUnsayable(t *testing.T, cn *Content, how string) {
	t.Helper()
	d := filepath.Join(cn.Cfg.Data, "d")
	switch how {
	case "no permission":
		if !modetest.FolderModeHolds(t) {
			t.Skip("root reads a folder without permission")
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	case "a link loop on the way":
		if err := os.Symlink("d", d); err != nil {
			t.Fatal(err)
		}
	default:
		if err := os.MkdirAll(filepath.Join(d, "memo.md"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// pageThereRefused fails the test where err is nil or a refusal (one that
// says the page is or isn't there): the store couldn't say, and its error
// is the answer.
func pageThereRefused(t *testing.T, what string, err error) {
	t.Helper()
	if _, ok := refusal.RefusalOf(err); err == nil || ok {
		t.Errorf("%s at a page the store couldn't look at: %v", what, err)
	}
}

// A page that can't be looked at (a stat refused for want of permission,
// a file where its folder would be) isn't free: a restore, a create and a
// rename onto it stop with the store's error, before anything is written;
// what it holds uncommitted is never taken for nothing; and it is no page
// to change.
func TestPageThereTakesWhatItCantSayForNoFreeName(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	for _, how := range []string{"no permission", "a link loop on the way", "a folder in its place"} {
		t.Run(how, func(t *testing.T) {
			cn := moveHistoryContent(t)
			alice := access.AsUser("alice")
			moveCommitText(t, cn, "alice", "d/memo.md", "# Memo\n", "Create memo")
			moveCommitText(t, cn, "alice", "draft.md", "# Draft\n", "Create draft")
			if _, err := cn.DeletePageOp(alice, "d/memo", ""); err != nil {
				t.Fatal(err)
			}
			gone := storeHead(t, cn)
			_ = os.Remove(filepath.Join(cn.Cfg.Data, "d"))
			pageThereUnsayable(t, cn, how)
			_, err := cn.RestoreDeletedOp(alice, "d/memo", gone, "")
			pageThereRefused(t, "restore", err)
			_, err = cn.WritePagesOp(alice, PagesWrite{Pages: []PageWrite{{Slug: "d/memo", Text: "# New\n", IsNew: true}}, Message: "Create memo"})
			pageThereRefused(t, "create", err)
			pageThereRefused(t, "rename onto it", cn.checkTarget(alice, "draft", "d/memo", ""))
			_, err = cn.KeepPending(filepath.Join(cn.Cfg.Data, "d", "memo.md"), "d/memo")
			pageThereRefused(t, "keep pending", err)
			_, err = cn.WritablePage(alice, "d/memo") // the store's error: a 500, no "no page" (r1 L3)
			pageThereRefused(t, "writable", err)
		})
	}
}

// pageThereSocket puts a socket at rel, a page's name on something that is
// no file: a listing of the pages skips it (storage.Skipped).
func pageThereSocket(t *testing.T, cn *Content, rel string) {
	t.Helper()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
}

// A folder whose listing skipped an entry it couldn't read is not moved:
// the check refuses it (saying nothing of the entry, which the log names),
// and so does the move itself; its pages stay where they are.
func TestPageThereFolderMoveRefusesASkippedEntry(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := moveHistoryContent(t)
	alice := access.AsUser("alice")
	moveCommitText(t, cn, "alice", "f/a.md", "# A\n", "Create a")
	pageThereSocket(t, cn, "f/m.md")
	var err error
	said := stderrOf(t, func() { _, err = cn.CheckFolderPages(alice, "f", "g", "") })
	if _, ok := refusal.RefusalOf(err); !ok || strings.Contains(err.Error(), "m.md") || !strings.Contains(said, "m.md") {
		t.Errorf("the check of a folder that skipped one: told %v, logged %q", err, said)
	}
	if _, _, err := cn.MoveFolder(alice, "f", "g", "Move f", func() error { return nil }); err == nil {
		t.Error("a folder that skipped one moved")
	}
	if _, err := os.Stat(filepath.Join(cn.Cfg.Data, "f", "a.md")); err != nil {
		t.Errorf("f/a.md: %v", err)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "f", "m.md")); err != nil {
		t.Fatal(err)
	}
	if paths, err := cn.CheckFolderPages(alice, "f", "g", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder listed whole: %v, %v", paths, err)
	}
}

// An entry a listing of the pages skips is named in the log once, not on
// every request that lists the pages (review B4.3a1 r2 L4).
func TestPageThereSkipIsLoggedOnce(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := testContent(t, map[string]string{"a": "# A\n"})
	pageThereSocket(t, cn, "pagethere-once.md")
	first := stderrOf(t, func() { (&Req{}).PageFiles(cn.Shared); (&Req{}).ListedStats(cn.Shared) })
	again := stderrOf(t, func() { (&Req{}).PageFiles(cn.Shared); (&Req{}).ListedStats(cn.Shared) })
	if strings.Count(first, "pagethere-once.md") != 1 || strings.Contains(again, "pagethere-once.md") {
		t.Errorf("logged first %q, then %q", first, again)
	}
}

// pageThereBlocked makes a look at the page slug fail, as root too: a
// folder in its file's place ("a folder in its place"; a file where its
// folder would be is no page: not there, B4.4a's throughAFile), or a
// socket by its file's name, which a write's rename would replace. The check it returns
// fails the test where the obstacle was changed.
func pageThereBlocked(t *testing.T, cn *Content, how, slug string) func() {
	t.Helper()
	file := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")
	at, mode := file, fs.ModeDir
	if how == "a folder in its place" {
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
	} else {
		at, mode = file, fs.ModeSocket
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(filepath.Dir(at)) // a socket's path is short: the temp folder's may not be
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Base(at), Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		l.SetUnlinkOnClose(false)
		l.Close()
	}
	return func() {
		t.Helper()
		if st, err := os.Lstat(at); err != nil || st.Mode().Type() != mode {
			t.Errorf("%s was changed: %v", at, err)
		}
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
		slug func(cn *Content) string
		run  func(cn *Content) error
	}{
		{"import home", func(*Content) string { return "d/memo" }, func(cn *Content) error {
			_, _, err := cn.importHome(alice, ImportInto{folder: "d/vault", home: "d/memo"})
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
		{"append a note", func(*Content) string { return "d/memo" }, func(cn *Content) error {
			_, _, _, err := cn.AppendQuicknote(alice, pageThereNote(t, cn, alice), "d/memo", "Idea", "")
			return err
		}},
		{"folder move", func(*Content) string { return "d/x" }, func(cn *Content) error {
			_, err := cn.CheckFolderPages(alice, "f", "d", "")
			return err
		}},
	}
	for _, how := range []string{"a folder in its place", "a socket by its name"} {
		for _, g := range guards {
			t.Run(how+"/"+g.name, func(t *testing.T) {
				cn := moveHistoryContent(t)
				moveCommitText(t, cn, "alice", "f/x.md", "# X\n", "Create x")
				cn.Clock = func() time.Time { return at }
				unchanged := pageThereBlocked(t, cn, how, g.slug(cn))
				pageThereRefused(t, g.name, g.run(cn))
				unchanged()
			})
		}
	}
}

// pageThereNote: the slug of a quick note user made an hour before the clock.
func pageThereNote(t *testing.T, cn *Content, user access.Asker) string {
	t.Helper()
	clock := cn.Clock
	cn.Clock = func() time.Time { return clock().Add(-time.Hour) }
	defer func() { cn.Clock = clock }()
	note, err := cn.CreateQuicknote(user, "Idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	return note
}

// pageThereRefusedAs fails the test where err isn't the refusal of kind k
// saying msg of folder.
func pageThereRefusedAs(t *testing.T, err error, k refusal.Refusal, msg message, folder string) {
	t.Helper()
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != k || err.Error() != msg.With(folder).String() {
		t.Errorf("the move of %s/: told %v, not %q", folder, err, msg.With(folder))
	}
}

// A folder's entry that couldn't be read is said only to who may move the
// folder: to one who sees none of its pages it is no folder, and to one
// who doesn't see them all it holds pages not theirs; so the refusal of
// what couldn't be read tells no outsider that a folder is there (review
// B4.3a2 r1 M2).
func TestPageThereFolderMoveSaysAnUnreadEntryLast(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := moveHistoryContent(t)
	bob := access.AsUser("bob")
	moveCommitText(t, cn, "alice", "spaces/~/alice/f/a.md", "# A\n", "Create a")
	moveCommitText(t, cn, "bob", "spaces/~/bob/b.md", "# B\n", "Create b")
	pageThereBlocked(t, cn, "a socket by its name", "spaces/~/alice/f/m")
	_, err := cn.CheckFolderPages(bob, "spaces/~/alice/f", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedNotFound, msgNoFolder, "spaces/~/alice/f")
	_, err = cn.CheckFolderPages(bob, "spaces/~", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, MsgFolderMoveNotYours, "spaces/~")
	_, err = cn.CheckFolderPages(access.AsUser("alice"), "spaces/~/alice/f", "g", "")
	pageThereRefusedAs(t, err, refusal.RefusedInvalid, MsgFolderMoveUnread, "spaces/~/alice/f")
}

// A missing page's links are pointed elsewhere only where it is missing:
// one the store couldn't look at is refused as one that is there (it may
// be a page the user doesn't see), its error in the log alone, and the
// page with the links is left as it was (review B4.3a2 r1 L2).
func TestPageThereRelinkRefusesAPageItCouldntLookAt(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	cn := movesWiki(t)
	writePages(t, cn, "spaces/dev/plan")
	own := moveLinkPage(t, cn, "spaces/~/alice/notes", "plan")
	was := fileText(t, own)
	pageThereBlocked(t, cn, "a socket by its name", "plan")
	var err error
	said := stderrOf(t, func() {
		err = cn.RelinkOp(&Req{User: access.AsUser("alice")}, "spaces/~/alice/notes", "plan", "spaces/dev/plan")
	})
	if err == nil || err.Error() != msgPageNotLookedFor.With("spaces/dev/plan", "plan").String() || strings.Contains(err.Error(), "no file") {
		t.Errorf("relink from a page that couldn't be looked at: %v", err)
	}
	if !strings.Contains(said, "relink: plan couldn't be looked up") {
		t.Errorf("the log: %q", said)
	}
	if fileText(t, own) != was {
		t.Errorf("the page changed: %q", fileText(t, own))
	}
}

// The log names the first maxSkipsLogged skipped entries of a run and no
// more: a wiki full of sockets doesn't grow what is remembered without end
// (review B4.3a2 r1 L4).
func TestPageThereSkipsLoggedAreCapped(t *testing.T) {
	cn := testContent(t, nil)
	var first []string
	for i := range maxSkipsLogged {
		first = append(first, fmt.Sprintf("s%d.md", i))
	}
	said := stderrOf(t, func() { cn.logSkipped(first...) })
	over := stderrOf(t, func() { cn.logSkipped("over.md") })
	if !strings.Contains(said, "s999.md") || over != "" || len(cn.skipsLogged.seen) != maxSkipsLogged {
		t.Errorf("logged %d bytes, then %q; %d remembered", len(said), over, len(cn.skipsLogged.seen))
	}
}

// PageInStore asks for the page a slug names once cleaned, as readPage
// does: "x/../a" is the page a (review B4.3a2 r1 L5).
func TestPageThereCleansTheSlug(t *testing.T) {
	cn := testContent(t, map[string]string{"a": "# A\n"})
	for _, slug := range []string{"x/../a", "./a", "a/"} {
		if there, err := cn.PageInStore(context.Background(), slug); !there || err != nil {
			t.Errorf("%q: there %v, %v", slug, there, err)
		}
	}
}

// What a page holds uncommitted is kept by the page its file is, whatever
// name the caller gives it (the commit's words): a file of a page with
// text not in git is committed first, under a name no page has too
// (review B4.3a2 r1 L6).
func TestPageThereKeepPendingLooksAtTheFilesPage(t *testing.T) {
	storeOnDiskOnly(t, "a hand edit of the page's file on disk, not in git")
	cn := moveHistoryContent(t)
	moveCommitText(t, cn, "alice", "a.md", "# A\n", "Create a")
	file := filepath.Join(cn.Cfg.Data, "a.md")
	if err := os.WriteFile(file, []byte("# A\n\nmore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if kept, err := cn.KeepPending(file, "nowhere"); !kept || err != nil {
		t.Errorf("a's text not in git: kept %v, %v", kept, err)
	}
}

// A path that is no page's file under the wiki (outside it, or not to
// be told apart from one) stops the write: it is not read as "nothing
// uncommitted", which would let the write go over text never in git
// (review B4.3a2 r2 L-a).
func TestKeepPendingStopsAtAPathNoPageHas(t *testing.T) {
	cn := testContent(t, map[string]string{"a": "# A\n"})
	outside := filepath.Join(filepath.Dir(cn.Cfg.Data), "elsewhere", "a.md")
	if kept, err := cn.KeepPending(outside, "a"); kept || err == nil {
		t.Errorf("a path outside the wiki: kept %v, %v; want an error", kept, err)
	}
}
