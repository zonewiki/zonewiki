package gitrepo

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// noHooksEvery: the hooks a status, an add and a commit could run.
var noHooksEvery = []string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"reference-transaction", "post-index-change", "pre-auto-gc"}

// noHooksRepo: a repository whose hooks (in .git/hooks, or with folder in a
// folder its config names as core.hooksPath) and whose core.fsmonitor
// command each leave a mark in the folder it returns, and a file to commit.
func noHooksRepo(t *testing.T, folder bool) (Repo, string) {
	t.Helper()
	r := repo(t)
	marks := t.TempDir()
	hooks := filepath.Join(r.Dir, ".git", "hooks")
	if folder {
		hooks = t.TempDir()
		must(t, r, Call{}, "config", "core.hooksPath", hooks)
	}
	if err := os.MkdirAll(hooks, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, h := range noHooksEvery {
		body := fmt.Sprintf("#!/bin/sh\ntouch '%s'\n", filepath.Join(marks, h))
		if err := os.WriteFile(filepath.Join(hooks, h), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	must(t, r, Call{}, "config", "core.fsmonitor", fmt.Sprintf("touch '%s'; false", filepath.Join(marks, "fsmonitor")))
	must(t, r, Call{}, "config", "user.name", "T")
	must(t, r, Call{}, "config", "user.email", "t@example.com")
	if err := os.WriteFile(filepath.Join(r.Dir, "a.md"), []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return r, marks
}

// noHooksMarks: the marks left in marks.
func noHooksMarks(t *testing.T, marks string) []string {
	t.Helper()
	entries, err := os.ReadDir(marks)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// noHooksControl: the same status and commit by a git without Zonewiki's
// environment leave marks, so that a test finding none notices something.
func noHooksControl(t *testing.T, r Repo, marks string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(r.Dir, "b.md"), []byte("# B\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"status"}, {"add", "b.md"}, {"commit", "-q", "-m", "B"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.Dir
		cmd.Env = withoutRepoVars(os.Environ())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	got := noHooksMarks(t, marks)
	for _, want := range []string{"fsmonitor", "pre-commit", "post-commit"} {
		if !slices.Contains(got, want) {
			t.Fatalf("plain git left marks %q, not %s: the test notices nothing", got, want)
		}
	}
}

// Of what a repository's config or hooks name, nothing runs at a status,
// an add or a commit through Run: no hook, in .git/hooks or the folder
// core.hooksPath names, and no core.fsmonitor command.
func TestRunSkipsHooksAndFsmonitor(t *testing.T) {
	noHooksRun(t, false)
}

// The same for a Repo that syncs: its settings come on top of the base's.
func TestSyncRunSkipsHooksAndFsmonitor(t *testing.T) {
	noHooksRun(t, true)
}

func noHooksRun(t *testing.T, sync bool) {
	for _, folder := range []bool{false, true} {
		t.Run(fmt.Sprintf("hooksPath %v", folder), func(t *testing.T) {
			r, marks := noHooksRepo(t, folder)
			r.Sync = sync
			for _, args := range [][]string{{"status"}, {"add", "a.md"}, {"commit", "-q", "-m", "A"}, {"status"}} {
				must(t, r, Call{}, args...)
			}
			if got := noHooksMarks(t, marks); len(got) != 0 {
				t.Errorf("Sync %v: ran %q", sync, got)
			}
			noHooksControl(t, r, marks)
		})
	}
}

// Stream runs git as Run does: a commit and a status through it run no hook
// and no fsmonitor either.
func TestStreamSkipsHooks(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, marks := noHooksRepo(t, false)
		r.Sync = sync
		must(t, r, Call{}, "add", "a.md")
		for _, args := range [][]string{{"commit", "-q", "-m", "A"}, {"status"}} {
			res := r.Stream(context.Background(), Call{Timeout: time.Minute}, func(out io.Reader) bool {
				_, _ = io.ReadAll(out)
				return false
			}, args...)
			if res.Code != 0 {
				t.Fatalf("git %v: %+v", args, res)
			}
		}
		if got := noHooksMarks(t, marks); len(got) != 0 {
			t.Errorf("Sync %v: ran %q", sync, got)
		}
		noHooksControl(t, r, marks)
	}
}

// The settings' count is their number and each one's index its place,
// sync's key after the base's; and neither a Repo's nor a call's own
// environment drops one or puts another in its place.
func TestBaseEnvCountMatchesPairs(t *testing.T) {
	base := map[string]string{
		"GIT_CONFIG_COUNT":   "6",
		"GIT_CONFIG_KEY_0":   "maintenance.autoDetach",
		"GIT_CONFIG_VALUE_0": "false",
		"GIT_CONFIG_KEY_1":   "gc.autoDetach",
		"GIT_CONFIG_VALUE_1": "false",
		"GIT_CONFIG_KEY_2":   "gc.auto",
		"GIT_CONFIG_VALUE_2": "0",
		"GIT_CONFIG_KEY_3":   "maintenance.auto",
		"GIT_CONFIG_VALUE_3": "false",
		"GIT_CONFIG_KEY_4":   "core.hooksPath",
		"GIT_CONFIG_VALUE_4": "/dev/null",
		"GIT_CONFIG_KEY_5":   "core.fsmonitor",
		"GIT_CONFIG_VALUE_5": "false",
	}
	synced := map[string]string{"GIT_CONFIG_COUNT": "7", "GIT_CONFIG_KEY_6": "core.fsync", "GIT_CONFIG_VALUE_6": "all"}
	for _, sync := range []bool{false, true} {
		r := Repo{Dir: t.TempDir(), Sync: sync, Env: []string{"GIT_CONFIG_KEY_4=core.pager", "GIT_CONFIG_VALUE_4=x"}}
		env, err := r.env(Call{Env: []string{"GIT_CONFIG_COUNT=0"}})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{} // as os/exec takes it: the last of a name
		for _, kv := range env {
			if k, v, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "GIT_CONFIG_") {
				got[k] = v
			}
		}
		want := base
		if sync {
			want = map[string]string{}
			for k, v := range base {
				want[k] = v
			}
			for k, v := range synced {
				want[k] = v
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("Sync %v:\n got  %v\n want %v", sync, got, want)
		}
	}
}
