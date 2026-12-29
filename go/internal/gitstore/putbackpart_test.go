package gitstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

const putBackPartText = "# A\n\nSaved.\n"

// putBackPartLand: l landed by alice in w, hand run once between the
// landing's last look at its files (stillLies) and its git commit.
func putBackPartLand(w *lockWaitWiki, l storage.Landing, hand func()) (storage.Landed, error) {
	git := w.st.opts.Git
	w.st.opts.Git = disturbedAtCommit{git, func() {
		w.st.opts.Git = git
		hand()
	}}
	l.User, l.Message = "alice", "Save"
	return w.st.Land(context.Background(), l)
}

// putBackPartTwo: main/a.md changed and main/n.md made.
func putBackPartTwo() []storage.Write {
	text := putBackPartText
	return []storage.Write{{Rel: "main/a.md", Text: &text}, {Rel: "main/n.md", Text: &text}}
}

// One of a landing's files put back by hand just before git commit reads
// them: the commit holds the others alone, so the landing isn't saved, nor
// where the hand's own text went into the commit; the next write syncs it.
// The commit stays, so the saved note's line is closed with it.
// Never an ErrChanged, which is tried again: the hand's text may hold the
// landing's, which would be made twice.
func TestGitstoreACommitWithoutAFilePutBackIsNoSave(t *testing.T) {
	t.Parallel()
	text := putBackPartText
	for name, c := range map[string]struct {
		writes []storage.Write
		rel    string // the file the hand changes
		back   string // to this; "": taken away
		left   []string
	}{
		"a changed page put back":   {putBackPartTwo(), "main/a.md", "# A\n", []string{"main/n.md"}},
		"a new page taken away":     {putBackPartTwo(), "main/n.md", "", []string{"main/a.md"}},
		"an edit in its place":      {putBackPartTwo(), "main/a.md", "by hand", []string{"main/n.md"}},
		"the one page, edited":      {putBackPartTwo()[:1], "main/a.md", putBackPartText + "By hand.\n", []string{"main/a.md"}},
		"a removal put back":        {[]storage.Write{{Rel: "main/a.md"}, {Rel: "main/n.md", Text: &text}}, "main/a.md", "# A\n", []string{"main/n.md"}},
		"a move, the old copy back": {[]storage.Write{{Rel: "main/m.md", From: "main/a.md"}}, "main/a.md", "# A\n", []string{"main/m.md"}},
		"a move, the new one gone":  {[]storage.Write{{Rel: "main/m.md", From: "main/a.md"}}, "main/m.md", "", []string{"main/a.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, due, told, closed := newLockWaitWiki(t), false, 0, 0
			w.st.opts.Sync, w.st.opts.KeptUnsynced = true, &due
			w.st.opts.Hooks.Landed = func(storage.Landing, storage.Landed) { told++ }
			w.st.opts.NoteClosed = func() { closed++ }
			file := filepath.Join(w.st.root, filepath.FromSlash(c.rel))
			d, err := putBackPartLand(w, storage.Landing{Writes: c.writes}, func() {
				if c.back != "" {
					w.write(file, c.back, 0o644)
				} else if err := os.Remove(file); err != nil {
					t.Error(err)
				}
			})
			if !errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrChanged) || !pagefiles.WrittenAnyway(err) ||
				!slices.Equal(d.Written, c.left) || d.Version != "" || w.commits() != "2" || !due || told != 0 {
				t.Errorf("%+v, %v, %s commits, due %v, told %d; want ErrPutBack, %q left, due a sync", d, err, w.commits(), due, told, c.left)
			}
			head := strings.TrimSpace(w.git.RunGit("rev-parse", "HEAD").Stdout)
			if said := fmt.Sprint(err); !strings.Contains(said, "told: "+c.rel+";") ||
				!strings.Contains(said, head) || strings.Contains(said, storage.ErrNotCommitted.Error()) {
				t.Errorf("says %q, want it to name %s and the commit %s made", said, c.rel, head)
			}
			if got, _ := os.ReadFile(file); string(got) != c.back {
				t.Errorf("%s is %q, want it as the hand left it", c.rel, got)
			}
			if by := gitstoreDraftWriter(w.drafts, w.st.root, c.rel); by != "" {
				t.Errorf("the hand's text is %s's draft", by)
			}
			if lines, err := SavedLines(w.st.root); err != nil || closed != 1 || len(lines) != 1 ||
				lines[0].Made != head || lines[0].Head != strings.TrimSpace(w.git.RunGit("rev-parse", "HEAD^").Stdout) {
				t.Errorf("the saved note has %+v, %v, closed %d times; want one line, closed with the commit %s made", lines, err, closed, head)
			}
		})
	}
}

// A text that lay there already (Also) and was put back is no save either.
func TestGitstoreACommitWithoutADraftPutBackIsNoSave(t *testing.T) {
	t.Parallel()
	w, text := newLockWaitWiki(t), putBackPartText
	file := filepath.Join(w.st.root, "main", "a.md")
	w.write(file, text, 0o644)
	_, err := putBackPartLand(w, storage.Landing{Also: []string{"main/a.md"}, Writes: []storage.Write{{Rel: "main/n.md", Text: &text}}},
		func() { w.write(file, "# A\n", 0o644) })
	if !errors.Is(err, storage.ErrPutBack) || !strings.Contains(err.Error(), "told: main/a.md;") || w.commits() != "2" {
		t.Errorf("%v, %s commits; want ErrPutBack of main/a.md", err, w.commits())
	}
}

// Files changed by hand once the commit has them as saved are a save all the
// same; where git can't say what the commit holds, they are none.
func TestGitstoreAHandAfterTheCommitAsksGitWhatItHolds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		removes, fails bool
	}{"texts": {}, "a removal": {removes: true}, "git can't say": {fails: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, asked := newLockWaitWiki(t), 0
			writes := putBackPartTwo()
			if c.removes {
				writes = []storage.Write{{Rel: "main/a.md"}}
			}
			w.alter(func(args []string, r gitrepo.Result) gitrepo.Result {
				if slices.Contains(args, "commit") {
					if err := os.MkdirAll(filepath.Join(w.st.root, "main"), 0o755); err != nil { // emptied by the removal
						t.Error(err)
					}
					w.write(filepath.Join(w.st.root, "main", "a.md"), "by hand", 0o644)
				}
				if slices.Contains(args, "ls-tree") {
					asked++
					if c.fails {
						return gitrepo.Result{Code: 128, Stderr: "fatal"}
					}
				}
				return r
			})
			d, err := w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: writes})
			if errors.Is(err, storage.ErrPutBack) != c.fails || (err == nil) == c.fails || (d.Version != "") == c.fails || asked != 1 {
				t.Errorf("%+v, %v, asked %d times; want a save unless git can't say", d, err, asked)
			}
		})
	}
}

// A save nobody disturbed asks git nothing more: the commands it runs.
func TestGitstoreASaveRunsNoGitForTheCheck(t *testing.T) {
	t.Parallel()
	w := newLockWaitWiki(t)
	var ran []string
	w.alter(func(args []string, r gitrepo.Result) gitrepo.Result {
		for _, a := range args {
			if a[0] != '-' {
				ran = append(ran, a)
				break
			}
		}
		return r
	})
	_, err := w.st.Land(context.Background(), storage.Landing{User: "alice", Message: "Save", Writes: putBackPartTwo()})
	if want := []string{"check-ignore", "add", "diff", "commit", "log"}; err != nil || !slices.Equal(ran, want) {
		t.Errorf("%v, ran %q; want %q", err, ran, want)
	}
}
