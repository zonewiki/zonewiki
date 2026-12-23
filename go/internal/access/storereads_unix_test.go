//go:build unix

package access

import (
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// The pages at the wiki's top a user doesn't see, in the layout before a
// store per space, aren't listed past one the store skips (a pipe in a
// page's place): its error, not a shorter list.
func TestUnseenAtTopRefusesPastASkippedPage(t *testing.T) {
	accessOnDiskOnly(t, "a page that is a pipe only a disk has")
	t.Parallel()
	ac := testAccess(t, nil)
	ac.SplitStores(place.OneStore, []storage.StoreKey{""})
	withUsers(t, ac, "alice")
	for _, page := range []string{"index.md", "spaces.md"} {
		listingsSpacedWrite(t, ac, page, "# P\n")
	}
	if got, err := ac.UnseenAtTop(AsUser("alice")); err != nil || !slices.Equal(got, []string{"spaces"}) {
		t.Fatalf("listed whole: %q, %v", got, err)
	}
	if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ac.UnseenAtTop(AsUser("alice")); err == nil {
		t.Errorf("a top listed in part: %q", got)
	}
}

// What a user sees is listed past an entry that is no page (a pipe named
// as one), directly in a space's folder as below it; a folder of a space
// they see that can't be listed is the error; nothing of a space they
// don't see is either.
func TestSeenPagesPassOverAPipeAndRefuseAnUnlistedFolder(t *testing.T) {
	accessOnDiskOnly(t, "a page that is a pipe only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/a/b": "# B\n", "dev/a/b": "# B\n"})
	withGroups(t, ac, nil, "alice:dev", "bob")
	storeReadsStores(t, ac)
	listed := func(user string) string {
		t.Helper()
		pages, err := ac.SeenPagesStrict(AsUser(user), "")
		if err != nil {
			return "refused"
		}
		var slugs []string
		for _, p := range pages {
			slugs = append(slugs, p.Slug)
		}
		slices.Sort(slugs)
		return strings.Join(slugs, " ")
	}
	for _, pipe := range []string{"main/pipe.md", "main/a/pipe.md", "dev/pipe.md"} {
		if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, filepath.FromSlash(pipe)), 0o600); err != nil {
			t.Fatal(err)
		}
		if a, b := listed("alice"), listed("bob"); a != "dev/a/b main/a/b main/index" || b != "main/a/b main/index" {
			t.Errorf("past %s alice's pages are %q, bob's %q", pipe, a, b)
		}
	}
	accessUnlistable(t, ac.Cfg.Data, "dev/a/zz")
	if a, b := listed("alice"), listed("bob"); a != "refused" || b != "main/a/b main/index" {
		t.Errorf("with a folder of dev unlisted alice's pages are %q, bob's %q", a, b)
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
	unreadGuideFile(t, ac, "garden/AGENTS.md", "# G\n")
	if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, "garden", "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "garden/AGENTS.md")})
	if ac.GuideRefused(AsUser("carol"), "garden/z") {
		t.Error("a page that can't be read makes the space's pages its owners'")
	}
}

// A pipe in the place of a guide (a space's AGENTS.md, the wiki's
// wiki-guide at the top) is a guide that can't be read: the store skips it,
// and its place's pages are written only by who writes its guides, as
// where a guide's text can't be read.
func TestAPipeByAGuidesNameIsAGuideUnread(t *testing.T) {
	accessOnDiskOnly(t, "a guide that is a pipe only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("carol", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "garden", "members = alice:owns, carol:writes\n")
	unreadGuideFile(t, ac, "garden/x.md", "# X\n")
	unreadGuideFile(t, ac, "main/notes/z.md", "# Z\n")
	carol := AsUser("carol")
	for _, rel := range []string{"garden/AGENTS.md", "main/wiki-guide.md"} {
		if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)), 0o600); err != nil {
			t.Fatal(err)
		}
		ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), rel)})
	}
	if !ac.GuideRefused(carol, "garden/z") {
		t.Error("a pipe by a space's guide's name: its writer writes the space's pages")
	}
	if ac.GuideRefused(AsUser("alice"), "garden/z") {
		t.Error("a pipe by a space's guide's name: its owner refused")
	}
	if !ac.GuideRefused(carol, "main/notes/z") {
		t.Error("a pipe by the wiki's guide's name: a writer of the main space writes its pages")
	}
}

// IterPagesStrict lists past a page the store skips for being no file (a
// pipe in its place: no text a rename would rewrite), as IterPages does.
func TestIterPagesStrictListsPastAPipe(t *testing.T) {
	accessOnDiskOnly(t, "a page that is a pipe only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/a/b": "# B\n"})
	if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, "main", "a", "pipe.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	pages, err := ac.IterPagesStrict()
	var slugs []string
	for _, p := range pages {
		slugs = append(slugs, p.Slug)
	}
	slices.Sort(slugs)
	if err != nil || !slices.Equal(slugs, []string{"main/a/b", "main/index"}) {
		t.Errorf("listed %v, %v", slugs, err)
	}
}
