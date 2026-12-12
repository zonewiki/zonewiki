package access

import (
	"testing"
	"zonewiki/internal/place"
)

// An admin is one at a place only through a connection that reaches it
// (AdminAt): a space by its limit name, the main space by "main". At a
// place that is no space (of no kind, a user's own) no one is, as there a
// reach isn't told; who is no admin is none anywhere.
func TestAdminAtAsksTheConnectionsReach(t *testing.T) {
	t.Parallel()
	ac := membersWiki(t)
	dana := AsUser("dana")
	garden := dana.WithSpaces([]string{"garden"})
	noPrivate := dana
	noPrivate.NoPrivate = true
	for _, c := range []struct {
		name string
		user Asker
		p    place.Place
		want bool
	}{
		{"dana at garden", dana, SpacePlace("garden"), true},
		{"dana at the main space", dana, place.Everyone(), true},
		{"dana at a place of no kind", dana, place.Place{}, false},
		{"given garden, at garden", garden, SpacePlace("garden"), true},
		{"given garden, at loft", garden, SpacePlace("loft"), false},
		{"given garden, at the main space", garden, place.Everyone(), false},
		{"given garden, at a place of no kind", garden, place.Place{}, false},
		{"dana at her own place, no space", dana, place.Place{Kind: place.OfUser, Name: "dana"}, false},
		{"given no private place, at garden", noPrivate, SpacePlace("garden"), true},
		{"alice at garden", AsUser("alice"), SpacePlace("garden"), false},
	} {
		if got := ac.AdminAt(c.user, c.p); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
