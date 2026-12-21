package access

import (
	"strings"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// layoutWordsRows: per layout (as layoutHomesRows) the folders alice's
// personal space and dev are named by in words, and the link to her
// private space journal's home.
var layoutWordsRows = []struct {
	name                    string
	layout                  place.StoreLayout
	personalFolder, devPage string
	devFolder, journalFold  string
	journalURL              string
}{
	{"OneStore", place.OneStore, "spaces/~/alice", "spaces/dev/x", "spaces/dev", "spaces/~/alice/journal",
		"/page/spaces/~/alice/journal/index"},
	{"SpaceStores", place.SpaceStores, "~/alice/home", "dev/x", "dev", "~/alice/journal",
		"/page/~/alice/journal/index"},
}

// The words and links that name a place's folder or home name the
// layout's: HomeURL links a private space's home, PageSeenBy and
// ListSeenBy say a private page's or list's folder and a made space's,
// FolderLabel names a folder inside p's by p's own name, never the one
// repository's spelling under SpaceStores.
func TestLayoutWordsNameTheLayoutsFolders(t *testing.T) {
	t.Parallel()
	for _, c := range layoutWordsRows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ac := layoutHomesAccess(t, c.layout)
			alice := place.Place{Kind: place.OfUser, Name: "alice"}
			journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
			if got := ac.HomeURL(journal); got != c.journalURL {
				t.Errorf("HomeURL(journal) = %q, want %q", got, c.journalURL)
			}
			if got, want := ac.PageSeenBy(c.personalFolder+"/notes"), "(a private page, in "+c.personalFolder+"/)"; !strings.Contains(got, want) {
				t.Errorf("PageSeenBy of alice's page = %q, want it to hold %q", got, want)
			}
			if got, want := ac.PageSeenBy(c.devPage), "; its folder is "+c.devFolder+"/)"; !strings.Contains(got, want) {
				t.Errorf("PageSeenBy(%s) = %q, want it to hold %q", c.devPage, got, want)
			}
			if got, want := ac.ListSeenBy(taskmodel.UserOwner("alice")), "only alice (a private list, in "+c.personalFolder+"/)"; got != want {
				t.Errorf("ListSeenBy(alice) = %q, want %q", got, want)
			}
			for _, f := range []struct {
				p         place.Place
				dir, want string
			}{
				{alice, c.personalFolder + "/notes", "🔒 Private/notes"},
				{journal, c.journalFold + "/notes", "🔒 Journal/notes"},
				{SpacePlace("dev"), c.devFolder + "/specs", "👥 dev/specs"},
			} {
				if got := ac.FolderLabel(f.p, f.dir); got != f.want {
					t.Errorf("FolderLabel(%+v, %s) = %q, want %q", f.p, f.dir, got, f.want)
				}
			}
		})
	}
}
