package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// disturbedHand: a person's edits, by the page's path, each failing the test.
type disturbedHand struct{ t *testing.T }

func (h disturbedHand) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

// replaces: a new file with the edit renamed over path, as an editor does.
func (h disturbedHand) replaces(path string) {
	h.must(os.WriteFile(path+".hand", []byte("# Hand!\n"), 0o644))
	h.must(os.Rename(path+".hand", path))
}

// keepsTimes: the edit written into the file at path, as long as what it
// held, its mtime put back: only its ctime tells.
func (h disturbedHand) keepsTimes(path string) {
	st, err := os.Lstat(path)
	h.must(err)
	time.Sleep(20 * time.Millisecond) // past a coarse clock's tick
	h.must(os.WriteFile(path, []byte("# Hand!\n"), 0o644))
	h.must(os.Chtimes(path, st.ModTime(), st.ModTime()))
}

// loops: path's folder set aside, a link to itself in its place: path can't
// be looked at.
func (h disturbedHand) loops(path string) {
	dir := filepath.Dir(path)
	h.must(os.Rename(dir, dir+".was"))
	h.must(os.Symlink(filepath.Base(dir), dir))
}

// An edit by hand of a file a landing placed or took away, made before its
// commit, refuses it (storage.ErrPutBack), and may still be in git's index or
// in a commit git calls failed: a sync is due, also where the file can't be looked at. A
// landing nobody disturbed owes nothing, or every save would cost a sync.
func TestGitstoreALandingDisturbedByHandIsDue(t *testing.T) {
	text := storagetest.Text("# Saved\n")
	save := []storage.Write{{Rel: "main/a.md", Text: text}}
	remove := []storage.Write{{Rel: "main/a.md"}}
	move := []storage.Write{{Rel: "main/c.md", From: "main/a.md"}}
	moveText := []storage.Write{{Rel: "main/c.md", From: "main/a.md", Text: text}}
	rounds := []storage.Write{{Rel: "main/a.md", Text: text, Durable: true}, {Rel: "main/c.md", From: "main/a.md"}}
	two := []storage.Write{{Rel: "main/a.md", Text: text}, {Rel: "main/b.md", Text: text}}
	const placing = "main/b.md" // the edit comes as this write is placed, not before the commit
	for name, c := range map[string]struct {
		writes []storage.Write
		hand   func(h disturbedHand, path string) // nil: nobody's
		rel    string                             // whose file
		during string                             // placing, or "": before the commit
		fails  bool                               // git calls the commit failed
	}{
		"a save":                           {writes: save},
		"a new page":                       {writes: []storage.Write{{Rel: "main/new/d.md", Text: text}}},
		"a delete":                         {writes: remove},
		"a move":                           {writes: move},
		"a move with a text":               {writes: moveText},
		"written, then moved":              {writes: rounds},
		"two saves":                        {writes: two},
		"a save called failed":             {writes: save, fails: true},
		"a save, replaced":                 {writes: save, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a save, written into":             {writes: save, hand: disturbedHand.keepsTimes, rel: "main/a.md"},
		"a save, replaced while placing":   {writes: two, hand: disturbedHand.replaces, rel: "main/a.md", during: placing},
		"a delete, the file back":          {writes: remove, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a delete called failed, the same": {writes: remove, hand: disturbedHand.replaces, rel: "main/a.md", fails: true},
		"a delete that can't be looked at": {writes: remove, hand: disturbedHand.loops, rel: "main/a.md"},
		"a move, the old name back":        {writes: move, hand: disturbedHand.replaces, rel: "main/a.md"},
		"a move, the new name replaced":    {writes: move, hand: disturbedHand.replaces, rel: "main/c.md"},
		"a move with a text, replaced":     {writes: moveText, hand: disturbedHand.replaces, rel: "main/c.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var st *Store
			edit := func() {
				if c.hand != nil {
					c.hand(disturbedHand{t}, filepath.Join(st.root, filepath.FromSlash(c.rel)))
				}
			}
			hooks := storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
				if step == storage.StepCommit && c.during == "" {
					edit()
				}
				return nil
			}}
			st, _ = gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
			st.failAt = func(_, path string) error {
				if c.during != "" && path == filepath.Join(st.root, filepath.FromSlash(c.during)) {
					edit()
				}
				return nil
			}
			due := false
			st.opts.Git, st.opts.Sync, st.opts.KeptUnsynced = &keptGit{Git: st.opts.Git, fails: c.fails}, true, &due
			_, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Writes: c.writes})
			if refused := c.fails || c.hand != nil; (err != nil) != refused {
				t.Fatal(err)
			}
			if due != (c.hand != nil) {
				t.Errorf("due: %v", due)
			}
		})
	}
}

// disturbedAtCommit: a git before whose commit edit is made, after the
// landing's last look at its files (stillLies).
type disturbedAtCommit struct {
	Git
	edit func()
}

func (g disturbedAtCommit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	if slices.Contains(args, "commit") {
		g.edit()
	}
	return g.Git.RunGitPaths(paths, args...)
}

// The write after a delete disturbed as git commits it syncs the commit that
// took the edit in before it writes over it.
func TestGitstoreAnEditWithinADeleteIsSyncedBeforeAWriteOverIt(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	due, git := false, st.opts.Git
	st.opts.Git = disturbedAtCommit{git, func() {
		st.opts.Git = git
		disturbedHand{t}.replaces(filepath.Join(st.root, "main", "a.md"))
	}}
	st.opts.Sync, st.opts.KeptUnsynced = true, &due
	st.opts.SyncWhole = gitrepo.Repo{Dir: st.root, Sync: true}.SyncWhole
	branch := syncNamesGit(t, st, "symbolic-ref", "HEAD")
	var held []string // what the page held at each sync of the branch
	syncNamesSeen(t, st, func(rel string) error {
		if rel == branch {
			b, _ := os.ReadFile(filepath.Join(st.root, "main", "a.md"))
			held = append(held, string(b))
		}
		return nil
	})
	if _, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Delete a", Writes: []storage.Write{{Rel: "main/a.md"}}}); !errors.Is(err, storage.ErrPutBack) {
		t.Fatalf("%v, want ErrPutBack: the page is there", err)
	}
	if got := syncNamesGit(t, st, "show", "HEAD:main/a.md"); got != "# Hand!" {
		t.Fatalf("the delete's commit holds %q", got)
	}
	for range 2 { // the second: nothing due any more
		if _, err := syncNamesLand(st, "# Over it\n"); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(held, []string{"# Hand!\n"}) || due {
		t.Errorf("the page at each sync of the branch: %q, due %v", held, due)
	}
}

// Files put back between the last look and git commit leave it nothing to
// commit: the failure says that they didn't stay (storage.ErrPutBack), never
// that they are written, or a move would take its old copies away.
func TestGitstoreFilesPutBackAsGitCommitsArentWritten(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	git := st.opts.Git
	st.opts.Git = disturbedAtCommit{git, func() {
		if err := os.WriteFile(filepath.Join(st.root, "main", "a.md"), []byte("# A\n"), 0o644); err != nil {
			t.Error(err)
		}
	}}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}})
	if !errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrNotCommitted) || len(d.Written) > 0 {
		t.Errorf("%+v, %v; want ErrPutBack, nothing written", d, err)
	}
}

// A chmod or a backup's hard link before the commit changes a file's stamp,
// not its text: the save is committed. One whose text changed, its times and
// size kept, isn't.
func TestGitstoreAStampAloneChangedIsASave(t *testing.T) {
	for name, c := range map[string]struct {
		hand  func(path string) error
		saved bool
	}{
		"a chmod":     {func(path string) error { return os.Chmod(path, 0o600) }, true},
		"a hard link": {func(path string) error { return os.Link(path, filepath.Join(t.TempDir(), "backup")) }, true},
		"another text": {func(path string) error {
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			return errors.Join(os.WriteFile(path, []byte("# Hand!\n"), 0o644), os.Chtimes(path, info.ModTime(), info.ModTime()))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			var st *Store
			st, _ = gitLandStore(t, storagetest.Rules(), storage.Hooks{Step: func(step storage.Step, _ storage.Landing) error {
				if step == storage.StepCommit {
					return c.hand(filepath.Join(st.root, "main", "a.md"))
				}
				return nil
			}}, map[string]string{"main/a.md": "# A\n"})
			d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}})
			if (err == nil && d.Version != "") != c.saved || !c.saved && !errors.Is(err, storage.ErrPutBack) {
				t.Errorf("%+v, %v; want saved %v", d, err, c.saved)
			}
		})
	}
}
