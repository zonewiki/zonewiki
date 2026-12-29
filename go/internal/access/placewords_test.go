package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// The private spaces a user has (PrivatePlaces): the personal space first,
// as one, for the user it is; none for a visitor, a connection not given
// Private. A private space is called as the
// personal one is (privateTitle): Private or its file's title, another by
// its name, in its mark, its crumb and its folder's label alike; one of the
// personal space's title has its name beside it.
func TestPrivatePlacesAndTheirTitle(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice", "bob")
	personal := place.Place{Kind: place.OfUser, Name: "alice"}
	for _, c := range []struct {
		who  Asker
		want []place.Place
	}{
		{AsUser("alice"), []place.Place{personal}},
		{AsUser(store.Visitor), nil},
		{Asker{Name: "alice", NoPrivate: true}, nil},
	} {
		if got := ac.PrivatePlaces(c.who); !slices.Equal(got, c.want) {
			t.Errorf("PrivatePlaces(%+v) = %+v, want %+v", c.who, got, c.want)
		}
	}
	bobs := place.Place{Kind: place.OfUser, Name: "bob"}
	writeSpace(t, ac, "~bob/home", "title = Diary\n")
	writeSpace(t, ac, "~bob/papers", "title = diary\n")
	if got := ac.MarkLabel(place.Place{Kind: place.OfUser, Name: "bob", Space: "papers"}, AsUser("bob")); got != "diary (papers)" {
		t.Errorf("a private space of his home's title: %q", got)
	}
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for p, want := range map[place.Place][]string{
		personal: {"Private", "Private: only you see this page", "Private", "Private/notes"},
		bobs:     {"Diary", "Diary: only you see this page", "Diary (home)", "Diary (home)/notes"},
		journal:  {"journal", "journal: only you see this page", "journal", "journal/notes"},
	} {
		_, mark := ac.PlaceMark(p)
		crumb, _ := ac.PlaceCrumb(p, AsUser(p.Name))
		if got := []string{ac.SpaceTitle(p), mark, crumb.Label, ac.FolderLabel(p, p.LinkedFolder()+"/notes", AsUser(p.Name))}; !slices.Equal(got, want) {
			t.Errorf("%+v said as %q, want %q", p, got, want)
		}
	}
}

// HomeFor names a space by its home only: a made space's, the personal
// space's and a private space's, each in the words a form takes; any
// other page of them, and the wiki's own home, is none.
func TestHomeForNamesASpaceByItsHomeOnly(t *testing.T) {
	ac := testAccess(t, map[string]string{"main/index": "# Home\n"})
	withGroups(t, ac, nil, "alice:dev")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for slug, want := range map[string]string{
		"dev/index":             "group:dev",
		"~/alice/home/index":    "private",
		"~/alice/journal/index": "private:journal",
		"main/index":            "",
		"dev/notes":             "",
		"dev/notes/index":       "",
		"~/alice/journal/day":   "",
	} {
		got, p := ac.HomeFor(slug)
		if got != want {
			t.Errorf("HomeFor(%s) = %q, want %q", slug, got, want)
		}
		if p != ac.PlaceOf(slug) {
			t.Errorf("HomeFor(%s): place %+v, not PlaceOf's %+v", slug, p, ac.PlaceOf(slug))
		}
	}
}
