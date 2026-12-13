package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
)

// What lies in private/ and groups/ at the top, where Zonewiki 0.7 kept a
// user's and a group's pages, is the main space's as any folder there, on
// disk and in the history (docs/spec/users.md).

// What someone else's change rewrites on every page (links re-pointed for
// a rename, a folder's move, a note appended or a group renamed; a tag or
// a list renamed in embeds) rewrites what lies in private/ or groups/ as
// any main-space page, and commits it (bob undoes his own tag's rename).
// Not a no one's page elsewhere (a link in spaces/~/ghost/, of a removed
// user) for a rename or a folder's move in the main space: links follow a
// move only where someone reads.
func TestOthersWritesRewriteTheOldFoldersAsMainPages(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, cn *Content) (sha string)
	}{
		{"a rename", func(t *testing.T, cn *Content) string {
			if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "notes/shared", "notes/shared2", "", ""); err != nil {
				t.Fatal(err)
			}
			return headSHA(t, cn)
		}},
		{"a folder's move", func(t *testing.T, cn *Content) string {
			if _, _, _, err := cn.MoveFolderOp(access.AsUser("bob"), "notes", "notes2", "", ""); err != nil {
				t.Fatal(err)
			}
			return headSHA(t, cn)
		}},
		{"a note appended", func(t *testing.T, cn *Content) string {
			note, err := cn.CreateQuicknote(access.AsUser("bob"), "Idea", nil, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{"Private/Alice/caps.md", "groups/apollo/a.md", "spaces/~/ghost/g.md"} {
				p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
				text := fileText(t, p)
				if err := os.WriteFile(p, []byte(text+" [["+note+"]]\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, _, err := cn.AppendQuicknote(access.AsUser("bob"), note, "notes/shared", "Idea", ""); err != nil {
				t.Fatal(err)
			}
			return headSHA(t, cn)
		}},
		{"a tag renamed", func(t *testing.T, cn *Content) string {
			if _, err := cn.RenameTagOp(access.AsUser("bob"), "foo", "bar", false, ""); err != nil {
				t.Fatal(err)
			}
			sha := headSHA(t, cn)
			if _, err := cn.UndoChangesOp(access.AsUser("bob"), []string{sha}, "", nil); err != nil {
				t.Errorf("bob can't undo his tag's rename: %v", err)
			}
			return sha
		}},
		{"a list renamed", func(t *testing.T, cn *Content) string {
			if _, err := cn.RenameListOp(access.AsUser("bob"), "team", "crew", ""); err != nil {
				t.Fatal(err)
			}
			return headSHA(t, cn)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn := oldLayout(t)
			teamList(t, cn, "bob")
			at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
			embeds := " [[notes/shared]] [[tasks: tag=foo]] [[tasks: list=team]]\n"
			left := map[string]string{
				"Private/Alice/caps.md": "# Caps\n\nsecretlivewords" + embeds,
				"groups/apollo/a.md":    "# A\n\napollowords" + embeds,
			}
			for rel, text := range left {
				if err := os.WriteFile(at(rel), []byte(text), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			writeTestPage(t, cn, "spaces/~/ghost/g.md")
			if err := os.WriteFile(at("spaces/~/ghost/g.md"), []byte("# G\n\n[[notes/shared]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at("notes/shared.md"), []byte("# Shared\n\n[[tasks: tag=foo]] [[tasks: list=team]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := cn.GitCommit("bob", "Save", at("notes/shared.md"), at("spaces/~/ghost/g.md")); err != nil {
				t.Fatal(err)
			}
			setup := headSHA(t, cn)
			ghost := fileText(t, at("spaces/~/ghost/g.md"))
			sha := c.do(t, cn)
			for _, f := range must(cn.UncommittedFiles()) {
				if _, ok := left[f.Filepath]; ok {
					t.Errorf("left uncommitted: %s", f.Filepath)
				}
			}
			// Each page there is in bob's change, and in the Changes of
			// alice, a member of the main space.
			out := cn.RunGit("show", "--name-only", "--format=", sha).Stdout
			seen := map[string]bool{}
			for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 5)) {
				if e.Sha == setup {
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
			if (c.name == "a rename" || c.name == "a folder's move") && fileText(t, at("spaces/~/ghost/g.md")) != ghost {
				t.Error("a no one's page outside the main space was rewritten")
			}
		})
	}
}
