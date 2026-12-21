package access

// SpaceStoresPlaceOf and PlaceReadersIn, free of an Access, for the
// format's readers check (internal/reformat/readers.go).

import (
	"maps"
	"slices"
	"testing"

	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// SpaceStoresPlaceOf reads every rel as PlaceOf does under SpaceStores,
// but for the wiki's guide, which it reads as the main space's.
func TestSpaceStoresPlaceSameAsPlaceOf(t *testing.T) {
	ac := placeSpacedAccess(t)
	guide := 0
	rels := append([]string{"main/x", "main/a/b.md", "main/wiki-guide", "main/AGENTS.md", "main/CLAUDE.md", "dev/x",
		"~/alice/home/x", "~/alice/journal/x", "~/bob/home/x"}, placeSpacedNoOnes...)
	for _, rel := range rels {
		want := ac.PlaceOf(rel)
		if want.Kind == place.OfGuide {
			want, guide = place.Everyone(), guide+1
		}
		if got := SpaceStoresPlaceOf(ac.Settings(), rel); got != want {
			t.Errorf("%s: SpaceStoresPlaceOf %+v, PlaceOf %+v", rel, got, want)
		}
	}
	if guide != 3 {
		t.Errorf("%d of the rels read as the wiki's guide, want 3", guide)
	}
	if got := SpaceStoresPlaceOf(nil, "main/x"); got.Kind != place.OfNoOne {
		t.Errorf("no settings: %+v, want no one's", got)
	}
}

// PlaceReadersIn: who sees each place (Sees, asked as themselves), a
// visitor where the main space takes one in; false where the settings
// alone can't tell, never no one.
func TestPlaceReadersIn(t *testing.T) {
	ac := placeSpacedAccess(t)
	writeSpace(t, ac, "main", "members = everyone:reads\n")
	s := ac.Settings()
	for _, p := range []place.Place{place.Everyone(), {Kind: place.OfSpace, Name: "dev"}, {Kind: place.OfSpace, Name: "ghost"},
		{Kind: place.OfUser, Name: "alice"}, {Kind: place.OfUser, Name: "alice", Space: "journal"}, {Kind: place.OfNoOne}} {
		got, ok := PlaceReadersIn(s, p)
		var want []string
		for _, u := range append(slices.Sorted(maps.Keys(s.Users)), store.Visitor) {
			if ac.Sees(p, AsUser(u)) {
				want = append(want, u)
			}
		}
		if !ok || !slices.Equal(got, want) {
			t.Errorf("%+v: %q %v, want %q", p, got, ok, want)
		}
	}
	if got, _ := PlaceReadersIn(s, place.Everyone()); !slices.Contains(got, store.Visitor) {
		t.Errorf("main space with everyone: %q, want a visitor among them", got)
	}
	for _, c := range []struct {
		name string
		ok   bool
	}{{"nil", false}, {"task", false}, {"guide", false}} {
		var got []string
		var ok bool
		switch c.name {
		case "nil":
			got, ok = PlaceReadersIn(nil, place.Everyone())
		case "task":
			got, ok = PlaceReadersIn(s, place.Place{Kind: place.OfTask, Name: "t1"})
		case "guide":
			got, ok = PlaceReadersIn(s, place.Place{Kind: place.OfGuide})
		}
		if ok || got != nil {
			t.Errorf("%s: %q %v, want can't tell", c.name, got, ok)
		}
	}
}
