package gitstore

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// lockWaitScript: what a person's git runs while it holds the index's lock:
// it says so (began) and goes on once the test lets it (go).
const lockWaitScript = `touch "$ZW_AT/began"; n=0; while [ ! -e "$ZW_AT/go" ] && [ $n -lt 3000 ]; do sleep 0.01; n=$((n+1)); done`

// besidePerson: land run while a person's real git, args, holds the lock: it
// takes it as the landing comes to its commit and ends in the landing's
// first wait. main/a.md, which it puts back or commits, waits in a filter or
// a hook only the person's git has.
func (w *lockWaitWiki) besidePerson(args []string, land func() (storage.Landed, error)) (storage.Landed, error) {
	w.t.Helper()
	at := w.t.TempDir()
	w.write(filepath.Join(w.st.root, ".git", "info", "attributes"), "*.md filter=slow\n", 0o644)
	w.write(filepath.Join(at, "pre-commit"), "#!/bin/sh\n"+lockWaitScript+"\n", 0o755)
	cmd := exec.Command("git", append([]string{"-C", w.st.root, "-c", "user.name=p", "-c", "user.email=p@example.org",
		"-c", "core.hooksPath=" + at, "-c", "filter.slow.smudge=" + lockWaitScript + "; cat"}, args...)...)
	cmd.Env = append(os.Environ(), "ZW_AT="+at)
	done := make(chan error, 1)
	w.st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
		if s != storage.StepCommit {
			return nil
		}
		go func() {
			out, err := cmd.CombinedOutput()
			if err != nil {
				err = errors.Join(err, errors.New(string(out)))
			}
			done <- err
		}()
		for range 3000 {
			if _, err := os.Lstat(filepath.Join(at, "began")); err == nil {
				st, err := os.Lstat(w.lock)
				if err != nil {
					w.t.Errorf("%v runs without the lock: %v", args, err)
					return nil
				}
				w.at = st.ModTime() // a young lock, however long the script took to start
				return nil
			}
			time.Sleep(10 * time.Millisecond)
		}
		w.t.Errorf("%v never came to main/a.md", args)
		return nil
	}
	w.paused = func(n int) {
		if n > 1 {
			return
		}
		w.write(filepath.Join(at, "go"), "", 0o644)
		if err := <-done; err != nil {
			w.t.Errorf("%v: %v", args, err)
		}
	}
	d, err := land()
	if len(w.pauses) != 1 {
		w.t.Errorf("%v: waited %v, want once", args, w.pauses)
	}
	return d, err
}

func (w *lockWaitWiki) write(path, text string, mode os.FileMode) {
	w.t.Helper()
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		w.t.Fatal(err)
	}
}

// notSaved: d and err are those of a landing whose files didn't stay
// (storage.ErrPutBack), left those that did: refused as changed where none
// did, else in place in part; and the history has the first commit alone.
func (w *lockWaitWiki) notSaved(d storage.Landed, err error, left ...string) {
	w.t.Helper()
	part := len(left) > 0
	if !errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrChanged) == part || errors.Is(err, storage.ErrNotCommitted) != part ||
		errors.Is(err, storage.ErrTakeBack) != part || pagefiles.WrittenAnyway(err) != part || !slices.Equal(d.Written, left) ||
		d.Version != "" || len(d.Changed) > 0 || w.commits() != "1" {
		w.t.Errorf("%+v, %v, %s commits; want ErrPutBack, %q left and no commit", d, err, w.commits(), left)
	}
}

// A person's git that put the old files back while a landing waited took
// its change away: the landing says it didn't stay, also where only one
// of its files was put back, or where it removed or moved the file.
func TestGitstoreAWaitThatLostTheTextIsNoSave(t *testing.T) {
	t.Parallel()
	text := "# A\n\nSaved.\n"
	saves := []storage.Write{{Rel: "main/a.md", Text: &text}}
	reset := []string{"reset", "-q", "--hard"}
	for name, c := range map[string]struct {
		git    []string
		writes []storage.Write
		left   []string
	}{
		"reset":                {reset, saves, nil},
		"stash":                {[]string{"stash", "-q"}, saves, nil},
		"checkout":             {[]string{"checkout", "-q", "-f", "HEAD"}, saves, nil},
		"one of two put back":  {[]string{"checkout", "-q", "HEAD", "--", "main/a.md"}, append(saves[:1:1], storage.Write{Rel: "main/n.md", Text: &text}), []string{"main/n.md"}},
		"a removal taken back": {reset, []storage.Write{{Rel: "main/a.md"}}, nil},
		"a move taken back":    {reset, []storage.Write{{Rel: "main/m.md", From: "main/a.md"}}, []string{"main/m.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newLockWaitWiki(t)
			d, err := w.besidePerson(c.git, func() (storage.Landed, error) {
				return w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: c.writes})
			})
			w.notSaved(d, err, c.left...)
			if got, err := os.ReadFile(filepath.Join(w.st.root, "main", "a.md")); err != nil || string(got) != "# A\n" {
				t.Errorf("main/a.md: %q, %v; the person's git was to put it back", got, err)
			}
		})
	}
}

// The same for a text that lay there before the landing (Also, LandPaths:
// a draft committed first, the drafts of the exit).
func TestGitstoreAWaitThatLostADraftIsNoCommit(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	w.write(filepath.Join(w.st.root, "main", "a.md"), "# A\n\nDraft.\n", 0o644)
	d, err := w.besidePerson([]string{"reset", "-q", "--hard"}, func() (storage.Landed, error) {
		return LandPaths(&w.st.opts, w.st.root, storage.Landing{User: "alice", Message: "Draft"}, []string{"main/a.md"})
	})
	w.notSaved(d, err)
}

// A person's `git commit -a` that took the text in left nothing to commit:
// the landing is done, of its own writes, a removal or a draft.
func TestGitstoreAWaitForAPersonsCommitOfTheTextIsASave(t *testing.T) {
	t.Parallel()
	text := "# A\n\nSaved.\n"
	for name, l := range map[string]storage.Landing{
		"a save":    {Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}},
		"a removal": {Writes: []storage.Write{{Rel: "main/a.md"}}},
		"a draft":   {Also: []string{"main/a.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newLockWaitWiki(t)
			if l.Also != nil {
				w.write(filepath.Join(w.st.root, "main", "a.md"), text, 0o644)
			}
			l.User, l.Message = "alice", "Save"
			d, err := w.besidePerson([]string{"commit", "-q", "-a", "-m", "by hand"}, func() (storage.Landed, error) {
				return w.st.Land(context.Background(), l)
			})
			if err != nil || d.Version != "" || w.commits() != "2" || gitstoreDraftWriter(w.drafts, w.st.root, "main/a.md") != "" {
				t.Errorf("%+v, %v, %s commits, drafts %v; want the person's commit alone, no error", d, err, w.commits(), w.drafts.by)
			}
		})
	}
}

// An edit by hand made while a landing waited doesn't go into its commit:
// the landing isn't committed, and the edit stays as it is.
func TestGitstoreAHandEditDuringAWaitIsNotCommitted(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	file := filepath.Join(w.st.root, "main", "n.md")
	w.hold(0)
	w.paused = func(int) {
		w.write(file, "by hand", 0o644)
		w.release()
	}
	w.notSaved(w.save("N"))
	if got, err := os.ReadFile(file); err != nil || string(got) != "by hand" {
		t.Errorf("%q, %v; want the edit as it was made", got, err)
	}
	if by := gitstoreDraftWriter(w.drafts, w.st.root, "main/n.md"); by != "" {
		t.Errorf("the edit by hand is noted as %s's draft", by)
	}
}

// What can't be told after a wait is never "still there": a folder handed
// over whole, whose files no one look covers.
func TestGitstoreAWaitWhoseFilesCantBeToldFails(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	w.hold(0)
	w.paused = func(int) { w.release() }
	d, err := LandPaths(&w.st.opts, w.st.root, storage.Landing{Message: "All"}, []string{"main"})
	w.notSaved(d, err)
}

// A person's git that takes the lock and puts an old text back while the
// landing is still syncing, before its commit: the draft that lay there is
// gone as well, so nothing to commit is no commit.
func TestGitstoreADraftLostBeforeTheWaitIsNoCommit(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	file := filepath.Join(w.st.root, "main", "a.md")
	w.write(file, "# A\n\nDraft.\n", 0o644)
	w.st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
		if s == storage.StepSync {
			w.hold(0)
			w.write(file, "# A\n", 0o644)
		}
		return nil
	}
	w.paused = func(int) { w.release() }
	w.notSaved(w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Draft", Also: []string{"main/a.md"}}))
}

// A git that still holds the lock when the landing gives up may have put the
// files back already: that is said, never "written"; where they lie as the
// landing left them, it is written and not committed.
func TestGitstoreALockGivenUpOnLooksAtTheFiles(t *testing.T) {
	t.Parallel()
	for name, back := range map[string]bool{"put back": true, "as placed": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newLockWaitWiki(t)
			w.hold(0)
			w.paused = func(n int) {
				if back && n == 1 {
					w.write(filepath.Join(w.st.root, "main", "n.md"), "by hand", 0o644)
				}
			}
			d, err := w.save("N")
			if back {
				w.notSaved(d, err)
			} else if !errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrPutBack) {
				t.Errorf("%+v, %v; want ErrNotCommitted alone", d, err)
			}
		})
	}
}

// A file that can't be looked at after the wait may still hold the text: it
// is written and not committed, never "nothing written" nor "changed".
func TestGitstoreAWaitWhoseWriteCantBeLookedAtIsUncommitted(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	dir := filepath.Join(w.st.root, "main")
	w.hold(0)
	w.paused = func(int) {
		if err := os.Chmod(dir, 0); err != nil {
			t.Error(err)
		}
		w.release()
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	d, err := w.save("N")
	if _, seen := os.Lstat(filepath.Join(dir, "n.md")); seen == nil {
		t.Skip("this process looks into a folder it may not")
	}
	if chmod := os.Chmod(dir, 0o755); chmod != nil {
		t.Fatal(chmod)
	}
	if !errors.Is(err, storage.ErrNotCommitted) || !errors.Is(err, storage.ErrUnsure) || errors.Is(err, storage.ErrPutBack) || !slices.Equal(d.Written, []string{"main/n.md"}) {
		t.Errorf("%+v, %v; want n.md written, not to be looked at", d, err)
	}
}

// Files that don't lie as the landing left them when its first try looks, no
// lock met, are committed no more than after a wait: nothing says written.
func TestGitstoreTheFirstTryCommitsOnlyWhatStillLies(t *testing.T) {
	t.Parallel()
	text := "# A\n\nSaved.\n"
	for name, c := range map[string]struct {
		rel, back string // back "": taken away
		also      bool   // a draft that lay there, changed during the sync
	}{
		"a new file taken away":  {"main/n.md", "", false},
		"the old text put back":  {"main/a.md", "# A\n", false},
		"an edit by hand":        {"main/n.md", "by hand", false},
		"a draft lost meanwhile": {"main/a.md", "# A\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newLockWaitWiki(t)
			file, at := filepath.Join(w.st.root, filepath.FromSlash(c.rel)), storage.StepCommit
			l := storage.Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: c.rel, Text: &text}}}
			if c.also {
				w.write(file, text, 0o644)
				l.Writes, l.Also, at = nil, []string{c.rel}, storage.StepSync
			}
			w.st.opts.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
				if s != at {
					return nil
				}
				if c.back == "" {
					return os.Remove(file)
				}
				w.write(file, c.back, 0o644)
				return nil
			}
			w.notSaved(w.st.Land(context.Background(), l))
			if got, _ := os.ReadFile(file); string(got) != c.back || len(w.pauses) != 0 {
				t.Errorf("%s: %q after %v; want it as it was left, no wait", c.rel, got, w.pauses)
			}
		})
	}
}
