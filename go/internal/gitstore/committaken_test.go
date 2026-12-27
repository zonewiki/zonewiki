package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// commitTakenHand: git run by a person in w's repository.
func commitTakenHand(w *lockWaitWiki, args ...string) {
	w.t.Helper()
	if r := w.git.RunGit(append([]string{"-c", "user.name=p", "-c", "user.email=p@example.org"}, args...)...); r.Code != 0 {
		w.t.Errorf("git %q: %s", args, r.Stderr)
	}
}

// commitTakenLand: main/a.md changed and main/n.md made (or main/a.md
// removed), hand run once between the landing's git add and its git commit.
func commitTakenLand(w *lockWaitWiki, removed bool, hand func()) (storage.Landed, error) {
	git := w.st.opts.Git
	w.st.opts.Git = disturbedAtCommit{git, func() {
		w.st.opts.Git = git
		hand()
	}}
	a, n := "# A\n\nSaved.\n", "N"
	writes := []storage.Write{{Rel: "main/a.md", Text: &a}, {Rel: "main/n.md", Text: &n}}
	if removed {
		writes = []storage.Write{{Rel: "main/a.md"}}
	}
	return w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: writes})
}

// A person's commit that took the files in between the save's git add and
// its git commit has the save's text: no error, no second commit, no draft
// left, and the next write syncs that commit before it writes over it.
func TestGitstoreACommitThatTookTheFilesBeforeOursIsASave(t *testing.T) {
	t.Parallel()
	for name, removed := range map[string]bool{"texts": false, "a removal": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, due := newLockWaitWiki(t), false
			w.st.opts.Sync, w.st.opts.KeptUnsynced = true, &due
			d, err := commitTakenLand(w, removed, func() { commitTakenHand(w, "commit", "-q", "-a", "-m", "by hand") })
			if err != nil || d.Version != "" || len(d.Changed) > 0 || w.commits() != "2" || !due {
				t.Errorf("%+v, %v, %s commits, due %v; want the person's commit alone, due a sync", d, err, w.commits(), due)
			}
			if by := gitstoreDraftWriter(w.drafts, w.st.root, "main/a.md"); by != "" {
				t.Errorf("a draft of %s's is left", by)
			}
			got := w.git.RunGit("show", "HEAD:main/a.md")
			if removed != (got.Code != 0) || !removed && got.Stdout != "# A\n\nSaved.\n" {
				t.Errorf("the person's commit has %q (%d)", got.Stdout, got.Code)
			}
			if st := w.git.RunGit("status", "--porcelain", "--", "main"); st.Code != 0 || st.Stdout != "" {
				t.Errorf("left uncommitted: %q %s", st.Stdout, st.Stderr)
			}
		})
	}
}

// Where only one of the files was taken in, ours commits the other.
func TestGitstoreACommitThatTookOneFileLeavesUsTheOther(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	d, err := commitTakenLand(w, false, func() { commitTakenHand(w, "commit", "-q", "-m", "by hand", "--", "main/a.md") })
	if err != nil || d.Version == "" || w.commits() != "3" {
		t.Errorf("%+v, %v, %s commits; want one of ours after the person's", d, err, w.commits())
	}
	if got := w.git.RunGit("show", "--format=", "--name-only", "HEAD").Stdout; got != "main/n.md\n" {
		t.Errorf("our commit holds %q", got)
	}
}

// A refused commit stays an error where something is left to commit: the
// person's commit holds one file alone, or an older text, or there is none
// and a hook refused; so does one whose second look fails.
func TestGitstoreARefusedCommitWithSomethingLeftIsAnError(t *testing.T) {
	t.Parallel()
	older := func(w *lockWaitWiki) {
		blob := w.git.RunGitEnv(checkIgnoreTimeout, "older\n", nil, "hash-object", "-w", "--stdin")
		commitTakenHand(w, "update-index", "--cacheinfo", "100644,"+strings.TrimSpace(blob.Stdout)+",main/a.md")
		commitTakenHand(w, "commit", "-q", "-m", "by hand")
	}
	all := func(w *lockWaitWiki) { commitTakenHand(w, "commit", "-q", "-a", "-m", "by hand") }
	for name, c := range map[string]struct {
		hand  func(w *lockWaitWiki)
		fails string // the command that fails in the second look
		code  int    // git commit's end
	}{
		"a hook refuses":         {func(*lockWaitWiki) {}, "", 1},
		"one file taken in":      {func(w *lockWaitWiki) { commitTakenHand(w, "commit", "-q", "-m", "by hand", "--", "main/n.md") }, "", 1},
		"an older text taken in": {older, "", 1},
		"the diff fails":         {all, "diff", 1},
		"the add meets a lock":   {all, "add", 1},
		"a git that died":        {all, "", 128},
		"a git out of time":      {all, "", gitrepo.TimedOut},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, commits := newLockWaitWiki(t), 0
			w.alter(func(args []string, r gitrepo.Result) gitrepo.Result {
				if commits > 0 && c.fails != "" && slices.Contains(args, c.fails) {
					return gitrepo.Result{Code: 128, Stderr: "fatal: Unable to create '" + w.lock + "': File exists."}
				}
				return r
			})
			git := w.st.opts.Git
			w.st.opts.Git = commitTakenRefused{git, func() gitrepo.Result {
				commits++
				c.hand(w)
				return gitrepo.Result{Code: c.code, Stderr: "refused"}
			}}
			a, n := "# A\n\nSaved.\n", "N"
			_, err := w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save",
				Writes: []storage.Write{{Rel: "main/a.md", Text: &a}, {Rel: "main/n.md", Text: &n}}})
			if !errors.Is(err, storage.ErrNotCommitted) || !strings.Contains(err.Error(), "refused") || commits != 1 || len(w.pauses) > 0 {
				t.Errorf("%v, %d commits tried, waits %v; want git's refusal, once", err, commits, w.pauses)
			}
			if by := gitstoreDraftWriter(w.drafts, w.st.root, "main/a.md"); by != "alice" {
				t.Errorf("main/a.md is a draft of %q's", by)
			}
		})
	}
}

// commitTakenRefused: a git whose commit is never run: refuse answers.
type commitTakenRefused struct {
	Git
	refuse func() gitrepo.Result
}

func (g commitTakenRefused) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	if slices.Contains(args, "commit") {
		return g.refuse()
	}
	return g.Git.RunGitPaths(paths, args...)
}

// A removal that git refuses to commit is staged by then, the file gone from
// the index: still something left, so the refusal stands.
func TestGitstoreARefusedRemovalIsAnError(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	w.st.opts.Git = commitTakenRefused{w.st.opts.Git, func() gitrepo.Result { return gitrepo.Result{Code: 1, Stderr: "refused"} }}
	_, err := w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Remove", Writes: []storage.Write{{Rel: "main/a.md"}}})
	if !errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrPutBack) || !strings.Contains(err.Error(), "refused") || w.commits() != "1" {
		t.Errorf("%v, %s commits; want git's refusal", err, w.commits())
	}
}

// Old files put back between the two leave nothing to commit either, but no
// commit has the save's text: refused as changed.
func TestGitstoreFilesPutBackBeforeOurCommitAreNoSave(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	d, err := commitTakenLand(w, false, func() { commitTakenHand(w, "reset", "-q", "--hard") })
	w.notSaved(d, err)
	if got, _ := os.ReadFile(filepath.Join(w.st.root, "main", "a.md")); string(got) != "# A\n" {
		t.Errorf("main/a.md is %q, want it as the person left it", got)
	}
}

// A commit made without a file edited by hand as git read it is no save, also
// where that file can't be looked at after it: the commit tells the change.
func TestGitstoreACommitWithoutAnUnseenFileIsNoSave(t *testing.T) {
	t.Parallel()
	w, blind := newLockWaitWiki(t), false
	w.st.failAt = func(what, _ string) error {
		if what == "look" && blind {
			return errors.New("the disk refused")
		}
		return nil
	}
	d, err := commitTakenLand(w, false, func() {
		w.write(filepath.Join(w.st.root, "main", "n.md"), "by hand", 0o644)
		blind = true
	})
	if !errors.Is(err, storage.ErrPutBack) || !errors.Is(err, errMadeWithout) || w.commits() != "2" {
		t.Errorf("%+v, %v, %s commits; want ErrPutBack beside the commit made", d, err, w.commits())
	}
}
