//go:build unix

package pages

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// leftOutShut: the folder rel of cn's wiki with the mode, until the test
// ends; the test skipped where a mode keeps nobody out.
func leftOutShut(t *testing.T, cn *Pages, rel string, mode os.FileMode) {
	t.Helper()
	at := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Chmod(at, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(at, 0o755) })
	if _, err := os.Stat(filepath.Join(at, "x")); !os.IsPermission(err) {
		t.Skip("a folder's mode keeps nobody out here")
	}
}

// leftOutTold: who's Backlinks of slug say that some may be missing: told.
func leftOutTold(t *testing.T, cn *Pages, who, slug string, told bool) {
	t.Helper()
	_, unread, err := cn.Backlinks(&shared.Req{User: access.AsUser(who)}, slug)
	if err != nil || (unread != nil) != told {
		t.Errorf("%s's backlinks of %s: unread %v, %v; want said %v", who, slug, unread, err, told)
	}
}

// Pages that are listed but can't be looked at (their folder may be read, not
// gone into) are said to who finds them alone, and the page asked about is
// none that may link to itself.
func TestBacklinksSayAPageThatCantBeLookedAt(t *testing.T) {
	storetest.OnDiskOnly(t, "a folder with a mode")
	cn := testPages(t, map[string]string{"main/a": "# A\n", "dev/sub/q": "# Q\n\n[[/main/a]]\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	leftOutShut(t, cn, "dev/sub", 0o444)
	leftOutTold(t, cn, "bob", "main/a", true)
	leftOutTold(t, cn, "alice", "main/a", false)
	leftOutTold(t, cn, "bob", "dev/sub/q", false)
	sharing := &shared.Req{User: access.AsUser("bob"), Sharing: true} // the page's tags can't be read
	if _, unread, err := cn.Backlinks(sharing, "main/a"); unread != nil || err != nil {
		t.Errorf("bob, sharing: unread %v, %v; want nothing said", unread, err)
	}
}

// A page's name on a pipe is no page left out: the line would never go.
func TestBacklinksDontSayAPipeByAPagesName(t *testing.T) {
	storetest.OnDiskOnly(t, "a pipe")
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	accesstest.Groups(t, cn.Access, nil, "alice")
	if err := syscall.Mkfifo(filepath.Join(cn.Cfg.Data, "main", "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	leftOutTold(t, cn, "alice", "main/a", false)
}

// Where a space bob isn't in can't be listed, so that his places are listed
// by themselves, a page of his that can't be looked at is said as ever.
func TestBacklinksSayAPagePastAPlaceNotSeen(t *testing.T) {
	storetest.OnDiskOnly(t, "a folder with a mode")
	cn := testPages(t, map[string]string{"main/a": "# A\n", "dev/sub/q": "# Q\n\n[[/main/a]]\n", "~/alice/home/c": "# C\n"})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev")
	leftOutShut(t, cn, "~/alice/home", 0)
	leftOutTold(t, cn, "bob", "main/a", false)
	leftOutShut(t, cn, "dev/sub", 0o444)
	leftOutTold(t, cn, "bob", "main/a", true)
}
