package content

import (
	"os"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// changesMovesSaid: what alice's Changes say, the folders not for sharing,
// in sharing mode or not, one commit a line.
func changesMovesSaid(cn *Content, sharing bool, folders ...string) string {
	s := *cn.Settings()
	s.NoshareFolder, s.NoshareTags = folders, nil
	cn.Current.Store(&s)
	var said []string
	for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{Sharing: sharing}, 50)) {
		said = append(said, e.Msg)
	}
	return strings.Join(said, "\n")
}

// changesMovesWiki: alice moved a page of dev/secret/ into main, one of
// main into dev/secret/ and one of dev's others into main.
func changesMovesWiki(t *testing.T) *Content {
	t.Helper()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\ngroups = dev\n")
	storetest.GitOn(t, cn.Store)
	storeLand(t, cn, "alice", "Fill dev", map[string]string{"dev/secret/in.md": "# Inwards\n", "dev/open.md": "# Openly\n"})
	storeLand(t, cn, "alice", "Fill main", map[string]string{"main/out.md": "# Outwards\n"})
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	for _, m := range [][2]string{{"dev/secret/in", "main/in"}, {"main/out", "dev/secret/out"}, {"dev/open", "main/open"}} {
		if _, _, err := cn.RenamePageOp(ph, alice, m[0], m[1], "", yesTo(cn, alice, m[0], m[1])); err != nil {
			t.Fatalf("move %s: %v", m[0], err)
		}
	}
	return cn
}

// Changes in sharing mode leaves out a move between spaces from or to a
// folder not for sharing, whether it is one commit (SQLite) or one in each
// space's repository (git); a move whose sides are both for sharing stays.
func TestChangesLeaveOutAMoveWithAHiddenSideOnSQLiteToo(t *testing.T) {
	cn := changesMovesWiki(t)
	for _, c := range []struct {
		sharing bool
		folder  string
		hides   bool
	}{{false, "dev/secret/", false}, {true, "dev/other/", false}, {true, "dev/secret/", true}} {
		said := changesMovesSaid(cn, c.sharing, c.folder)
		for _, page := range []string{"main/in", "main/out"} {
			if told := strings.Contains(said, page); told == c.hides {
				t.Errorf("sharing %v, %s hidden: %s told %v:\n%s", c.sharing, c.folder, page, told, said)
			}
		}
		if !strings.Contains(said, "main/open") || !strings.Contains(said, "dev/open") {
			t.Errorf("sharing %v, %s hidden: the open move isn't told:\n%s", c.sharing, c.folder, said)
		}
	}
}

// Where the pairings of the moves are gone (git), Changes in sharing mode
// leaves out each part that made a page: where it came from isn't known.
func TestChangesLeaveOutAMoveInWithoutItsPairing(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("a wiki kept in one store pairs no move")
	}
	cn := changesMovesWiki(t)
	if err := os.RemoveAll(cn.StatePath("moves")); err != nil {
		t.Fatal(err)
	}
	if said := changesMovesSaid(cn, false); strings.Count(said, "in from another space") != 3 {
		t.Errorf("without sharing mode:\n%s", said)
	}
	if said := changesMovesSaid(cn, true); strings.Contains(said, "in from another space") || !strings.Contains(said, "Fill dev") {
		t.Errorf("in sharing mode:\n%s", said)
	}
}
