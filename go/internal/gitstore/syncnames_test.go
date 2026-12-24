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
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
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

// A synced save has its commit's names on disk before it is done: the
// folder of each new object, then, after all of them, the branch's folder
// and those above it, up to .git: also a branch with slashes in its name,
// one whose refs git packed (its folder made anew), and a detached HEAD,
// which .git itself holds. Before the commit only the saved note is synced
// (its own tests say how). Not synced, nothing in .git is.
func TestGitstoreLandSyncsTheCommitsNames(t *testing.T) {
	for _, c := range []struct {
		name string
		git  [][]string
		refs []string
	}{
		{"a branch", [][]string{{"checkout", "-q", "-B", "master"}}, []string{".", "refs", "refs/heads"}},
		{"slashes", [][]string{{"checkout", "-q", "-b", "team/notes/x"}}, []string{".", "refs", "refs/heads", "refs/heads/team", "refs/heads/team/notes"}},
		{"packed refs", [][]string{{"checkout", "-q", "-b", "team/y"}, {"pack-refs", "--all"}}, []string{".", "refs", "refs/heads", "refs/heads/team"}},
		{"detached", [][]string{{"checkout", "-q", "--detach"}}, []string{"."}},
		{"unsynced", nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			for _, args := range c.git {
				syncNamesGit(t, st, args...)
			}
			st.opts.Sync = c.refs != nil
			if _, err := syncNamesLand(st, "# The note made\n"); err != nil {
				t.Fatal(err)
			}
			before, _ := bulkPackObjects(t, st)
			head := syncNamesGit(t, st, "rev-parse", "HEAD")
			seen := syncNamesSeen(t, st, func(rel string) error {
				if r := st.opts.Git.RunGit("rev-parse", "HEAD"); strings.TrimSpace(r.Stdout) == head && rel != savedNoteName {
					return errors.New("synced before the commit")
				}
				return nil
			})
			d, err := syncNamesLand(st, "# B\n")
			if err != nil || d.Version == "" {
				t.Fatalf("%+v, %v", d, err)
			}
			got := seen()
			if c.refs == nil {
				if len(got) != 0 {
					t.Errorf("synced %q", got)
				}
				return
			}
			got = slices.DeleteFunc(got, func(rel string) bool { return rel == savedNoteName })
			split := slices.IndexFunc(got, func(rel string) bool { return rel == "." || strings.HasPrefix(rel, "refs") })
			if split < 0 {
				t.Fatalf("no folder of the branch synced: %q", got)
			}
			objects, refs := got[:split], slices.Sorted(slices.Values(got[split:]))
			if !slices.Equal(refs, c.refs) {
				t.Errorf("synced %q for the branch, want %q", refs, c.refs)
			}
			after, _ := bulkPackObjects(t, st)
			for _, o := range after {
				rel, _ := filepath.Rel(filepath.Join(st.root, ".git"), filepath.Dir(o))
				if !slices.Contains(before, o) && !slices.Contains(objects, filepath.ToSlash(rel)) {
					t.Errorf("%s has a new object and isn't synced before the branch: %q", rel, got)
				}
			}
			if !slices.Contains(objects, "objects") || !slices.Contains(objects, "objects/pack") {
				t.Errorf("synced %q, want objects and its packs' folder too", objects)
			}
		})
	}
}

// A sync that fails after git's commit, of an object's folder or of the
// branch's: the commit stands, the hook told of it, no draft left, and the
// error says that it is made but not surely on disk, never "done". The
// same save again makes no second commit, and is done only once the sync
// works.
func TestGitstoreCommitUnsyncedIsNotDone(t *testing.T) {
	for _, at := range []string{"objects", "refs/heads"} {
		t.Run(at, func(t *testing.T) {
			var told []storage.Landed
			st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) { told = append(told, d) }},
				map[string]string{"main/a.md": "# A\n"})
			st.opts.Sync = true
			broken := errors.New("the disk refuses")
			fails := broken
			seen := syncNamesSeen(t, st, func(rel string) error {
				if rel == at {
					return fails
				}
				return nil
			})
			for try := range 2 {
				d, err := syncNamesLand(st, "# B\n")
				if !errors.Is(err, broken) || !errors.Is(err, storage.ErrCommitUnsynced) || !errors.Is(err, storage.ErrNotCommitted) ||
					!pagefiles.WrittenAnyway(err) || d.Version != "" || !slices.Equal(d.Written, []string{"main/a.md"}) {
					t.Errorf("try %d: %+v, %v", try, d, err)
				}
			}
			if at == "objects" && slices.Contains(seen(), "refs/heads") {
				t.Error("the branch's name synced though the objects' aren't")
			}
			head := syncNamesGit(t, st, "rev-parse", "HEAD")
			if n := syncNamesGit(t, st, "rev-list", "--count", "HEAD"); n != "2" {
				t.Errorf("%s commits, want the first and the save's one", n)
			}
			if len(told) != 1 || string(told[0].Version) != head || !slices.Equal(told[0].Changed, []string{"main/a.md"}) {
				t.Errorf("the hook was told %+v, want the commit %s once", told, head)
			}
			if w := gitstoreDraftWriter(drafts, st.root, "main/a.md"); w != "" {
				t.Errorf("a draft of %q is left", w)
			}
			if b, err := os.ReadFile(filepath.Join(st.root, "main", "a.md")); err != nil || string(b) != "# B\n" {
				t.Errorf("the page: %q, %v", b, err)
			}
			fails = nil
			seen()
			if _, err := syncNamesLand(st, "# B\n"); err != nil || !slices.Contains(seen(), "refs/heads") {
				t.Errorf("the save again, the disk well: %v", err)
			}
			if n := syncNamesGit(t, st, "rev-list", "--count", "HEAD"); n != "2" {
				t.Errorf("%s commits after the save again", n)
			}
		})
	}
}

// Git that can't say where HEAD is leaves the branch's folder unknown: not
// done, not taken for a detached HEAD.
func TestGitstoreCommitWhoseBranchIsUnknownIsNotDone(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	st.opts.Sync = true
	syncNamesSeen(t, st, nil)
	o := st.opts
	o.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if args[0] == "symbolic-ref" {
			return gitrepo.Result{Code: 128, Stderr: "can't tell"}
		}
		return r
	}}
	if _, err := syncNamesLand(st.With(o), "# B\n"); !errors.Is(err, storage.ErrCommitUnsynced) {
		t.Errorf("%v", err)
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

// Folders of objects/ that a git gc beside the save empties and takes away
// are no failure of it: the save is done.
func TestGitstoreLandWhileObjectsFoldersVanish(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	st.opts.Sync = true
	objects := filepath.Join(st.root, ".git", "objects")
	for i := range 256 {
		if err := os.MkdirAll(filepath.Join(objects, fmt.Sprintf("%02x", i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var once sync.Once
	syncNamesSeen(t, st, func(string) error {
		once.Do(func() {
			for i := range 256 {
				_ = os.Remove(filepath.Join(objects, fmt.Sprintf("%02x", i))) // the empty ones
			}
		})
		return nil
	})
	if d, err := syncNamesLand(st, "# B\n"); err != nil || d.Version == "" {
		t.Errorf("%+v, %v", d, err)
	}
}

// A deletion whose commit is made and not synced is not done when it is
// landed again, though git has nothing of the file any more: it is synced
// then.
func TestGitstoreDeletionLandedAgainIsSynced(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	st.opts.Sync = true
	broken := errors.New("the disk refuses")
	fails := broken
	syncNamesSeen(t, st, func(rel string) error {
		if rel == "refs/heads" {
			return fails
		}
		return nil
	})
	if err := os.Remove(filepath.Join(st.root, "main", "a.md")); err != nil {
		t.Fatal(err)
	}
	again := func() error {
		_, err := LandPaths(&st.opts, st.root, storage.Landing{User: "alice", Message: "Delete a"}, []string{"main/a.md"})
		return err
	}
	for try := range 2 {
		if err := again(); !errors.Is(err, broken) || !errors.Is(err, storage.ErrCommitUnsynced) {
			t.Errorf("try %d: %v", try, err)
		}
	}
	fails = nil
	if err := again(); err != nil {
		t.Errorf("the disk well: %v", err)
	}
	if n := syncNamesGit(t, st, "rev-list", "--count", "HEAD"); n != "2" {
		t.Errorf("%s commits, want the first and the deletion's one", n)
	}
}

// objects/ that can't be looked at (here for a link to itself, which root
// can't pass either) is an error, never "nothing to sync".
func TestSyncCommittedFailsWhereObjectsCantBeLookedAt(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	root := t.TempDir()
	loop := filepath.Join(root, ".git")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if err := SyncCommitted(st.opts.Git, root); err == nil {
		t.Error("taken for nothing to sync")
	}
}
