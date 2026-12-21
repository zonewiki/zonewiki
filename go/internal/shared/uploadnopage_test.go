package shared

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
)

// An upload for no page ("" or "/") is the main space's, in each layout:
// kept there for a member of main, refused to a user outside it (main
// narrowed to the group dev) and to a connection given another space
// only, never kept anywhere else instead. A page in no store stays
// refused.
func TestUploadNoPageIsTheMainSpaces(t *testing.T) {
	for _, layout := range []struct {
		name string
		make func(t *testing.T) *Shared
	}{
		{"OneStore", func(t *testing.T) *Shared { return testShared(t, map[string]string{"a": "# A\n"}) }},
		{"SpaceStores", func(t *testing.T) *Shared { return spacedCallersShared(t) }},
	} {
		t.Run(layout.name, func(t *testing.T) {
			sh := layout.make(t)
			withGroups(t, sh, nil, "alice:dev", "bob")
			writeSpace(t, sh, place.MainSpaceFile, "members = @dev, admins:owns\n")
			alice := access.AsUser("alice")
			for _, c := range []struct {
				name  string
				asker access.Asker
				page  string
				ok    bool
			}{
				{"a member of main", alice, "", true},
				{"a member of main, the page /", alice, "/", true},
				{"a user outside main", access.AsUser("bob"), "", false},
				{"a connection given dev only", alice.WithSpaces([]string{"dev"}), "", false},
				{"a connection given main", alice.WithSpaces([]string{"main"}), "", true},
			} {
				p, ok := sh.UploadPlace(c.asker, c.page)
				want := place.Place{}
				if c.ok {
					want = place.Everyone()
				}
				if ok != c.ok || p != want {
					t.Errorf("%s: UploadPlace(%q) = %+v, %v; want %+v, %v", c.name, c.page, p, ok, want, c.ok)
				}
			}
			if layout.name == "SpaceStores" {
				if p, ok := sh.UploadPlace(alice, "a"); ok {
					t.Errorf("a page in no store: UploadPlace(a) = %+v, true; want refused", p)
				}
			}
		})
	}
}
