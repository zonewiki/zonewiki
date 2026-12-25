package spaces

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// A change of a space whose line .zone/spaces.log can't take is made all
// the same, so it is answered as made, and the server's log has the line:
// who let whom in, or took whom out, is on record there.
func TestAChangeOfASpaceIsMadeThoughItsLogCantBeWritten(t *testing.T) { // no t.Parallel: StderrOf
	alice, bob, frank := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("frank")
	members := func(list string) func(*testing.T, *spacesTestWiki) error {
		return func(t *testing.T, wk *spacesTestWiki) error {
			now := entries(t, wk, list)
			return wk.SpaceMembersOp(alice, "garden", now, spacesSpaceMembersYes(wk, "garden", now))
		}
	}
	sees := func(wk *spacesTestWiki, name string, user access.Asker) bool {
		return wk.Sees(access.SpacePlace(name), user)
	}
	for name, c := range map[string]struct {
		change func(*testing.T, *spacesTestWiki) error
		made   func(*spacesTestWiki) bool
		line   string // of the log line, what the server's log says
	}{
		"making a space": {func(_ *testing.T, wk *spacesTestWiki) error {
			_, err := wk.MakeSpaceOp(alice, "orchard", "", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}})
			return err
		}, func(wk *spacesTestWiki) bool { return sees(wk, "orchard", bob) },
			`"by":"alice","space":"orchard","added":["bob:reads","alice:owns"]`},
		"letting in": {members("alice:owns, bob, frank"),
			func(wk *spacesTestWiki) bool { return sees(wk, "garden", frank) },
			`"by":"alice","space":"garden","added":["frank:writes"]`},
		"taking out": {members("alice:owns"),
			func(wk *spacesTestWiki) bool { return !sees(wk, "garden", bob) },
			`"by":"alice","space":"garden","removed":["bob"]`},
		"title": {func(_ *testing.T, wk *spacesTestWiki) error { return wk.SpaceTitleOp(alice, "garden", "Beds") },
			func(wk *spacesTestWiki) bool { sp, _ := wk.Space("garden"); return sp.Title == "Beds" },
			`"by":"alice","space":"garden","title":"Beds"`},
		"archive": {func(_ *testing.T, wk *spacesTestWiki) error { return wk.SpaceArchiveOp(alice, "garden", true) },
			func(wk *spacesTestWiki) bool { sp, _ := wk.Space("garden"); return sp.Archived },
			`"by":"alice","space":"garden","archived":true`},
		"a name's entries taken out": {func(_ *testing.T, wk *spacesTestWiki) error {
			h, err := wk.LockSettings()
			if err != nil {
				return err
			}
			defer h.Unlock()
			_, err = wk.rewriteSpaceMembers(h, "dana", "garden", map[string]string{"bob": ""})
			return err
		}, func(wk *spacesTestWiki) bool { wk.TakeSpacesNow(); return !sees(wk, "garden", bob) },
			`"by":"dana","space":"garden","removed":["bob"]`},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spacesOpsWiki(t)
			path := wk.StatePath(people.SpacesLogName)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o700); err != nil { // no file can be opened there, by root neither
				t.Fatal(err)
			}
			var err error
			said := plaintest.StderrOf(t, func() { err = c.change(t, wk) })
			if err != nil {
				t.Errorf("answered as failed: %v", err)
			}
			if !c.made(wk) {
				t.Error("the change isn't in effect")
			}
			if !strings.Contains(said, people.SpacesLogName+" can't be written") || !strings.Contains(said, c.line) {
				t.Errorf("the server's log says %q, want the line with %s", said, c.line)
			}
		})
	}
}
