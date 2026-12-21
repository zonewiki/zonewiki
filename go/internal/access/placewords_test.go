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
// personal one is (privateTitle): Private, another by its name, in its
// mark, its crumb and its folder's label alike.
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
	journal := place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	for p, want := range map[place.Place][]string{
		personal: {"Private", "Private: only you see this page", "🔒 Private", "🔒 Private/notes"},
		journal:  {"journal", "journal: only you see this page", "🔒 journal", "🔒 journal/notes"},
	} {
		_, mark := ac.PlaceMark(p)
		crumb, _ := ac.PlaceCrumb(p, AsUser("alice"))
		if got := []string{ac.SpaceTitle(p), mark, crumb.Label, ac.FolderLabel(p, ac.Layout().LinkedFolder(p)+"/notes")}; !slices.Equal(got, want) {
			t.Errorf("%+v said as %q, want %q", p, got, want)
		}
	}
}

// HomeFor names a space by its home only: a made space's, the personal
// space's and a private space's, each in the words a form takes; any
// other page of them, and the wiki's own home, is none.
func TestHomeForNamesASpaceByItsHomeOnly(t *testing.T) {
	ac := testAccess(t, map[string]string{"index": "# Home\n"})
	withGroups(t, ac, nil, "alice:dev")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for slug, want := range map[string]string{
		"spaces/dev/index":             "group:dev",
		"spaces/~/alice/index":         "private",
		"spaces/~/alice/journal/index": "private:journal",
		"index":                        "",
		"spaces/dev/notes":             "",
		"spaces/dev/notes/index":       "",
		"spaces/~/alice/journal/day":   "",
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
