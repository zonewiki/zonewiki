package spaces

import (
	"maps"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/people"
)

// While a change of the settings waits, a narrowed admin connection is an
// admin at a space it reaches only under both: lowered in the change, or
// raised only in it, it manages nothing.
func TestANarrowedAdminConnectionManagesOnlyUnderBothSettings(t *testing.T) {
	for _, raised := range []bool{false, true} {
		wk := adminReachWiki(t)
		n := access.AsUser("dana").WithSpaces([]string{"garden"})
		before := wk.Settings()
		after := *before
		users := maps.Clone(before.Users)
		d := *users["dana"]
		d.Role = people.RoleEditor
		users["dana"] = &d
		after.Users = users
		if raised { // dana an editor now, an admin in the change
			cur := *before.Users["dana"]
			cur.Role = people.RoleEditor
			before.Users["dana"] = &cur
			d.Role = people.RoleAdmin
		}
		wk.BeginRequest()
		wk.BetweenRequests(&after)
		if wk.Settings() != before || wk.LatestSettings() != &after {
			wk.EndRequest()
			t.Fatal("the change isn't waiting")
		}
		if wk.ManagesSpace(n, "garden") {
			t.Errorf("raised=%v: the narrowed connection manages garden while dana is admin under one settings only", raised)
		}
		if wk.AdminAt(n, access.SpacePlace("garden")) {
			t.Errorf("raised=%v: AdminAt true under one settings only", raised)
		}
		if got := wk.EverySpace(&content.Req{User: n}); len(got) != 0 {
			t.Errorf("raised=%v: rows %v", raised, got)
		}
		wk.EndRequest()
	}
}
