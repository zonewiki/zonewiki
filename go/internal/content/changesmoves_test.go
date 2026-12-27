package content

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// changesMovesSaid: what alice's Changes of say, the folders not for
// sharing, one commit a line.
func changesMovesSaid(cn *Content, of history.ChangesOf, folders ...string) string {
	s := *cn.Settings()
	s.NoshareFolder, s.NoshareTags = folders, nil
	cn.Current.Store(&s)
	var said []string
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), of, 50)) {
		said = append(said, e.Msg)
	}
	return strings.Join(said, "\n")
}

// changesMovesWiki: alice moved a page of dev/secret/ into main, one of
// main into dev/secret/, one of dev's others and the folder dev/f into
// main; main/notes/l links to the pages that came in.
func changesMovesWiki(t *testing.T) *Content {
	t.Helper()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\ngroups = dev\n")
	storetest.GitOn(t, cn.Store)
	accesstest.Land(t, cn.Access, "alice", "Fill dev", map[string]string{"dev/secret/in.md": "# Inwards\n", "dev/open.md": "# Openly\n", "dev/f/a.md": "# A\n"})
	accesstest.Land(t, cn.Access, "alice", "Fill main", map[string]string{"main/out.md": "# Outwards\n", "main/notes/l.md": "# Links\n\n[[/dev/secret/in]] [[/dev/open]]\n"})
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	for _, m := range [][2]string{{"dev/secret/in", "main/in"}, {"main/out", "dev/secret/out"}, {"dev/open", "main/open"}} {
		if _, _, err := cn.RenamePageOp(ph, alice, m[0], m[1], "", yesTo(cn, alice, m[0], m[1])); err != nil {
			t.Fatalf("move %s: %v", m[0], err)
		}
	}
	if _, _, _, err := cn.MoveFolderOp(ph, alice, "dev/f", "main/f", "", folderYes(cn, alice, "dev/f", "main/f")); err != nil {
		t.Fatalf("move dev/f: %v", err)
	}
	return cn
}

// Changes in sharing mode leaves out a move between spaces from or to a
// folder not for sharing, whether it is one commit (SQLite) or one in each
// space's repository (git); a move whose sides are both for sharing stays.
// So does Changes of a folder alone where the move changed a link.
func TestChangesLeaveOutAMoveWithAHiddenSideOnSQLiteToo(t *testing.T) {
	cn := changesMovesWiki(t)
	for _, c := range []struct {
		sharing bool
		folder  string
		hides   bool
	}{{false, "dev/secret/", false}, {true, "dev/other/", false}, {true, "dev/secret/", true}} {
		said := changesMovesSaid(cn, history.ChangesOf{Sharing: c.sharing}, c.folder)
		for _, page := range []string{"main/in", "main/out"} {
			if told := strings.Contains(said, page); told == c.hides {
				t.Errorf("sharing %v, %s hidden: %s told %v:\n%s", c.sharing, c.folder, page, told, said)
			}
		}
		if !strings.Contains(said, "main/open") || !strings.Contains(said, "dev/open") {
			t.Errorf("sharing %v, %s hidden: the open move isn't told:\n%s", c.sharing, c.folder, said)
		}
		said = changesMovesSaid(cn, history.ChangesOf{Sharing: c.sharing, Under: "main/notes"}, c.folder)
		rows := 3 // the two moves in, which changed main/notes/l, and its first text
		if c.hides {
			rows = 2
		}
		if strings.Count(said, "\n")+1 != rows || strings.Contains(said, "dev/secret/in") == c.hides || !strings.Contains(said, "dev/open") {
			t.Errorf("sharing %v, %s hidden, main/notes alone:\n%s", c.sharing, c.folder, said)
		}
	}
}

// Where the pairings of the moves are gone (git), can't be read or name
// another page, Changes in sharing mode leaves out each part that made a
// page, a folder's too: where it came from isn't known. A commit by hand in
// such words that made no page stays.
func TestChangesLeaveOutAMoveInWithoutItsPairing(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("a wiki kept in one store pairs no move")
	}
	for name, spoil := range map[string]func(path string) error{
		"missing":        os.Remove,
		"corrupt":        func(path string) error { return os.WriteFile(path, []byte(`{"id":`), 0o600) },
		"another page's": changesMovesOtherPairs,
	} {
		t.Run(name, func(t *testing.T) {
			cn := changesMovesWiki(t)
			for _, path := range plaintest.Must(filepath.Glob(cn.StatePath("moves", "*.json"))) {
				if err := spoil(path); err != nil {
					t.Fatal(err)
				}
			}
			if said := changesMovesSaid(cn, history.ChangesOf{}); strings.Count(said, "in from another space") != 4 {
				t.Errorf("without sharing mode:\n%s", said)
			}
			if said := changesMovesSaid(cn, history.ChangesOf{Sharing: true}); strings.Contains(said, "in from another space") || !strings.Contains(said, "Fill dev") {
				t.Errorf("in sharing mode:\n%s", said)
			}
			accesstest.Land(t, cn.Access, "alice", commitwords.FolderMovedHere.Words("main/edited"), map[string]string{"main/notes/l.md": "# Links\n"})
			accesstest.Land(t, cn.Access, "alice", commitwords.FolderMovedHere.Words("main/uploads"), map[string]string{"main/_assets/p.png": "png"})
			said := changesMovesSaid(cn, history.ChangesOf{Sharing: true})
			for _, folder := range []string{"main/edited", "main/uploads"} {
				if !strings.Contains(said, folder) {
					t.Errorf("in sharing mode the commit by hand of %s isn't told:\n%s", folder, said)
				}
			}
		})
	}
}

// changesMovesOtherPairs: the pairing file at path made to name another
// page's move, the rest kept.
func changesMovesOtherPairs(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var p store.MovePairing
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	p.Pairs = [][2]string{{"dev/other.md", "main/other.md"}}
	return os.WriteFile(path, plaintest.Must(json.Marshal(p)), 0o600)
}

// A later commit that carries the id of a move from a folder not for
// sharing and edits the page it made is no part of it, though the pairing
// names no version of main's: Changes in sharing mode lists it.
func TestChangesListALaterCommitWithAHiddenMovesID(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("a wiki kept in one store pairs no move")
	}
	cn := changesMovesWiki(t)
	var id string
	for _, path := range plaintest.Must(filepath.Glob(cn.StatePath("moves", "*.json"))) {
		b := plaintest.Must(os.ReadFile(path))
		if !strings.Contains(string(b), `"main/in.md"`) {
			continue
		}
		id = strings.TrimSuffix(filepath.Base(path), ".json")
		var p store.MovePairing
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		p.To.Version = ""
		if err := os.WriteFile(path, plaintest.Must(json.Marshal(p)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	accesstest.Land(t, cn.Access, "alice", "Say more\n\nZone-Move: "+id, map[string]string{"main/in.md": "# Inwards\n\nmore\n"})
	if said := changesMovesSaid(cn, history.ChangesOf{Sharing: true}, "dev/secret/"); !strings.Contains(said, "Say more") || strings.Contains(said, "main/in") {
		t.Errorf("in sharing mode:\n%s", said)
	}
}
