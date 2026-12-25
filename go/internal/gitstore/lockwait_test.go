package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// lockWaitWiki: a git store whose waits pass on a clock of the test's own,
// beside a person's git: its lock is a file the test puts and takes away.
type lockWaitWiki struct {
	t      *testing.T
	st     *Store
	drafts *gitLandDrafts
	lock   string
	at     time.Time       // the clock
	pauses []time.Duration // the waits so far
	paused func(n int)     // called after the n-th of them
	adds   int             // the tries: one git add each
	git    gitLandGit
}

func newLockWaitWiki(t *testing.T) *lockWaitWiki {
	t.Helper()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	w := &lockWaitWiki{t: t, st: st, drafts: drafts, lock: filepath.Join(st.root, ".git", "index.lock"),
		at: time.Now(), git: gitLandGit{gitrepo.Repo{Dir: st.root}}}
	w.alter(nil)
	st.opts.Space = "dev"
	st.opts.now = func() time.Time { return w.at }
	st.opts.pause = func(d time.Duration) {
		w.at = w.at.Add(d)
		w.pauses = append(w.pauses, d)
		if w.paused != nil {
			w.paused(len(w.pauses))
		}
	}
	return w
}

// alter: git's answers as f makes them (nil: as they are), the tries counted.
func (w *lockWaitWiki) alter(f func(args []string, r gitrepo.Result) gitrepo.Result) {
	w.st.opts.Git = gitLandAltered{w.git, func(args []string, r gitrepo.Result) gitrepo.Result {
		if slices.Contains(args, "add") {
			w.adds++
		}
		if f != nil {
			return f(args, r)
		}
		return r
	}}
}

// hold: a person's git takes the lock, age ago by the test's clock.
func (w *lockWaitWiki) hold(age time.Duration) {
	w.t.Helper()
	made := w.at.Add(-age)
	if err := errors.Join(os.WriteFile(w.lock, nil, 0o644), os.Chtimes(w.lock, made, made)); err != nil {
		w.t.Fatal(err)
	}
}

func (w *lockWaitWiki) release() {
	w.t.Helper()
	if err := os.Remove(w.lock); err != nil {
		w.t.Fatal(err)
	}
}

// save: alice's save of main/n.md.
func (w *lockWaitWiki) save(text string) (storage.Landed, error) {
	return w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save n",
		Writes: []storage.Write{{Rel: "main/n.md", Text: &text}}})
}

func (w *lockWaitWiki) commits() string {
	w.t.Helper()
	r := w.git.RunGit("rev-list", "--count", "HEAD")
	if r.Code != 0 {
		w.t.Fatal(r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// uncommitted: err says so, the file is in place and its draft alice's.
func (w *lockWaitWiki) uncommitted(what string, err error) {
	w.t.Helper()
	text, rerr := os.ReadFile(filepath.Join(w.st.root, "main", "n.md"))
	if !errors.Is(err, storage.ErrNotCommitted) || rerr != nil || string(text) != "N" || gitstoreDraftWriter(w.drafts, w.st.root, "main/n.md") != "alice" || w.commits() != "1" {
		w.t.Errorf("%s: %v; the file %q, %v, drafts %v, %s commits; want it in place, uncommitted, alice's", what, err, text, rerr, w.drafts.by, w.commits())
	}
}

// A person's git that lets the lock go within the second costs a save a
// wait, no error: one commit, and one line in the log, with the space. Not
// in parallel: it reads the log.
func TestGitstoreASaveWaitsForAPersonsGit(t *testing.T) {
	w, due := newLockWaitWiki(t), false
	w.st.opts.Sync, w.st.opts.KeptUnsynced = true, &due
	w.hold(0)
	w.paused = func(n int) {
		if n == 3 {
			w.release()
		}
	}
	var d storage.Landed
	var err error
	said := plaintest.StderrOf(t, func() { d, err = w.save("N") })
	if err != nil || len(d.Version) != 40 || w.commits() != "2" || gitstoreDraftWriter(w.drafts, w.st.root, "main/n.md") != "" || due {
		t.Errorf("%+v, %v, %s commits, drafts %v, due %v; want one commit, no sync due", d, err, w.commits(), w.drafts.by, due)
	}
	if want := []time.Duration{lockPause, lockPause, lockPause}; !slices.Equal(w.pauses, want) || lockPause != 100*time.Millisecond {
		t.Errorf("waited %v, want %v", w.pauses, want)
	}
	if want := `Zonewiki: a commit waited 300ms for another git at work in the space "dev", then committed` + "\n"; said != want {
		t.Errorf("logged %q, want %q", said, want)
	}
}

// A lock as old as the bound, or from the future, is no git to wait for,
// and nothing is logged of a wait. Not in parallel: it reads the log.
func TestGitstoreAnOldLockFailsAtOnce(t *testing.T) {
	for name, age := range map[string]time.Duration{"old": lockBound, "from the future": -time.Minute} {
		w := newLockWaitWiki(t)
		w.hold(age)
		var err error
		said := plaintest.StderrOf(t, func() { _, err = w.save("N") })
		w.uncommitted(name, err)
		if len(w.pauses) > 0 || w.adds != 1 || said != "" {
			t.Errorf("%s: waited %v, tried %d times, logged %q; want it to fail at once", name, w.pauses, w.adds, said)
		}
	}
}

// A lock that stays fails the commit once the second is over, and so do
// several it meets one after another, however young the last. Not in
// parallel: it reads the log.
func TestGitstoreASaveWaitsNoLongerThanTheBound(t *testing.T) {
	for name, anew := range map[string]bool{"one lock": false, "a lock after a lock": true} {
		w := newLockWaitWiki(t)
		w.hold(0)
		w.paused = func(int) {
			if anew {
				w.hold(0)
			}
		}
		var err error
		said := plaintest.StderrOf(t, func() { _, err = w.save("N") })
		w.uncommitted(name, err)
		var all time.Duration
		for _, p := range w.pauses {
			all += p
		}
		if all != lockBound || w.adds != 11 || !strings.HasSuffix(said, "waited 1s for another git at work in the space \"dev\", not committed\n") {
			t.Errorf("%s: waited %v, tried %d times, logged %q; want %v, and that it failed", name, w.pauses, w.adds, said, lockBound)
		}
	}
}

// Where the person's commit took the file in meanwhile there is nothing
// left to commit: no second commit, no error, no draft; the next write
// syncs that commit before it writes over it.
func TestGitstoreAPersonsCommitThatTookTheFileInIsEnough(t *testing.T) {
	t.Parallel()
	w, due := newLockWaitWiki(t), false
	w.st.opts.Sync, w.st.opts.KeptUnsynced = true, &due
	w.hold(0)
	w.paused = func(int) {
		w.release()
		for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "by hand"}} {
			if r := w.git.RunGit(args...); r.Code != 0 {
				t.Fatal(r.Stderr)
			}
		}
	}
	d, err := w.save("N")
	if err != nil || d.Version != "" || w.commits() != "2" || gitstoreDraftWriter(w.drafts, w.st.root, "main/n.md") != "" || !due {
		t.Errorf("%+v, %v, %s commits, drafts %v, due %v; want the person's commit alone, due a sync", d, err, w.commits(), w.drafts.by, due)
	}
}

// A lock git met that is gone when looked at gets one more try, at once,
// not a third.
func TestGitstoreALockAlreadyGoneGetsOneMoreTry(t *testing.T) {
	t.Parallel()
	for _, meets := range []int{1, 2} {
		w, met := newLockWaitWiki(t), 0
		w.alter(func(args []string, r gitrepo.Result) gitrepo.Result {
			if slices.Contains(args, "commit") && met < meets {
				met++
				w.git.RunGit("reset", "-q", "--soft", "HEAD~1") // as if git had not come so far
				return gitrepo.Result{Code: 128, Stderr: "fatal: Unable to create '" + w.lock + "': File exists."}
			}
			return r
		})
		_, err := w.save("N")
		if (err == nil) != (meets == 1) || w.adds != 2 || len(w.pauses) > 0 {
			t.Errorf("met %d times: %v, %d tries, waits %v", meets, err, w.adds, w.pauses)
		}
	}
}

// No other error of git's is tried again, a person's young lock beside it
// or not: a hook that refuses has run, and runs once.
func TestGitstoreAnotherGitErrorIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	for name, said := range map[string]gitrepo.Result{
		"a hook refuses":               {Code: 1, Stderr: "no"},
		"a hook that met a lock":       {Code: 1, Stderr: "fatal: Unable to create '/w/.git/index.lock': File exists."},
		"another lock":                 {Code: 128, Stderr: "fatal: cannot lock ref 'HEAD': Unable to create '/w/.git/HEAD.lock': File exists."},
		"a git that ran out of memory": {Code: 128, Stderr: "fatal: out of memory"},
	} {
		w, commits := newLockWaitWiki(t), 0
		w.alter(func(args []string, r gitrepo.Result) gitrepo.Result {
			if !slices.Contains(args, "commit") {
				return r
			}
			commits++
			w.hold(0)
			return said
		})
		_, err := w.save("N")
		if !errors.Is(err, storage.ErrNotCommitted) || commits != 1 || len(w.pauses) > 0 {
			t.Errorf("%s: %v, %d commits tried, waits %v; want one, failed at once", name, err, commits, w.pauses)
		}
	}
}
