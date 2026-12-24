package content

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// What lies in main's private/ and groups/, where Zonewiki 0.7 kept a
// user's and a group's pages at the wiki's top, is the main space's as any
// folder there, in its store and in the history (docs/spec/users.md).

// What someone else's change rewrites on every page (links re-pointed for
// a rename, a folder's move, a note appended or a group renamed; a tag or
// a list renamed in embeds) rewrites what lies in private/ or groups/ as
// any main-space page, and commits it (bob undoes his own tag's rename).
// Not a no one's page elsewhere (a link in ~/ghost/home/, of a removed
// user) for a rename or a folder's move in the main space: links follow a
// move only where someone reads.
func TestOthersWritesRewriteTheOldFoldersAsMainPages(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, ph shared.PagesHeld, cn *Content) (sha string)
	}{
		{"a rename", func(t *testing.T, ph shared.PagesHeld, cn *Content) string {
			if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/notes/shared", "main/notes/shared2", "", ""); err != nil {
				t.Fatal(err)
			}
			return storeHead(t, cn)
		}},
		{"a folder's move", func(t *testing.T, ph shared.PagesHeld, cn *Content) string {
			if _, _, _, err := cn.MoveFolderOp(ph, access.AsUser("bob"), "main/notes", "main/notes2", "", ""); err != nil {
				t.Fatal(err)
			}
			return storeHead(t, cn)
		}},
		{"a note appended", func(t *testing.T, ph shared.PagesHeld, cn *Content) string {
			note, err := cn.CreateQuicknote(ph, access.AsUser("bob"), "Idea", nil, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{"main/Private/Alice/caps.md", "main/groups/apollo/a.md", layouttest.Own("ghost", "g.md")} {
				p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
				storeByHandAt(t, cn, p, storeFile(t, cn, p)+" [[/"+note+"]]\n")
			}
			if _, _, _, err := cn.AppendQuicknote(ph, access.AsUser("bob"), note, "main/notes/shared", "Idea", "", appendYesTo(cn, access.AsUser("bob"), note, "main/notes/shared", "Idea")); err != nil {
				t.Fatal(err)
			}
			return storeHead(t, cn)
		}},
		{"a tag renamed", func(t *testing.T, ph shared.PagesHeld, cn *Content) string {
			if _, err := cn.RenameTagOp(ph, access.AsUser("bob"), "foo", "bar", false, ""); err != nil {
				t.Fatal(err)
			}
			sha := storeHead(t, cn)
			if _, err := cn.UndoChangesOp(ph, access.AsUser("bob"), versionAtMain(t, cn, sha), "", nil); err != nil {
				t.Errorf("bob can't undo his tag's rename: %v", err)
			}
			return sha
		}},
		{"a list renamed", func(t *testing.T, ph shared.PagesHeld, cn *Content) string {
			if _, err := cn.RenameListOp(ph, access.AsUser("bob"), "team", "crew", ""); err != nil {
				t.Fatal(err)
			}
			return storeHead(t, cn)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn := testContent(t, nil)
			configTake(t, cn, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", ""))
			storetest.GitOn(t, cn.Store)
			ph := sharedtest.HoldPages(t, cn)
			teamList(t, ph, cn, "bob")
			at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
			embeds := " [[notes/shared]] [[tasks: tag=foo]] [[tasks: list=team]]\n"
			left := map[string]string{
				"main/Private/Alice/caps.md": "# Caps\n\nsecretlivewords" + embeds,
				"main/groups/apollo/a.md":    "# A\n\napollowords" + embeds,
			}
			for rel, text := range left { // uncommitted on git; on the SQLite store a hand's version
				storeByHandAt(t, cn, at(rel), text)
			}
			storeByHandAt(t, cn, at(layouttest.Own("ghost", "g.md")), "# G\n\n[[/main/notes/shared]]\n") // in no store on git
			storeLand(t, cn, "bob", "Save", map[string]string{"main/notes/shared.md": "# Shared\n\n[[tasks: tag=foo]] [[tasks: list=team]]\n"})
			setup := storeHead(t, cn)
			ghost := storeFile(t, cn, at(layouttest.Own("ghost", "g.md")))
			sha := c.do(t, ph, cn)
			// Nothing of them left uncommitted on git; on the SQLite store
			// they were versions already, so only the change below says it.
			for _, f := range plaintest.Must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})) {
				if _, ok := left[f.Rel]; ok && !storetest.KeptWhole() {
					t.Errorf("left uncommitted: %s", f.Rel)
				}
			}
			// Each page there is in bob's change, and in the Changes of
			// alice, a member of the main space.
			out := strings.Join(x3Files(t, cn, sha), "\n")
			seen := map[string]bool{}
			for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 5)) {
				if string(e.Sha.ID) == setup {
					break
				}
				for _, f := range e.Files {
					seen[f] = true
				}
			}
			for rel := range left {
				if !strings.Contains(out, rel) || !seen[rel] {
					t.Errorf("%s isn't in the change (%q) or alice's Changes", rel, out)
				}
			}
			if (c.name == "a rename" || c.name == "a folder's move") && storeFile(t, cn, at(layouttest.Own("ghost", "g.md"))) != ghost {
				t.Error("a no one's page outside the main space was rewritten")
			}
		})
	}
}
