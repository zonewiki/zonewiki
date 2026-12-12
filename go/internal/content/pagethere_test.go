package content

// "Is a page there?" asked of the store (pageThere): what couldn't be
// told is never "not there", so no write goes over a page it couldn't
// look at; and a folder's move lists its pages whole or refuses.

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
)

// pageThereUnsayable makes a look at the page d/memo fail, and not as
// "not there": no permission on its folder d (as a test run as root
// can't, skipped then), or a file d where its folder would be.
func pageThereUnsayable(t *testing.T, cn *Content, how string) {
	t.Helper()
	d := filepath.Join(cn.Cfg.Data, "d")
	switch how {
	case "no permission":
		if os.Geteuid() == 0 {
			t.Skip("root reads a folder without permission")
		}
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(d, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(d, 0o755) })
	default:
		if err := os.WriteFile(d, []byte("x"), 0o644); err != nil {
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
	for _, how := range []string{"no permission", "a file on the way"} {
		t.Run(how, func(t *testing.T) {
			cn := moveHistoryContent(t)
			alice := access.AsUser("alice")
			moveCommitText(t, cn, "alice", "d/memo.md", "# Memo\n", "Create memo")
			moveCommitText(t, cn, "alice", "draft.md", "# Draft\n", "Create draft")
			if _, err := cn.DeletePageOp(alice, "d/memo", ""); err != nil {
				t.Fatal(err)
			}
			gone := headSHA(t, cn)
			_ = os.Remove(filepath.Join(cn.Cfg.Data, "d"))
			pageThereUnsayable(t, cn, how)
			_, err := cn.RestoreDeletedOp(alice, "d/memo", gone, "")
			pageThereRefused(t, "restore", err)
			_, err = cn.WritePagesOp(alice, PagesWrite{Pages: []PageWrite{{Slug: "d/memo", Text: "# New\n", IsNew: true}}, Message: "Create memo"})
			pageThereRefused(t, "create", err)
			pageThereRefused(t, "rename onto it", cn.checkTarget(alice, "draft", "d/memo", ""))
			_, err = cn.KeepPending(filepath.Join(cn.Cfg.Data, "d", "memo.md"), "d/memo")
			pageThereRefused(t, "keep pending", err)
			if _, err := cn.WritablePage(alice, "d/memo"); err == nil {
				t.Error("a page that couldn't be looked at is writable")
			}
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
	cn := testContent(t, map[string]string{"a": "# A\n"})
	pageThereSocket(t, cn, "pagethere-once.md")
	first := stderrOf(t, func() { (&Req{}).PageFiles(cn); (&Req{}).ListedStats(cn) })
	again := stderrOf(t, func() { (&Req{}).PageFiles(cn); (&Req{}).ListedStats(cn) })
	if strings.Count(first, "pagethere-once.md") != 1 || strings.Contains(again, "pagethere-once.md") {
		t.Errorf("logged first %q, then %q", first, again)
	}
}
