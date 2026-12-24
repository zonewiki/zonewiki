package gitstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// syncNamesSeen swaps atomicfile.SyncFile till the test ends: what is
// synced under st's .git, in the order it began, as paths in it, each
// answered with fails(rel) (nil: nothing fails). Not for a parallel test.
func syncNamesSeen(t *testing.T, st *Store, fails func(rel string) error) func() []string {
	var mu sync.Mutex
	var seen []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		rel, err := filepath.Rel(filepath.Join(st.root, ".git"), f.Name())
		if err != nil || strings.HasPrefix(rel, "..") {
			return nil
		}
		mu.Lock()
		seen = append(seen, filepath.ToSlash(rel))
		mu.Unlock()
		if fails == nil {
			return nil
		}
		return fails(filepath.ToSlash(rel))
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := seen
		seen = nil
		return got
	}
}

// syncNamesLand: main/a.md saved with text by alice.
func syncNamesLand(st *Store, text string) (storage.Landed, error) {
	return st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save a",
		Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text(text)}}})
}

// syncNamesGit: git args in st's repository, what it says.
func syncNamesGit(t *testing.T, st *Store, args ...string) string {
	t.Helper()
	r := st.opts.Git.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %s: %s", strings.Join(args, " "), r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// Of .git a synced save syncs the saved note and its folder, before the
// commit, and nothing else, of one page or of many: what a power cut takes
// of git's own files a start mends. Not synced, nothing in .git is.
func TestGitstoreLandSyncsNothingOfGits(t *testing.T) {
	for _, on := range []bool{true, false} {
		st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
		st.opts.Sync = on
		var want []string
		if on {
			want = []string{".", savedNoteName}
		}
		for try, n := range []int{1, 1, 40} {
			writes := make([]storage.Write, n)
			for i := range writes {
				writes[i] = storage.Write{Rel: fmt.Sprintf("many/p%d-%d.md", n, i), Text: storagetest.Text(fmt.Sprintf("# %d of %d\n", i, try))}
			}
			seen := syncNamesSeen(t, st, nil)
			if d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: writes}); err != nil || d.Version == "" {
				t.Fatalf("%+v, %v", d, err)
			}
			if got := slices.Sorted(slices.Values(seen())); !slices.Equal(got, want) {
				t.Errorf("sync %v, %d pages: synced %q, want %q", on, n, got, want)
			}
		}
	}
}

// A text in place already (Also, LandPaths: a file changed by hand, say)
// is on disk before it is committed, as git's copy of it isn't synced; one
// that can't be is not committed, its writer's draft.
func TestGitstoreLandSyncsATextInPlace(t *testing.T) {
	for name, land := range map[string]func(st *Store) (storage.Landed, error){
		"Also": func(st *Store) (storage.Landed, error) {
			return st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save a", Also: []string{"main/a.md"}})
		},
		"LandPaths": func(st *Store) (storage.Landed, error) {
			return LandPaths(&st.opts, st.root, storage.Landing{User: "alice", Message: "Save a"}, []string{"main/a.md"})
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			st.opts.Sync = true
			page := filepath.Join(st.root, "main", "a.md")
			savedNotePut(t, st, "main/a.md", "# By hand\n")
			head, broken := syncNamesGit(t, st, "rev-parse", "HEAD"), errors.New("the disk refuses")
			fails, synced := broken, false
			was := atomicfile.SyncFile
			t.Cleanup(func() { atomicfile.SyncFile = was })
			atomicfile.SyncFile = func(f *os.File) error {
				if f.Name() != page {
					return nil
				}
				synced = headID(filepath.Join(st.root, ".git")) == head
				return fails
			}
			if d, err := land(st); !errors.Is(err, broken) || strings.Contains(err.Error(), "folder") || d.Version != "" || syncNamesGit(t, st, "rev-parse", "HEAD") != head || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "alice" {
				t.Errorf("not synced: %+v, %v", d, err)
			}
			fails, synced = nil, false
			if d, err := land(st); err != nil || d.Version == "" || !synced {
				t.Errorf("%+v, %v, synced before the commit %v", d, err, synced)
			}
		})
	}
}

// An auto-save's text is on disk under its name when Land answers: its
// folder and those above it are synced once it is in place, nothing of .git.
func TestGitstoreDraftSyncsItsFolder(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	st.opts.Sync = true
	var mu sync.Mutex
	folders := map[string]string{} // synced -> what the page held then
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	atomicfile.SyncFile = func(f *os.File) error {
		if info, err := f.Stat(); err != nil || !info.IsDir() {
			return err
		}
		b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md"))
		rel, err := filepath.Rel(st.root, f.Name())
		mu.Lock()
		defer mu.Unlock()
		folders[rel] = string(b)
		return err
	}
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# B\n")}}}); err != nil {
		t.Fatal(err)
	}
	if len(folders) != 2 || folders["main"] != "# B\n" || folders["."] != "# B\n" {
		t.Errorf("synced %q", folders)
	}
}

// A repository whose .git is a file naming it elsewhere (a linked
// worktree, --separate-git-dir) lands as before: nothing of it is synced
// by Zonewiki, and nothing fails.
func TestGitstoreLandWithAGitFileStillLands(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	st.opts.Sync = true
	syncNamesGit(t, st, "init", "-q", "--separate-git-dir", filepath.Join(t.TempDir(), "elsewhere"))
	seen := syncNamesSeen(t, st, nil)
	if d, err := syncNamesLand(st, "# B\n"); err != nil || d.Version == "" || len(seen()) != 0 {
		t.Errorf("%+v, %v", d, err)
	}
}
