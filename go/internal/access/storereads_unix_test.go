//go:build unix

package access

import (
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/place"
)

// The pages at the top a user doesn't see aren't listed past one the
// store skips (a pipe in a page's place): its error, not a shorter list.
func TestUnseenAtTopRefusesPastASkippedPage(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"index": "# Home\n"})
	if _, err := ac.UnseenAtTop(AsUser("alice")); err != nil {
		t.Fatalf("listed whole: %v", err)
	}
	if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ac.UnseenAtTop(AsUser("alice")); err == nil {
		t.Errorf("a top listed in part: %q", got)
	}
}

// A page of a space that can't be read (a pipe in its file's place) is no
// guide anyone is given: the guides' reading goes on, and the space's
// members still write its pages.
func TestAPageThatCantBeReadIsNoGuideUnread(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("carol", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "garden", "members = alice:owns, carol:writes\n")
	unreadGuideFile(t, ac, "spaces/garden/AGENTS.md", "# G\n")
	if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, "spaces", "garden", "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "spaces/garden/AGENTS.md")})
	if ac.GuideRefused(AsUser("carol"), "spaces/garden/z") {
		t.Error("a page that can't be read makes the space's pages its owners'")
	}
}
