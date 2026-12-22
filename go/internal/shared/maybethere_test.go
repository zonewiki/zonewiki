package shared

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// Where the wiki's listing failed for dev, the store is asked of a link in
// a place the asker sees whose own listing failed, and of no other: to who
// doesn't see dev, and in bob's other spaces, a name no store can look up
// is missing as with dev whole.
func TestMayBeThereAsksOnlyThePlacesUnreadOnEveryStore(t *testing.T) {
	statsApartOnStores(t, func(t *testing.T, sh *Shared) {
		long := strings.Repeat("x", 300)
		statsApartShut(t, sh, "a")
		bob := access.AsUser("bob")
		for name, c := range map[string]struct {
			user  access.Asker
			there []string
			not   []string
		}{
			"alice":        {access.AsUser("alice"), []string{"zeta/a", "main/z"}, []string{"dev/a", "main/" + long, "zeta/" + long, "main/nosuch"}},
			"bob":          {bob, []string{"zeta/a", "main/z", "dev/a"}, []string{"main/" + long, "zeta/" + long, "zeta/nosuch", "Dev/a"}},
			"bob narrowed": {bob.WithSpaces([]string{"main", "zeta"}), []string{"zeta/a", "main/z"}, []string{"dev/a", "main/" + long, "zeta/" + long}},
		} {
			rq := &Req{User: c.user}
			for _, slug := range c.there {
				if !rq.MayBeThere(sh, slug) {
					t.Errorf("%s: %.20s is missing", name, slug)
				}
			}
			for _, slug := range c.not {
				if rq.MayBeThere(sh, slug) {
					t.Errorf("%s: %.20s may be there", name, slug)
				}
			}
		}
	})
}

// Where the places the asker sees couldn't be told either (unlisted then
// names them all, ""), a link into one they don't see is still missing and
// the store not asked of it.
func TestMayBeThereAsksNothingOfAPlaceNotSeenOnEveryStore(t *testing.T) {
	statsApartOnStores(t, func(t *testing.T, sh *Shared) {
		statsApartShut(t, sh, "a")
		for user, want := range map[string]bool{"alice": false, "bob": true} {
			rq := &Req{User: access.AsUser(user)}
			rq.PageFiles(sh)
			rq.unlisted = []string{""}
			if got := rq.MayBeThere(sh, "dev/a"); got != want {
				t.Errorf("%s: dev/a may be there: %v, want %v", user, got, want)
			}
		}
	})
}
