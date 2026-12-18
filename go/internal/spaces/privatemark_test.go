package spaces

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// A page of a private space is marked 🔒 and its space's title, from its
// file (the name where the file has none), leading to its home; its crumb,
// its folder's label, Move folder… and Move to space… say the same. The personal
// space keeps its lock alone (no mark: the page view draws it) and its
// crumb 🔒 Private.
func TestAPrivateSpaceIsMarkedByItsTitle(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = My <b>journal</b>\n")
	spacesWriteSpace(t, wk, "~alice/papers", "members = bob\n")
	alice := access.AsUser("alice")
	journal, _ := wk.Access.PlaceAt("spaces/~/alice/journal")
	want := access.Mark{Label: "My <b>journal</b>", Href: "/page/spaces/~/alice/journal/index", Title: "My <b>journal</b>: only you see this page"}
	if got := wk.Access.PageMark("spaces/~/alice/journal/x", alice); got != want {
		t.Errorf("the mark: %+v, want %+v", got, want)
	}
	if got := wk.Access.PageMark("spaces/~/alice/papers/x", alice).Label; got != "papers" {
		t.Errorf("a space without a title: %q", got)
	}
	if got := wk.Access.PageMark("spaces/~/alice/x", alice); got != (access.Mark{}) {
		t.Errorf("the personal space: %+v", got)
	}
	for _, c := range []struct{ slug, want string }{{"spaces/~/alice/journal/x", "🔒 My <b>journal</b>"}, {"spaces/~/alice/x", "🔒 Private"}} {
		if got, _ := wk.Access.PlaceCrumb(wk.Access.PlaceOf(c.slug), alice); got.Label != c.want {
			t.Errorf("the crumb of %s: %q, want %q", c.slug, got.Label, c.want)
		}
	}
	if got := wk.Access.FolderLabel(journal, "spaces/~/alice/journal/notes"); got != "🔒 My <b>journal</b>/notes" {
		t.Errorf("its folder's label: %q", got)
	}
	if !slices.Contains(wk.Access.FolderTargets(alice), access.FolderTarget{Folder: "spaces/~/alice/journal", Title: "🔒 My <b>journal</b>"}) {
		t.Errorf("Move folder… offers %+v", wk.Access.FolderTargets(alice))
	}
	spacesWritePages(t, wk, "spaces/~/alice/plan")
	var titles []string
	for _, tg := range wk.Spaces.ShareTargets(alice, "spaces/~/alice/plan") {
		titles = append(titles, tg.Title)
	}
	if !slices.Contains(titles, "🔒 My <b>journal</b>") || !slices.Contains(titles, "🔒 papers") {
		t.Errorf("Move to space… offers %q", titles)
	}
}
