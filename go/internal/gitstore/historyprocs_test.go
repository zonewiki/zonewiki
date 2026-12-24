package gitstore

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// historyGitCounting: a git first on PATH that writes each run's
// arguments, a line each, to a file, and fails (exit 128, nothing on
// stdout) where one of them is fail ("" for none); runs: the runs since
// the last call.
func historyGitCounting(t *testing.T, fail string) (runs func() []string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	runLog := filepath.Join(bin, "runs")
	script := "#!/bin/sh\necho \"$*\" >> " + runLog + "\n"
	if fail != "" {
		script += "for a in \"$@\"; do [ \"$a\" = " + fail + " ] && { echo 'fatal: failing on purpose' >&2; exit 128; }; done\n"
	}
	script += "exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() []string {
		b, err := os.ReadFile(runLog)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.Remove(runLog); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.FieldsFunc(string(b), func(r rune) bool { return r == '\n' })
	}
}

// A history read of a full id, or of HEAD's line, runs one git: the id
// is handed to git log as it is, resolved only where git failed.
func TestGitstoreHistoryReadRunsOneGit(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	runs := historyGitCounting(t, "")
	reads := map[string]func() error{
		"Change of a full id": func() error { _, err := h.Change(t.Context(), v); return err },
		"Log of a file, Max 1": func() error {
			return h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", Max: 1}, func(storage.Change) bool { return true })
		},
		"Log of a file upto a full id": func() error {
			return h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", Upto: v}, func(storage.Change) bool { return true })
		},
	}
	for name, read := range reads {
		runs()
		if err := read(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := runs(); len(got) != 1 {
			t.Errorf("%s ran %d gits, want 1: %q", name, len(got), got)
		}
	}
}

// Where git's log fails on a commit that is there, a history read is
// git's failure: never ErrNoVersion, never no versions.
func TestGitstoreHistoryReadWhoseLogFailsIsNoMissingVersion(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	historyGitCounting(t, "log")
	reads := map[string]func() error{
		"Change": func() error { _, err := h.Change(t.Context(), v); return err },
		"Log of a file": func() error {
			return h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md"}, func(storage.Change) bool { return true })
		},
		"Log of the wiki": func() error {
			return h.Log(t.Context(), storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { return true })
		},
		"Log upto": func() error {
			return h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", Upto: v}, func(storage.Change) bool { return true })
		},
		"Log after": func() error {
			return h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", After: v}, func(storage.Change) bool { return true })
		},
	}
	for name, read := range reads {
		if err := read(); err == nil || errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("%s with git log failing: %v, want git's failure", name, err)
		}
	}
}

// Where git can't say whether a version has a file (its ls-tree fails,
// every other git answers), reading the file is git's failure, never "not
// in this version", which would read as the version having removed it.
func TestGitstoreTextAtWhoseTreeCantBeListedIsAnError(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	historyGitCounting(t, "ls-tree")
	if text, err := h.TextAt(t.Context(), v, "main/a.md"); err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("TextAt: %q %v, want git's failure", text, err)
	}
}

// Where the log of what was taken away fails while HEAD is read (a git
// timed out on a long history, say), Deleted is git's failure, never
// "nothing was removed".
func TestGitstoreDeletedWhoseLogFailsIsAnError(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	historyGitCounting(t, "--diff-filter=DR")
	if head, err := h.Head(t.Context()); err != nil || head != v {
		t.Fatalf("Head: %q %v, want %s", head, err, v)
	}
	for _, ask := range []storage.DeletedAsk{{In: storage.Whole()}, {In: storage.Whole(), After: v}, {Rel: "main/a.md"}} {
		if err := h.Deleted(t.Context(), ask, func(storage.Removal) bool { return true }); err == nil || errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Deleted(%+v): %v, want git's failure", ask, err)
		}
	}
}

// Where the one git that reads the removals' texts fails, Deleted is git's
// failure and hands out none, never removals each without its text, which a
// caller would keep as what they are.
func TestGitstoreDeletedWhoseTextsCantBeReadIsAnError(t *testing.T) {
	dir, h := historyMovedRepo(t, "alice", "main/p.md")
	historyGitRun(t, dir, "x", time.Now(), "rm", "-q", "main/p.md")
	historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Delete it")
	historyGitCounting(t, "--batch")
	if err := h.Deleted(t.Context(), storage.DeletedAsk{In: storage.Whole(), Texts: true}, func(rm storage.Removal) bool {
		t.Errorf("handed out %s: %q %v", rm.Rel, rm.Text, rm.TextErr)
		return true
	}); err == nil || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("Deleted: %v, want git's failure", err)
	}
}

// Deleted reads the texts of many removals in one git, not one each:
// three cost the gits that one does.
func TestGitstoreDeletedReadsManyTextsInOneGit(t *testing.T) {
	dir, h := historyMovedRepo(t, "alice", "main/a/p.md", "main/b/p.md", "main/c/p.md")
	historyGitRun(t, dir, "x", time.Now(), "rm", "-q", "-r", "main")
	historyGitRun(t, dir, "x", time.Now(), "commit", "-q", "-m", "Delete them")
	runs := historyGitCounting(t, "")
	gits := func(in storage.Scope, want int) int {
		t.Helper()
		runs()
		n := 0
		if err := h.Deleted(t.Context(), storage.DeletedAsk{In: in, Texts: true}, func(rm storage.Removal) bool {
			n++
			if rm.TextErr != nil || rm.Text != "# "+rm.Rel+"\nsome text that stays the same\n" {
				t.Errorf("%s: %q %v", rm.Rel, rm.Text, rm.TextErr)
			}
			return true
		}); err != nil || n != want {
			t.Fatalf("Deleted in %v: %d handed out, %v; want %d", in.Prefixes(), n, err, want)
		}
		return len(runs())
	}
	if one, three := gits(storage.Under("main/a"), 1), gits(storage.Whole(), 3); one != three {
		t.Errorf("one removal's text: %d gits, three's: %d", one, three)
	}
}

// A merge-base that fails with exit 1 and says why (as git's "no" never
// does, and as gitrepo answers a git that couldn't start) isn't "not in
// that line": the Log after a version walks the line then, and where that
// fails too says it couldn't, never ErrNoVersion, so no caller takes it as
// sure.
func TestGitstoreLogAfterWithAMergeBaseFailingWithOneIsNoAnswer(t *testing.T) {
	dir, h, head := historyLinesRepo(t)
	first := storage.Version(historyGitRun(t, dir, "x", time.Now(), "rev-parse", "HEAD~2"))
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	path := os.Getenv("PATH")
	after := func(fail string) (n int, err error) {
		bin := t.TempDir()
		script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in " + fail + ") echo 'fatal: failing on purpose' >&2; exit 1;; esac; done\nexec " + real + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
		err = h.Log(t.Context(), storage.LogAsk{In: storage.Whole(), After: first, Upto: head}, func(storage.Change) bool { n++; return true })
		return n, err
	}
	if n, err := after("merge-base|rev-list"); err == nil || errors.Is(err, storage.ErrNoVersion) || !strings.Contains(err.Error(), "merge-base") {
		t.Errorf("a failing merge-base (exit 1, an error said) answered %d versions, %v as sure", n, err)
	}
	if n, err := after("merge-base"); n != 2 || err != nil {
		t.Errorf("a failing merge-base, the line walked: %d versions, %v, want the 2 after the first", n, err)
	}
}

// A full id of a tree or a blob, handed git unresolved, is no version
// (ErrNoVersion) to a log and to Change, never an empty log: git's log of
// a tree walks no commit and exits 0.
func TestGitstoreHistoryReadOfANonCommitIdIsNoVersion(t *testing.T) {
	t.Parallel()
	dir, h, v := historyLinesRepo(t)
	for _, of := range []string{"^{tree}", ":main/b.md"} {
		id := storage.Version(historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+of))
		for _, ask := range []storage.LogAsk{
			{Rel: "main/b.md", Upto: id},
			{Rel: "main/b.md", Upto: id, Max: 1, Lines: true},
			{In: storage.Whole(), Upto: id},
			{In: storage.Whole(), Before: id},
			{In: storage.Whole(), After: id},
		} {
			if err := h.Log(t.Context(), ask, func(storage.Change) bool { return true }); !errors.Is(err, storage.ErrNoVersion) {
				t.Errorf("Log(%+v) of %s: %v, want ErrNoVersion", ask, of, err)
			}
		}
		if c, err := h.Change(t.Context(), id); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Change of %s: %+v %v, want ErrNoVersion", of, c, err)
		}
	}
}
