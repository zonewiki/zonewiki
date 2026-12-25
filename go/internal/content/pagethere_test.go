package content

// "Is a page there?" asked of the store (PageInStore): what couldn't be
// told is never "not there", so no write goes over a page it couldn't
// look at; and a folder's move lists its pages whole or refuses.

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// pageThereUnsayable makes a look at the page d/memo fail, and not as
// "not there": no permission on its folder d (as a test run as root
// with its DAC capabilities can't, skipped then), a link d that leads to
// itself, which no look can follow, as root too, or a folder in the
// page's file's place. (A file d where its folder would be is no page:
// not there, B4.4a's throughAFile.)
func pageThereUnsayable(t *testing.T, cn *Content, how string) {
	t.Helper()
	d := filepath.Join(cn.Cfg.Data, "main", "d")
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
			moveCommitText(t, cn, "alice", "main/d/memo.md", "# Memo\n", "Create memo")
			moveCommitText(t, cn, "alice", "main/draft.md", "# Draft\n", "Create draft")
			ph := sharedtest.HoldPages(t, cn)
			if _, err := cn.DeletePageOp(ph, alice, "main/d/memo", ""); err != nil {
				t.Fatal(err)
			}
			gone := accesstest.Head(t, cn.Access)
			_ = os.Remove(filepath.Join(cn.Cfg.Data, "main", "d"))
			pageThereUnsayable(t, cn, how)
			_, err := cn.RestoreDeletedOp(ph, alice, "main/d/memo", gone, "")
			pageThereRefused(t, "restore", err)
			_, err = cn.WritePagesOp(ph, alice, pages.PagesWrite{Pages: []pages.PageWrite{{Slug: "main/d/memo", Text: "# New\n", IsNew: true}}, Message: "Create memo"})
			pageThereRefused(t, "create", err)
			pageThereRefused(t, "rename onto it", cn.CheckTarget(alice, "main/draft", "main/d/memo", ""))
			_, err = cn.KeepPending(ph, filepath.Join(cn.Cfg.Data, "main", "d", "memo.md"), "main/d/memo")
			pageThereRefused(t, "keep pending", err)
			_, err = cn.WritablePage(alice, "main/d/memo") // the store's error: a 500, no "no page" (r1 L3)
			pageThereRefused(t, "writable", err)
		})
	}
}
