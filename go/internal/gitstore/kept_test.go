package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A text committed to be kept from a write after it (Keep) is on disk before
// Land answers: its commit, with all before it, and the branch. Where that
// fails nothing is written over the text, also by a later landing, till a
// sync tells it is there. Nothing kept, and an ordinary save: no such sync.
func TestGitstoreLandKeepsATextOnDisk(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	due := false
	st.opts.Sync, st.opts.KeptUnsynced = true, &due
	st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
	keep := func() (storage.Landed, error) {
		return st.Land(context.Background(), storage.Landing{Message: "Save a", Keep: true, Also: []string{"main/a.md"}})
	}
	byHand := func(text string) { savedNotePut(t, st, "main/a.md", text) }
	branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
	object := func(rev string) string {
		id := syncNamesGit(t, st, "rev-parse", rev)
		return "objects/" + id[:2] + "/" + id[2:]
	}
	broken := errors.New("the disk refuses")
	var fails error
	seen := syncNamesSeen(t, st, func(rel string) error {
		if rel == branch {
			return fails
		}
		return nil
	})

	byHand("# By hand\n")
	if d, err := keep(); err != nil || d.Version == "" {
		t.Fatalf("%+v, %v", d, err)
	}
	synced := seen()
	for _, want := range []string{object("HEAD"), object("HEAD^"), object("HEAD^{tree}"), object("HEAD:main/a.md"), branch, "refs/heads", "objects"} {
		if !slices.Contains(synced, want) {
			t.Errorf("%s isn't synced", want)
		}
	}
	if _, err := keep(); err != nil || slices.Contains(seen(), branch) {
		t.Errorf("nothing to keep: %v, the branch synced all the same", err)
	}

	byHand("# By hand again\n")
	fails = broken
	if _, err := keep(); !errors.Is(err, broken) {
		t.Errorf("a sync that fails: %v", err)
	}
	if _, err := syncNamesLand(st, "# Over it\n"); !errors.Is(err, broken) || errors.Is(err, storage.ErrNotCommitted) {
		t.Errorf("a write over it: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md")); string(b) != "# By hand again\n" {
		t.Errorf("the page holds %q", b)
	}
	fails = nil
	if _, err := syncNamesLand(st, "# Over it\n"); err != nil || !slices.Contains(seen(), branch) {
		t.Errorf("once the disk takes it: %v, or not synced before", err)
	}
	if _, err := syncNamesLand(st, "# Once more\n"); err != nil || slices.Contains(seen(), branch) {
		t.Errorf("an ordinary save: %v, or it synced the branch", err)
	}
}

// keptGit: a git whose commit is made and yet fails, as where there is no
// room for the index after it.
type keptGit struct {
	Git
	fails bool
}

func (g *keptGit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	r := g.Git.RunGitPaths(paths, args...)
	if g.fails && slices.Contains(args, "commit") {
		r.Code, r.Stderr = 128, "fatal: repository has been updated, but unable to write new index file"
	}
	return r
}

// A commit of a text that lay there already (the idle commit, Commit all)
// isn't synced itself, nor is the next such; the first write after it is
// what syncs them, before it places anything, or is refused. The write after
// that syncs nothing.
func TestGitstoreAWriteSyncsTheCommitOfWhatLayThere(t *testing.T) {
	for name, land := range map[string]func(st *Store, rel string) error{
		"Also alone": func(st *Store, rel string) error {
			_, err := st.Land(context.Background(), storage.Landing{Message: "Save", Also: []string{rel}})
			return err
		},
		"LandPaths": func(st *Store, rel string) error {
			_, err := LandPaths(&st.opts, st.root, storage.Landing{Message: "Save"}, []string{rel})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
			due := false
			st.opts.Sync, st.opts.KeptUnsynced = true, &due
			st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
			branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
			broken := errors.New("the disk refuses")
			fails := broken
			var held []string // what the page held at each sync of the branch
			seen := syncNamesSeen(t, st, func(rel string) error {
				if rel != branch {
					return nil
				}
				b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md"))
				held = append(held, string(b))
				return fails
			})
			if err := land(st, "main/a.md"); err != nil || due {
				t.Fatalf("nothing to commit: %v, due %v", err, due)
			}
			savedNotePut(t, st, "main/a.md", "# By hand\n")
			savedNotePut(t, st, "main/b.md", "# By hand\n")
			for _, rel := range []string{"main/a.md", "main/b.md", "main/b.md"} { // the last: nothing to commit, and still due
				if err := land(st, rel); err != nil || !due || slices.Contains(seen(), branch) {
					t.Fatalf("%s: %v, due %v, or the branch synced", rel, err, due)
				}
			}
			if _, err := syncNamesLand(st, "# Over it\n"); !errors.Is(err, broken) {
				t.Errorf("a write over it, not synced: %v", err)
			}
			fails = nil
			if _, err := syncNamesLand(st, "# Over it\n"); err != nil || due {
				t.Errorf("a write over it: %v, due %v", err, due)
			}
			if !slices.Equal(held, []string{"# By hand\n", "# By hand\n"}) {
				t.Errorf("the page at each sync of the branch: %q", held)
			}
			_ = seen()
			if _, err := syncNamesLand(st, "# Once more\n"); err != nil || slices.Contains(seen(), branch) {
				t.Errorf("the write after it: %v, or it synced the branch", err)
			}
		})
	}
}

// A commit git made and yet called failed is due as well, where the text lay
// there already: the next try finds it committed. An ordinary save's isn't.
func TestGitstoreACommitMadeButFailedIsSyncedBeforeAWrite(t *testing.T) {
	for name, c := range map[string]struct {
		l   storage.Landing
		due bool
	}{
		"kept":       {storage.Landing{Message: "Save a", Keep: true, Also: []string{"main/a.md"}}, true},
		"Also alone": {storage.Landing{Message: "Save a", Also: []string{"main/a.md"}}, true},
		"a save":     {storage.Landing{Message: "Save a", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			due, git := false, &keptGit{Git: st.opts.Git, fails: true}
			st.opts.Git, st.opts.Sync, st.opts.KeptUnsynced = git, true, &due
			st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
			branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
			seen := syncNamesSeen(t, st, nil)
			savedNotePut(t, st, "main/a.md", "# By hand\n")
			if _, err := st.Land(context.Background(), c.l); err == nil || due != c.due {
				t.Fatalf("%v, due %v", err, due)
			}
			git.fails = false
			_ = seen()
			if _, err := syncNamesLand(st, "# Over it\n"); err != nil || slices.Contains(seen(), branch) != c.due {
				t.Errorf("a write after it: %v, or the branch synced: %v", err, !c.due)
			}
		})
	}
}
