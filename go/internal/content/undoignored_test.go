package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// undoIgnoredDeleted: a wiki whose main space had rels, each holding
// "before\n", deleted by its latest commit, which it gives, and whose
// .gitignore hides them all since.
func undoIgnoredDeleted(t *testing.T, rels ...string) (*Content, string) {
	t.Helper()
	cn := importOpContent(t)
	made, gone := map[string]string{}, map[string]*string{}
	for _, rel := range rels {
		made[rel], gone[rel] = "before\n", nil
	}
	undoHistoryCommit(t, cn, "Create", made)
	sha := accesstest.Land(t, cn.Access, "alice", "Delete", gone)
	accesstest.ByHand(t, cn.Access, "main/.gitignore", plaintest.TextPtr("*.md\n*.bin\n"))
	return cn, sha
}

// An undo that would make a page or an upload again where a file lies that
// .gitignore hides (git names it nowhere, so what isn't committed doesn't
// tell of it) is refused as over uncommitted text, asked file by file and
// all at once; with the file gone, the same undo goes through.
func TestUndoOfADeleteKeepsAFileGitignoreHides(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a file on disk that .gitignore hides")
	upload := layouttest.Uploads(layouttest.Main, "x.bin")
	many := []string{"main/p.md", upload}
	for i := range pages.UndoBatch {
		many = append(many, fmt.Sprintf("main/n%02d.md", i))
	}
	for _, c := range []struct {
		name, hidden string
		rels         []string
	}{
		{"a page", "main/p.md", []string{"main/p.md"}},
		{"an upload", upload, []string{upload}},
		{"a page of many files", "main/p.md", many},
		{"an upload of many files", upload, many},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cn, sha := undoIgnoredDeleted(t, c.rels...)
			accesstest.ByHand(t, cn.Access, c.hidden, plaintest.TextPtr("hidden, in no version\n"))
			ph := sharedtest.HoldPages(t, cn)
			// Committing it first, as for other text in no version, is no way out.
			if err := undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{sha}, c.rels...); err == nil || !strings.Contains(err.Error(), "git ignores") || strings.Contains(err.Error(), "commit") {
				t.Errorf("refused with %v; want that git ignores the file", err)
			}
			undoLandHolds(t, cn, "hidden, in no version\n", c.hidden)

			accesstest.ByHand(t, cn.Access, c.hidden, nil)
			if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil); err != nil {
				t.Fatal(err)
			}
			undoLandHolds(t, cn, "before\n", c.rels...)
		})
	}
}

// The undo of an undo asks the same: the undo of a page's making deleted
// it, and undoing that would write over the hidden file there since.
func TestUndoOfAnUndoKeepsAFileGitignoreHides(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a file on disk that .gitignore hides")
	cn := importOpContent(t)
	made := undoHistoryCommit(t, cn, "Create", map[string]string{"main/p.md": "before\n"})
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, made), "", nil); err != nil {
		t.Fatal(err)
	}
	accesstest.ByHand(t, cn.Access, "main/.gitignore", plaintest.TextPtr("*.md\n"))
	accesstest.ByHand(t, cn.Access, "main/p.md", plaintest.TextPtr("hidden, in no version\n"))
	undoHistoryRefused(t, ph, cn, refusal.RefusedConflict, []string{accesstest.HeadSHA(t, cn.Access)}, "main/p.md")
	undoLandHolds(t, cn, "hidden, in no version\n", "main/p.md")
}

// A page's or upload's making and its deletion undone together would take
// away the hidden file there since: refused, the file stays.
func TestUndoOfAMakingAndItsDeleteKeepsAFileGitignoreHides(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a file on disk that .gitignore hides")
	for _, rel := range []string{"main/p.md", layouttest.Uploads(layouttest.Main, "x.bin")} {
		t.Run(rel, func(t *testing.T) {
			t.Parallel()
			cn := importOpContent(t)
			made := undoHistoryCommit(t, cn, "Create", map[string]string{rel: "before\n"})
			gone := accesstest.Land(t, cn.Access, "alice", "Delete", map[string]*string{rel: nil})
			accesstest.ByHand(t, cn.Access, "main/.gitignore", plaintest.TextPtr("*.md\n*.bin\n"))
			accesstest.ByHand(t, cn.Access, rel, plaintest.TextPtr("hidden, in no version\n"))
			undoHistoryRefused(t, sharedtest.HoldPages(t, cn), cn, refusal.RefusedConflict, []string{made, gone}, rel)
			undoLandHolds(t, cn, "hidden, in no version\n", rel)
		})
	}
}

// What lies at the place and can't be looked at (a link, a folder) refuses
// the undo and stays: never taken for nothing there.
func TestUndoOfADeleteRefusesWhatItCantLookAt(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a link and a folder on disk that .gitignore hides")
	for _, rel := range []string{"main/p.md", layouttest.Uploads(layouttest.Main, "x.bin")} {
		for what, put := range map[string]func(at string) error{
			"a link":   func(at string) error { return os.Symlink("elsewhere", at) },
			"a folder": func(at string) error { return os.Mkdir(at, 0o777) },
		} {
			t.Run(rel+" "+what, func(t *testing.T) {
				t.Parallel()
				cn, sha := undoIgnoredDeleted(t, rel)
				at := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(at), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := put(at); err != nil {
					t.Fatal(err)
				}
				was := plaintest.Must(os.Lstat(at))
				undoHistoryRefused(t, sharedtest.HoldPages(t, cn), cn, 0, []string{sha}, rel)
				if now, err := os.Lstat(at); err != nil || now.Mode() != was.Mode() {
					t.Errorf("%s: %v, %v; was %v", what, now, err, was.Mode())
				}
			})
		}
	}
}

// An undo over a page git was told not to look at, which git status names
// nowhere, is refused where it holds text no version has, naming the page to
// who sees it; the undo's other page stays too.
func TestUndoKeepsWhatAMarkedPageHolds(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a mark in git's index")
	for _, mark := range []string{"--assume-unchanged", "--skip-worktree"} {
		cn := importOpContent(t)
		undoHistoryCommit(t, cn, "Create", map[string]string{"main/o.md": "before\n", "main/p.md": "before\n"})
		sha := undoHistoryCommit(t, cn, "Change", map[string]string{"main/o.md": "after\n", "main/p.md": "after\n"})
		if r := storetest.GitIn(t, cn.Store, "main", "update-index", mark, "p.md"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		accesstest.ByHand(t, cn.Access, "main/p.md", plaintest.TextPtr("in no version\n"))
		_, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil)
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "git was told not to look at “main/p.md”") {
			t.Errorf("%s: %v, want a refusal that names the page", mark, err)
		}
		undoLandHolds(t, cn, "in no version\n", "main/p.md")
		undoLandHolds(t, cn, "after\n", "main/o.md")
	}
}
