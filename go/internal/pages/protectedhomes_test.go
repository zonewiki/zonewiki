package pages

import (
	"strings"
	"testing"

	"zonewiki/internal/access"
)

// protectedHomesOneStore: a wiki in one repository with alice in dev and
// her private space journal.
func protectedHomesOneStore(t *testing.T) *Pages {
	t.Helper()
	pg := testPages(t, nil)
	withGroups(t, pg, nil, "alice:dev", "bob")
	writeSpace(t, pg, "~alice/journal", "title = Journal\n")
	return pg
}

// The homes never renamed or deleted are where the layout keeps them: the
// wiki's, a user's personal space's, a made space's and a private space's;
// a page beside one is not, nor, with a repository per space, the bare
// index the one repository's home was, nor a dirty spelling of a home
// (~/Alice/home/index, no one's there).
func TestProtectedHomesAreTheLayouts(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name      string
		pg        func(*testing.T) *Pages
		protected []string
		not       []string
	}{
		{"OneStore", protectedHomesOneStore,
			[]string{"index", "spaces/~/alice/index", "spaces/dev/index", "spaces/~/alice/journal/index"},
			[]string{"spaces/~/alice/x", "spaces/dev/x", "spaces/~/alice/journal/x"}},
		{"SpaceStores", movedLinksSaidPages,
			[]string{"main/index", "~/alice/home/index", "dev/index", "~/alice/journal/index"},
			[]string{"index", "main/x", "~/alice/home/x", "dev/x", "~/alice/journal/x", "~/Alice/home/index", "~/alice/Home/index"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pg := c.pg(t)
			for _, slug := range c.protected {
				if !pg.IsProtected(slug) {
					t.Errorf("%s: not protected", slug)
				}
			}
			for _, slug := range c.not {
				if pg.IsProtected(slug) {
					t.Errorf("%s: protected", slug)
				}
			}
		})
	}
}

// A private space's own folder isn't moved by Move folder…: its user is
// told what moves a private space (Share… or Remove on Spaces), under
// either layout; with a repository per space anyone else, for whom the
// name is a store's all the same, is told it is a space's own folder.
func TestProtectedHomesFolderTopRefusal(t *testing.T) {
	t.Parallel()
	const private, spaceTop = "Share… or Remove on Spaces", "is a space's own folder"
	for _, c := range []struct {
		name, folder string
		pg           func(*testing.T) *Pages
		user         string
		want         string
	}{
		{"OneStore, alice", "spaces/~/alice/journal", protectedHomesOneStore, "alice", private},
		{"SpaceStores, alice", "~/alice/journal", movedLinksSaidPages, "alice", private},
		{"SpaceStores, bob", "~/alice/journal", movedLinksSaidPages, "bob", spaceTop},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			pg := c.pg(t)
			_, err := pg.CheckFolderMove(access.AsUser(c.user), c.folder, c.folder+"2", "")
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s moves %s: %v; want %q", c.user, c.folder, err, c.want)
			}
		})
	}
}
