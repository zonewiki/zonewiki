package pages

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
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

// A folder's move and an append refused, as a space whose page links there
// can't say what is uncommitted, commit nothing first: the draft of what
// they write is still one.
func TestARefusalOverABrokenSpaceCommitsNothing(t *testing.T) {
	bob := access.AsUser("bob")
	for name, c := range map[string]struct {
		draft string
		do    func(cn *Pages, ph shared.PagesHeld, note string) error
	}{
		"folder move": {"main/f/x.md", func(cn *Pages, ph shared.PagesHeld, _ string) error {
			_, _, _, err := cn.MoveFolderOp(ph, bob, "main/f", "main/g", "", "yes")
			return err
		}},
		"append": {"main/p.md", func(cn *Pages, ph shared.PagesHeld, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, bob, note, "main/p", "Idea", "", "")
			if yes := digestOf(err); yes != "" {
				_, _, _, err = cn.AppendQuicknote(ph, bob, note, "main/p", "Idea", "", yes)
			}
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			cn := brokenPartWiki(t, "objects", false)
			clock(t, cn, time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))
			ph := sharedtest.HoldPages(t, cn)
			note := pageThereNote(t, ph, cn, bob)
			movesPutFile(t, cn, "dev/b.md", []byte("# B\n\n[[/main/f/x]] [[/"+note+"]]\n"))
			x1Draft(t, cn, c.draft, "alice")
			was := movesLast(t, cn, c.draft)
			brokenPartDamage(t, cn, "objects")
			if err := c.do(cn, ph, note); err == nil || !strings.HasPrefix(err.Error(), "nothing was changed") {
				t.Errorf("%v; want it refused with nothing changed", err)
			}
			if now := movesLast(t, cn, c.draft); now.Sha != was.Sha {
				t.Errorf("%s: a new version %+v of a refused write", c.draft, now)
			}
		})
	}
}

// An undo of many files asks only their space what is uncommitted: past a
// broken dev for zeta's, refused for dev's own.
func TestAnUndoOfManyAsksTheSpaceOfItsFilesOnSQLiteToo(t *testing.T) {
	for _, how := range []string{"objects", "modified"} {
		t.Run(how, func(t *testing.T) {
			cn := brokenPartWiki(t, how, false)
			x1Draft(t, cn, "zeta/y.md", "bob")
			zeta, dev := movesLast(t, cn, "zeta/z.md").Sha, movesLast(t, cn, "dev/b.md").Sha
			brokenPartDamage(t, cn, how)
			many := func(rel string) []string { return slices.Repeat([]string{rel}, UndoBatch+1) }
			_, held, err := cn.UndoLookups(zeta.Store, []string{string(zeta.ID)}, many("zeta/y.md"))
			if err != nil || !held["zeta/y.md"] || held["zeta/z.md"] {
				t.Errorf("zeta's: %v, %v; want y held alone", held, err)
			}
			if _, held, err := cn.UndoLookups(dev.Store, []string{string(dev.ID)}, many("dev/n.md")); err == nil {
				t.Errorf("dev's: %v; want an error", held)
			}
		})
	}
}
