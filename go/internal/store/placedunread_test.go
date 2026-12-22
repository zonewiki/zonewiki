package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// placedUnreadHow: how git fails at a start (git not installed, a HEAD it
// can't read), each breaking it for the store key of st and giving back
// how it is mended.
var placedUnreadHow = map[string]func(t *testing.T, st *Store, key string) (mend func()){
	"no git": func(_ *testing.T, st *Store, _ string) func() {
		st.Cfg.Caps.History = false
		return func() { st.Cfg.Caps.History = true }
	},
	"a HEAD git can't read": func(t *testing.T, st *Store, key string) func() {
		head := filepath.Join(st.Cfg.Data, key, ".git", "HEAD")
		was, err := os.ReadFile(head)
		if err != nil {
			t.Fatal(err)
		}
		placedUnreadWrite(t, head, "garbage\n")
		return func() { placedUnreadWrite(t, head, string(was)) }
	},
}

func placedUnreadWrite(t *testing.T, file, text string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A store in place and off the list whose first commit git can't read at
// a start stays off it, its temp folder kept, and is never listed without
// its commit; a start with git mended lists it with it.
func TestAPlacedStoreWaitsForItsFirstCommit(t *testing.T) {
	for name, breaks := range placedUnreadHow {
		t.Run(name, func(t *testing.T) {
			st := reposCutBeforeListing(t)
			mend := breaks(t, st, "plans")
			if kept, err := st.listPlacedStores(""); err != nil || len(kept) != 1 {
				t.Errorf("kept %v, %v; want plans' temp folder", kept, err)
			}
			if m, listed := reposListOf(t, st)["plans"]; listed {
				t.Errorf("listed %+v while git fails", m)
			}
			mend()
			if _, err := st.listPlacedStores(""); err != nil {
				t.Fatal(err)
			}
			first := firstWriteGit(t, st, "plans", "rev-list", "--max-parents=0", "HEAD")
			if got := reposListOf(t, st)["plans"]; first == "" || got.Sha != first {
				t.Errorf("listed %+v with git back, want its first commit %s", got, first)
			}
			firstWriteTmpEmpty(t, st)
		})
	}
}

// A store on the list already needs nothing of git: the temp folder a
// stop left of it is taken away while git fails too.
func TestAListedStoresTempFolderNeedsNoGit(t *testing.T) {
	st := reposCutBeforeListing(t)
	if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: "plans", How: repoByWrite}); err != nil {
		t.Fatal(err)
	}
	placedUnreadHow["a HEAD git can't read"](t, st, "plans")
	if kept, err := st.listPlacedStores(""); err != nil || len(kept) != 0 {
		t.Errorf("kept %v, %v; want none", kept, err)
	}
	firstWriteTmpEmpty(t, st)
}

// While git can't read a cut-off store's first commit, a start says that
// and to mend git, never to adopt the folder or move it; a repository
// that is someone else's keeps its words then too.
func TestACutOffStoreGitCantReadIsNoForeignOne(t *testing.T) {
	for name, breaks := range placedUnreadHow {
		t.Run(name, func(t *testing.T) {
			st := reposCutBeforeListing(t)
			reposForeignRepo(t, st, "dev")
			breaks(t, st, "plans")
			var err error
			log := finishStderr(t, func() { err = st.StartFolder(st.Settings()) })
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(log, "mend git and start again") || strings.Contains(log, "space adopt plans") {
				t.Errorf("said of plans: %q; want to mend git, nothing to adopt", log)
			}
			if !strings.Contains(log, "space adopt dev") {
				t.Errorf("said of dev, someone else's: %q; want how to adopt it", log)
			}
		})
	}
}

// placedUnreadSaid: err says that the store key's first commit can't be
// read and to mend git, and none of a foreign repository's ways on.
func placedUnreadSaid(t *testing.T, key string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), `the first commit of the store "`+key+`" can't be read`) ||
		!strings.Contains(err.Error(), "mend git and start again") || strings.Contains(err.Error(), "adopt") ||
		strings.Contains(err.Error(), "out of the") {
		t.Errorf("%s: %v; want to mend git, nothing to adopt or move", key, err)
	}
}

// A new wiki's main/ cut off before its listing, git failing at the next
// start and at --init: both say to mend git, not to move main/'s history
// out; with git back the start goes on.
func TestACutOffMainGitCantReadIsNoForeignOne(t *testing.T) {
	for name, breaks := range placedUnreadHow {
		t.Run(name, func(t *testing.T) {
			st, err := startFolderStore(t, "")
			if err != nil {
				t.Fatal(err)
			}
			if !st.Cfg.Caps.History {
				t.Skip("no git")
			}
			list := reposListPath(st.Cfg.Data)
			st.Steps = func(step Step, _ Landing) error {
				if step == stepSyncStore { // a folder at the list's name: its write fails
					return os.MkdirAll(list, 0o700)
				}
				return nil
			}
			if err := st.StartFolder(st.Settings()); err == nil {
				t.Fatal("started with main's listing failed")
			}
			st.Steps = nil
			if err := os.Remove(list); err != nil {
				t.Fatal(err)
			}
			mend := breaks(t, st, "main")
			placedUnreadSaid(t, "main", st.StartFolder(st.Settings()))
			_, _, err = st.initMainState()
			placedUnreadSaid(t, "main", err)
			mend()
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Errorf("with git back: %v", err)
			}
		})
	}
}
