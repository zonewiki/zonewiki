package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// Another's draft in a file the rename writes is still committed first, in
// its writer's name, with dev broken; one whose space can't say who wrote
// what refuses the write where the mover's own landing writes there.
func TestOthersDraftsAreKeptPastASpaceThatCantBeReadOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"folder", "objects", "modified"} { // a draft is told past a damaged stamp
		t.Run(how, func(t *testing.T) {
			cn := brokenPartWiki(t, how, false)
			x1Draft(t, cn, "zeta/y.md", "bob")
			brokenPartDamage(t, cn, how)
			ph, at := sharedtest.HoldPages(t, cn), func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
			for _, user := range []string{"alice", "dana"} {
				if unasked, err := cn.CommitOthersDrafts(ph, access.AsUser(user), nil, []string{at("dev/n.md"), at("zeta/y.md")}); err != nil || !slices.Equal(unasked, []string{"dev"}) {
					t.Errorf("%s, links alone in dev: unasked %q, %v; want dev", user, unasked, err)
				}
				if _, err := cn.CommitOthersDrafts(ph, access.AsUser(user), []string{at("dev/n.md")}, nil); err == nil {
					t.Errorf("%s, a file of the write's own in dev: written on", user)
				}
			}
			if _, err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), nil, []string{at("dev/n.md")}); err == nil {
				t.Error("bob, who sees dev: written on")
			}
			if e := movesLast(t, cn, "zeta/y.md"); e.Author != "bob" {
				t.Errorf("zeta/y's draft: %+v, want bob's commit", e)
			}
			if _, err := cn.KeepPendingPages(ph, []string{at("dev/n.md")}, "x"); err == nil {
				t.Error("KeepPendingPages of dev's draft: written on")
			}
			if n, err := cn.KeepPendingPages(ph, []string{at("zeta/z.md"), at("main/a.md")}, "x"); err != nil || n != 0 {
				t.Errorf("KeepPendingPages past dev: %d, %v", n, err)
			}
		})
	}
}
