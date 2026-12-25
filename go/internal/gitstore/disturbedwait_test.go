package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A text that lay there already and goes into the commit of a landing with
// writes of its own (Also beside them: an upload's copy a move finds) is due
// as one landed alone is.
func TestGitstoreATextTakenInBesideAWriteIsDue(t *testing.T) {
	for name, fails := range map[string]bool{"committed": false, "called failed": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
			due := false
			st.opts.Git, st.opts.Sync, st.opts.KeptUnsynced = &keptGit{Git: st.opts.Git, fails: fails}, true, &due
			savedNotePut(t, st, "main/b.md", "# By hand\n")
			_, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Land", Also: []string{"main/b.md"},
				Writes: []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}}})
			if (err != nil) != fails || !due {
				t.Errorf("%v, due %v", err, due)
			}
		})
	}
}

// waitingGit: a git that calls asked before each ls-files.
type waitingGit struct {
	Git
	asked func()
}

func (g waitingGit) RunGitShares(paths []string, args ...string) gitrepo.Result {
	if slices.Contains(args, "ls-files") {
		g.asked()
	}
	return g.Git.RunGitShares(paths, args...)
}

// An edit by hand made while a landing waits before it places anything (for
// the sync that is due, for git's word on a removal, for the readers Placing
// keeps out) refuses it: its Expect is looked at after them, so the edit
// isn't written over or taken away.
func TestGitstoreAnEditWhileALandingWaitsRefusesIt(t *testing.T) {
	for name, c := range map[string]struct {
		write   storage.Write
		due     bool // the edit comes within the sync, else as git is asked
		placing bool // the edit comes within Placing
	}{
		"a save, a sync due": {storage.Write{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}, true, false},
		"a delete":           {storage.Write{Rel: "main/a.md"}, false, false},
		"a save, placing":    {storage.Write{Rel: "main/a.md", Text: storagetest.Text("# Saved\n")}, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
			path := filepath.Join(st.root, "main", "a.md")
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			edit := sync.OnceFunc(func() { disturbedHand{t}.replaces(path) })
			due := c.due
			st.opts.Sync, st.opts.KeptUnsynced = true, &due
			st.opts.SyncWhole = func() error { edit(); return nil }
			if !c.due {
				st.opts.Git = waitingGit{st.opts.Git, edit}
			}
			l := storage.Landing{User: "alice", Message: "Land", Writes: []storage.Write{c.write},
				Expect: []storage.Expect{{Rel: "main/a.md", At: storage.FileStamp(info)}}}
			placed := 0
			if c.placing {
				l.Placing = func() func() { edit(); return func() { placed++ } }
			}
			_, err = st.Land(context.Background(), l)
			if !errors.Is(err, storage.ErrChanged) {
				t.Errorf("landed: %v", err)
			}
			if c.placing && placed != 1 {
				t.Errorf("placed called %d times", placed)
			}
			if b, _ := os.ReadFile(path); string(b) != "# Hand!\n" {
				t.Errorf("the page holds %q", b)
			}
		})
	}
}
