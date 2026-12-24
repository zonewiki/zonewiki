package gitstore

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A file gone from the disk and from git's index but not from the newest
// version, as a power cut leaves a deletion whose commit it took, is
// committed as deleted: a file, a folder, beside a file there and one git
// never had. On a branch without a commit there is none.
func TestGitstoreCommitsALostDeletion(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "a\n", "main/f/b.md": "b\n", "main/f/c.md": "c\n", "main/d.md": "d\n"})
	land := func(rels ...string) (storage.Landed, error) {
		return st.Land(context.Background(), storage.Landing{Message: "Again", Also: rels})
	}
	gone := func(rel string) {
		if err := os.RemoveAll(filepath.Join(st.root, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
		syncNamesGit(t, st, "rm", "-rq", "--cached", rel)
	}
	gone("main/a.md")
	if _, err := land("main/a.md"); err != nil {
		t.Fatal(err)
	}
	if got := syncNamesGit(t, st, "show", "--format=%s", "--name-status", "--no-renames", "HEAD"); got != "Again\n\nD\tmain/a.md" {
		t.Errorf("a file: %q", got)
	}
	gone("main/f")
	savedNotePut(t, st, "main/d.md", "more\n")
	if _, err := land("main/f", "main/d.md", "main/never.md"); err != nil {
		t.Fatal(err)
	}
	if got := syncNamesGit(t, st, "show", "--format=%s", "--name-status", "--no-renames", "HEAD"); got != "Again\n\nM\tmain/d.md\nD\tmain/f/b.md\nD\tmain/f/c.md" {
		t.Errorf("a folder and more: %q", got)
	}
	if got := syncNamesGit(t, st, "status", "--porcelain"); got != "" {
		t.Errorf("left: %q", got)
	}
	syncNamesGit(t, st, "checkout", "-q", "--orphan", "new")
	syncNamesGit(t, st, "rm", "-rqf", "--cached", ".")
	if d, err := land("main/a.md"); err != nil || d.Version != "" {
		t.Errorf("without a commit: %+v, %v", d, err)
	}
}
