package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// The private spaces a user has (PrivatePlaces): the personal space first,
// as one, for the user it is; none for a visitor, a connection not given
// Private, or a wiki without users. A private space is called as the
// personal one is (privateTitle): Private, another by its name, in its
// mark, its crumb and its folder's label alike.
func TestPrivatePlacesAndTheirTitle(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if got := ac.PrivatePlaces(AsUser("alice")); got != nil {
		t.Errorf("without users: %+v, want none", got)
	}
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
		if got := []string{ac.SpaceTitle(p), mark, crumb.Label, ac.FolderLabel(p, p.Folder()+"/notes")}; !slices.Equal(got, want) {
			t.Errorf("%+v said as %q, want %q", p, got, want)
		}
	}
}
