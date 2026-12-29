package spaces

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
)

// A page of a private space is marked 🔒 and its space's title, from its
// file (the name where the file has none), leading to its home; its crumb,
// its folder's label, Move folder… and Move to space… say the same. The personal
// space is marked Private, leading to /private, its crumb 🔒 Private.
func TestAPrivateSpaceIsMarkedByItsTitle(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = My <b>journal</b>\n")
	spacesWriteSpace(t, wk, "~alice/papers", "members = bob\n")
	alice := access.AsUser("alice")
	journal, _ := wk.Access.PlaceAt(layouttest.Private("alice", "journal"))
	want := access.Mark{Label: "My <b>journal</b>", Href: "/page/~/alice/journal/index", Title: "My <b>journal</b>: only you see this page"}
	if got := wk.Access.PageMark(layouttest.Private("alice", "journal", "x"), alice); got != want {
		t.Errorf("the mark: %+v, want %+v", got, want)
	}
	if got := wk.Access.PageMark(layouttest.Private("alice", "papers", "x"), alice).Label; got != "papers" {
		t.Errorf("a space without a title: %q", got)
	}
	if got := wk.Access.PageMark(layouttest.Own("alice", "x"), alice); got != (access.Mark{Label: "Private", Href: "/private", Title: "Private: only you see this page"}) {
		t.Errorf("the personal space: %+v", got)
	}
	for _, c := range []struct{ slug, want string }{{layouttest.Private("alice", "journal", "x"), "My <b>journal</b>"}, {layouttest.Own("alice", "x"), "Private"}} {
		if got, _ := wk.Access.PlaceCrumb(wk.Access.PlaceOf(c.slug), alice); got != (access.Crumb{Label: c.want, Sign: "private"}) {
			t.Errorf("the crumb of %s: %+v, want %q with a lock", c.slug, got, c.want)
		}
	}
	if got := wk.Access.FolderLabel(journal, layouttest.Private("alice", "journal", "notes"), alice); got != "My <b>journal</b>/notes" {
		t.Errorf("its folder's label: %q", got)
	}
	if !slices.Contains(wk.Access.FolderTargets(alice), access.FolderTarget{Folder: layouttest.Private("alice", "journal"), Title: "🔒 My <b>journal</b>: only you"}) {
		t.Errorf("Move folder… offers %+v", wk.Access.FolderTargets(alice))
	}
	spacesWritePages(t, wk, layouttest.Own("alice", "plan"))
	signs := map[string]string{}
	for _, tg := range wk.Spaces.ShareTargets(alice, layouttest.Own("alice", "plan")) {
		signs[tg.Title] = tg.Sign
	}
	if signs["My <b>journal</b>"] != "private" || signs["papers"] != "private" {
		t.Errorf("Move to space… offers %q", signs)
	}
	spacesWriteSpace(t, wk, "~alice/home", "title = My <b>journal</b>\n")
	if !slices.ContainsFunc(wk.Spaces.ShareTargets(alice, layouttest.Own("alice", "plan")), func(tg ShareTarget) bool { return tg.Title == "My <b>journal</b> (journal)" }) {
		t.Error("Move to space… doesn't tell the journal from the personal space of its title")
	}
}

// A title is its owner's text: a lock or people it begins with is never
// taken for the sign, which says what the space is, in its crumb and in
// Move to space…; Move folder…, whose menu holds text alone, says who sees
// each.
func TestATitleNeverSaysWhoseASpaceIs(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "cakes", "title = 🔒 Team\nmembers = alice:owns, bob\n")
	spacesWriteSpace(t, wk, "~alice/journal", "title = 👥 Mine\n")
	alice := access.AsUser("alice")
	for slug, want := range map[string]access.Crumb{
		layouttest.Space("cakes", "x"):              {Label: "🔒 Team", Sign: "people"},
		layouttest.Private("alice", "journal", "x"): {Label: "👥 Mine", Sign: "private"},
	} {
		if got, _ := wk.Access.PlaceCrumb(wk.Access.PlaceOf(slug), alice); got != want {
			t.Errorf("the crumb of %s: %+v, want %+v", slug, got, want)
		}
	}
	spacesWritePages(t, wk, layouttest.Own("alice", "plan"))
	signs := map[string]string{}
	for _, tg := range wk.Spaces.ShareTargets(alice, layouttest.Own("alice", "plan")) {
		signs[tg.Title] = tg.Sign
	}
	if sign, there := signs["🔒 Team (cakes)"]; !there || sign != "" {
		t.Errorf("the shared space in %q", signs)
	}
	if signs["👥 Mine"] != "private" {
		t.Errorf("the private space in %q", signs)
	}
	offered := map[string]string{}
	for _, tg := range wk.Access.FolderTargets(alice) {
		offered[tg.Folder] = tg.Title
	}
	for folder, want := range map[string]string{
		layouttest.Space("cakes"):              "🔒 Team (cakes): its members see it",
		layouttest.Private("alice", "journal"): "🔒 👥 Mine: only you",
		layouttest.Own("alice"):                "🔒 Private: only you",
	} {
		if offered[folder] != want {
			t.Errorf("Move folder… offers %s as %q, want %q", folder, offered[folder], want)
		}
	}
}
