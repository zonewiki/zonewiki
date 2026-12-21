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
