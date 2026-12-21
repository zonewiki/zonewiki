package pages

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
)

// On SQLite the grep reads the pages of the places the asker sees: their
// hits are found, and no other place's page is a hit.
func TestOnSQLiteTheGrepFindsWhatTheAskerSees(t *testing.T) {
	cn := writersOnSQLite(t)
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", ""))
	writeSpace(t, cn, "garden", "members = alice:owns\n")
	for _, rel := range []string{"main/a.md", "garden/b.md", "~/alice/home/c.md", "~/bob/home/d.md"} {
		writersLand(t, cn, "", rel, "# P\n\nneedle\n", false)
	}
	for who, want := range map[string][]string{"alice": {"garden/b", "main/a", "~/alice/home/c"}, "bob": {"main/a", "~/bob/home/d"}} {
		hits, err := cn.GrepPages(access.AsUser(who), "needle", false)
		var got []string
		for _, h := range hits {
			got = append(got, h.Slug)
		}
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s's grep hits %q, %v; want %q", who, got, err, want)
		}
	}
}
