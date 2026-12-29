package access

import (
	"strings"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// The words and links that name a place's folder or home name the
// layout's: HomeURL links a private space's home, PageSeenBy and
// ListSeenBy say a private page's or list's folder and a made space's,
// FolderLabel names a folder inside p's by p's own name, never an old
// wiki's spelling.
func TestLayoutWordsNameTheLayoutsFolders(t *testing.T) {
	t.Parallel()
	ac := placeSpacedAccess(t)
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	if got, want := ac.HomeURL(journal), "/page/~/alice/journal/index"; got != want {
		t.Errorf("HomeURL(journal) = %q, want %q", got, want)
	}
	if got, want := ac.HomeText(journal), PrivateSpaceHomeText("Journal"); got != want {
		t.Errorf("HomeText(journal) = %q, want %q", got, want)
	}
	if got, want := ac.pageSeenBy("~/alice/home/notes"), "(a private page, in ~/alice/home/)"; !strings.Contains(got, want) {
		t.Errorf("PageSeenBy of alice's page = %q, want it to hold %q", got, want)
	}
	if got, want := ac.pageSeenBy("dev/x"), "; its folder is dev/)"; !strings.Contains(got, want) {
		t.Errorf("PageSeenBy(dev/x) = %q, want it to hold %q", got, want)
	}
	if got, want := ac.listSeenBy(taskmodel.UserOwner("alice")), "only alice (a private list, in ~/alice/home/)"; got != want {
		t.Errorf("ListSeenBy(alice) = %q, want %q", got, want)
	}
	for _, f := range []struct {
		p         place.Place
		dir, want string
	}{
		{alice, "~/alice/home/notes", "Private/notes"},
		{journal, "~/alice/journal/notes", "Journal/notes"},
		{SpacePlace("dev"), "dev/specs", "dev/specs"},
	} {
		if got := ac.FolderLabel(f.p, f.dir, AsUser("alice")); got != f.want {
			t.Errorf("FolderLabel(%+v, %s) = %q, want %q", f.p, f.dir, got, f.want)
		}
	}
}
