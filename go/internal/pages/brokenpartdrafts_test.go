package pages

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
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
			if yes := sharedtest.DigestOf(err); yes != "" {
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
			if err := c.do(cn, ph, note); !pagefiles.NothingChanged(err) {
				t.Errorf("%v; want it refused with nothing changed", err)
			}
			if now := movesLast(t, cn, c.draft); now.Sha != was.Sha {
				t.Errorf("%s: a new version %+v of a refused write", c.draft, now)
			}
		})
	}
}

// A folder's move and an append are refused, nothing moved or re-pointed,
// where a draft of a page they write can't be committed first (a stopped
// git's index.lock), in the space they write in or in dev, whose page links
// there; who doesn't see dev isn't told its name.
func TestAMoveOrAnAppendIsRefusedWhereADraftCantBeCommittedFirst(t *testing.T) {
	alice := access.AsUser("alice")
	for name, do := range map[string]func(cn *Pages, ph shared.PagesHeld, note string) error{
		"folder move": func(cn *Pages, ph shared.PagesHeld, _ string) error {
			_, _, _, err := cn.MoveFolderOp(ph, alice, "main/f", "main/g", "", "yes")
			return err
		},
		"append": func(cn *Pages, ph shared.PagesHeld, note string) error {
			_, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/p", "Idea", "", "")
			if yes := sharedtest.DigestOf(err); yes != "" {
				_, _, _, err = cn.AppendQuicknote(ph, alice, note, "main/p", "Idea", "", yes)
			}
			return err
		},
	} {
		for _, locked := range []string{"main", "dev"} {
			t.Run(name+"/"+locked, func(t *testing.T) {
				cn := brokenPartWiki(t, "objects", false)
				clock(t, cn, time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC))
				ph := sharedtest.HoldPages(t, cn)
				note := pageThereNote(t, ph, cn, alice)
				was := map[string]string{"dev/b": "# B\n\n[[/main/f/x]] [[/" + note + "]]\n", "main/f/x": "# X\n\ncarol's\n", "main/p": "# P\n\ncarol's\n"}
				for slug, text := range was {
					who := "carol"
					if slug == "dev/b" {
						who = "bob"
					}
					accesstest.LandDraft(t, cn.Access, who, slug+".md", text)
				}
				lock := filepath.Join(cn.Cfg.Data, locked, ".git", "index.lock")
				if err := errors.Join(os.WriteFile(lock, nil, 0o644), os.Chtimes(lock, time.Unix(1, 0), time.Unix(1, 0))); err != nil { // old: no save waits for it
					t.Fatal(err)
				}
				err := do(cn, ph, note)
				if !pagefiles.NothingChanged(err) || locked == "dev" && strings.Contains(err.Error(), "dev") {
					t.Errorf("%v; want it refused with nothing changed, dev not named", err)
				}
				if err := os.Remove(lock); err != nil {
					t.Fatal(err)
				}
				for slug, text := range was {
					if got, _, err := cn.PageStore().Read(t.Context(), slug); err != nil || got != text {
						t.Errorf("%s: %q, %v; want %q", slug, got, err, text)
					}
				}
				if _, _, err := cn.PageStore().Read(t.Context(), note); err != nil {
					t.Errorf("the note: %v", err)
				}
			})
		}
	}
}

// A folder's move past a dev it leaves the links in, as dev can't say what
// is uncommitted, says so once in the log, and dev's own error once.
func TestAMoveLogsOnceWhatItLeavesInABrokenSpace(t *testing.T) {
	cn := brokenPartWiki(t, "objects", false)
	brokenPartDamage(t, cn, "objects")
	ph := sharedtest.HoldPages(t, cn)
	var err error
	logged := plaintest.StderrOf(t, func() {
		_, _, _, err = cn.MoveFolderOp(ph, access.AsUser("alice"), "main/f", "main/g", "", "yes")
	})
	if err != nil {
		t.Error(err)
	}
	if left := strings.Count(logged, "links in dev are left as they are"); left != 1 {
		t.Errorf("logged %d times that dev's links are left:\n%s", left, logged)
	}
	if why := strings.Count(logged, `the store of "dev" couldn't answer`); why != 1 {
		t.Errorf("logged %d times why:\n%s", why, logged)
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
			if how != "modified" {
				return // on git zeta's store alone is asked, whatever the files
			}
			if _, held, err := cn.UndoLookups(zeta.Store, []string{string(zeta.ID)}, many("x.md")); err == nil {
				t.Errorf("a file in no space: %v; want the whole wiki asked, an error", held)
			}
		})
	}
}
