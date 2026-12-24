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
// the hook events' after the others, sync's key after the base's; and
// neither a Repo's nor a call's own environment drops one or puts another
// in its place, nor keeps a GIT_CONFIG_PARAMETERS, which git would read
// after them.
func TestBaseEnvCountMatchesPairs(t *testing.T) {
	base := map[string]string{
		"GIT_CONFIG_COUNT":   fmt.Sprint(10 + len(hookEvents)),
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
		"GIT_CONFIG_KEY_6":   "commit.gpgSign",
		"GIT_CONFIG_VALUE_6": "false",
		"GIT_CONFIG_KEY_7":   "tag.gpgSign",
		"GIT_CONFIG_VALUE_7": "false",
		"GIT_CONFIG_KEY_8":   "log.showSignature",
		"GIT_CONFIG_VALUE_8": "false",
		"GIT_CONFIG_KEY_9":   "init.defaultRefFormat",
		"GIT_CONFIG_VALUE_9": "files",
	}
	for i, e := range hookEvents {
		base[fmt.Sprintf("GIT_CONFIG_KEY_%d", 10+i)] = "hook." + e + ".enabled"
		base[fmt.Sprintf("GIT_CONFIG_VALUE_%d", 10+i)] = "false"
	}
	n := 10 + len(hookEvents)
	synced := map[string]string{"GIT_CONFIG_COUNT": fmt.Sprint(n + 1), fmt.Sprintf("GIT_CONFIG_KEY_%d", n): "core.fsync", fmt.Sprintf("GIT_CONFIG_VALUE_%d", n): "pack,derived-metadata,-loose-object,-reference"}
	for _, sync := range []bool{false, true} {
		r := Repo{Dir: repo(t).Dir, Sync: sync, Env: []string{"GIT_CONFIG_KEY_4=core.pager", "GIT_CONFIG_VALUE_4=x", "GIT_CONFIG_PARAMETERS='core.hookspath'='/y'"}}
		env, err := r.env(Call{Env: []string{"GIT_CONFIG_COUNT=0", "GIT_CONFIG_PARAMETERS='core.fsmonitor'='x'"}})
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

// noHooksPlain: git with args in r's folder, without Zonewiki's Repo.env
// but with env added: the control a test of the settings compares with.
func noHooksPlain(t *testing.T, r Repo, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.Dir
	cmd.Env = append(withoutRepoVars(os.Environ()), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// noHooksGpg: r signs its commits and tags and shows signatures in its
// log, with a gpg.program that leaves a mark in marks each time it runs
// ("sign" or "verify") and signs as gpg says it does.
func noHooksGpg(t *testing.T, r Repo, marks string) {
	t.Helper()
	gpg := filepath.Join(t.TempDir(), "gpg")
	body := fmt.Sprintf(`#!/bin/sh
case "$*" in
*--verify*) touch '%[1]s/verify'; exit 0;;
esac
touch '%[1]s/sign'
cat >/dev/null
printf '\n[GNUPG:] SIG_CREATED D 1 8 00 0 X\n' >&2
printf -- '-----BEGIN PGP SIGNATURE-----\n\nx\n-----END PGP SIGNATURE-----\n'
`, marks)
	if err := os.WriteFile(gpg, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, kv := range [][2]string{{"gpg.program", gpg}, {"commit.gpgSign", "true"}, {"tag.gpgSign", "true"}, {"log.showSignature", "true"}} {
		must(t, r, Call{}, "config", kv[0], kv[1])
	}
}

// Of a repository's signing settings, none runs its gpg.program: a commit
// and an annotated tag aren't signed, a log verifies no signature, as a
// plain git does with the same config.
func TestRunSignsNothing(t *testing.T) {
	r, marks := noHooksRepo(t, false)
	noHooksGpg(t, r, marks)
	must(t, r, Call{}, "add", "a.md")
	must(t, r, Call{}, "commit", "-q", "-m", "A")
	must(t, r, Call{}, "tag", "-a", "-m", "T", "t1")
	if got := noHooksMarks(t, marks); len(got) != 0 {
		t.Fatalf("a commit and a tag ran %q", got)
	}
	noHooksPlain(t, r, nil, "commit", "-q", "--allow-empty", "-m", "B")
	if got := noHooksMarks(t, marks); !slices.Contains(got, "sign") {
		t.Fatalf("plain git left %q, no sign: the test notices nothing", got)
	}
	must(t, r, Call{}, "log", "-1")
	if got := noHooksMarks(t, marks); slices.Contains(got, "verify") {
		t.Errorf("a log verified the signed commit: %q", got)
	}
	noHooksPlain(t, r, nil, "log", "-1")
	if got := noHooksMarks(t, marks); !slices.Contains(got, "verify") {
		t.Fatalf("plain git's log left %q, no verify: the test notices nothing", got)
	}
}

// A GIT_CONFIG_PARAMETERS in a Repo's or a call's Env, which git reads
// after GIT_CONFIG_COUNT, doesn't turn the hooks back on, as it does for a
// plain git given the same settings and it.
func TestEnvConfigParametersDontWin(t *testing.T) {
	r, marks := noHooksRepo(t, false)
	params := "GIT_CONFIG_PARAMETERS='core.hookspath'='" + filepath.Join(r.Dir, ".git", "hooks") + "'"
	r.Env = []string{params}
	must(t, r, Call{}, "add", "a.md")
	must(t, r, Call{Env: []string{params}}, "commit", "-q", "-m", "A")
	if got := noHooksMarks(t, marks); slices.Contains(got, "post-commit") {
		t.Fatalf("ran %q", got)
	}
	noHooksPlain(t, r, append(configEnv(basePairs), params), "commit", "-q", "--allow-empty", "-m", "B")
	if got := noHooksMarks(t, marks); !slices.Contains(got, "post-commit") {
		t.Fatalf("plain git left %q, no post-commit: the test notices nothing", got)
	}
}

// A caller's -c or --config-env naming one of the settings, which git
// takes over GIT_CONFIG_COUNT, is refused before git runs; one naming
// another key runs.
func TestArgsCantSetTheSettings(t *testing.T) {
	r, marks := noHooksRepo(t, false)
	hooks := filepath.Join(r.Dir, ".git", "hooks")
	must(t, r, Call{}, "add", "a.md")
	inc := filepath.Join(t.TempDir(), "inc")
	if err := os.WriteFile(inc, []byte("[core]\n\thooksPath = "+hooks+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Each sets core.hooksPath another way; plain git takes every one (below).
	others := [][]string{
		{"-c", "include.path=" + inc},
		{"-c", "INCLUDE.Path=" + inc},
		{"-c", "includeIf.gitdir:/.path=" + inc},
		{"-c", "alias.ci=-c core.hooksPath=" + hooks + " config"},
		{"--git-dir", filepath.Join(r.Dir, ".git"), "-c", "core.hooksPath=" + hooks},
		{"--work-tree", r.Dir, "-c", "core.hooksPath=" + hooks},
		{"--namespace", "n", "-c", "core.hooksPath=" + hooks},
		{"--attr-source", "HEAD", "-c", "core.hooksPath=" + hooks},
		{"-C", r.Dir, "--git-dir", ".git", "--config-env=core.hooksPath=HOME"},
	}
	cases := [][]string{
		{"-c", "core.hooksPath=" + hooks, "commit", "-q", "-m", "A"},
		{"-c", "CORE.HOOKSPATH=" + hooks, "commit", "-q", "-m", "A"},
		{"-C", r.Dir, "-c", "core.fsmonitor", "status"},
		{"--config-env=core.hooksPath=HOME", "commit", "-q", "-m", "A"},
		{"--config-env", "gc.auto=HOME", "status"},
		{"--config-env=include.path=HOME", "status"},
		{"-c", "alias.ci=-c core.hooksPath=" + hooks + " commit", "ci", "-q", "-m", "A"},
		{"-c", "hook.pre-commit.enabled=true", "commit", "-q", "-m", "A"},
		{"-c", "Hook.x.Event=pre-commit", "status"},
		{"-c", "hook.x.command=true", "status"},
		{"--config-env=hook.x.enabled=HOME", "status"},
	}
	for _, o := range others {
		cases = append(cases, append(slices.Clone(o), "commit", "-q", "-m", "A"))
		cmd := append(slices.Clone(o), "config", "core.hooksPath")
		if o[len(o)-2] == "-c" && strings.HasPrefix(o[len(o)-1], "alias.") {
			cmd = append(slices.Clone(o), "ci", "core.hooksPath")
		}
		if got := strings.TrimSpace(noHooksPlain(t, r, append(configEnv(basePairs), "HOME="+hooks), cmd...)); got != hooks {
			t.Errorf("plain git %q gives %q, not %q: the case tests nothing", cmd, got, hooks)
		}
	}
	for _, args := range cases {
		res := r.Run(context.Background(), Call{Timeout: time.Minute}, args...)
		if res.Code == 0 || !strings.Contains(res.Stderr, "Zonewiki's") {
			t.Errorf("%q: %+v", args, res)
		}
		res = r.Stream(context.Background(), Call{Timeout: time.Minute}, func(io.Reader) bool { return false }, args...)
		if res.Code == 0 || !strings.Contains(res.Stderr, "Zonewiki's") {
			t.Errorf("Stream %q: %+v", args, res)
		}
	}
	if got := noHooksMarks(t, marks); len(got) != 0 {
		t.Fatalf("ran %q", got)
	}
	must(t, r, Call{}, "-c", "core.symlinks=false", "rev-parse", "--sq-quote", "-c", "core.hooksPath=x")
	must(t, r, Call{}, "--git-dir", ".git", "-c", "alias.x=!true", "x")
	noHooksPlain(t, r, configEnv(basePairs), "-c", "core.hooksPath="+hooks, "commit", "-q", "-m", "A")
	if got := noHooksMarks(t, marks); !slices.Contains(got, "post-commit") {
		t.Fatalf("plain git left %q, no post-commit: the test notices nothing", got)
	}
}

// noHooksConfigEvents: the config-based hooks the test of them sets, the
// ones a commit, a checkout and an update-ref run.
var noHooksConfigEvents = []string{"pre-commit", "post-commit", "commit-msg", "reference-transaction", "post-checkout"}

// noHooksConfigRepo: a repository with config-based hooks (hook.<name>.event
// and hook.<name>.command) for noHooksConfigEvents, each leaving a mark
// in the folder it returns: in its own config ("repo-<event>") and in the
// file its Env names as GIT_CONFIG_GLOBAL ("global-<event>").
func noHooksConfigRepo(t *testing.T) (Repo, string) {
	t.Helper()
	r, marks := noHooksRepo(t, false)
	global := filepath.Join(t.TempDir(), "gitconfig")
	var conf strings.Builder
	for _, e := range noHooksConfigEvents {
		must(t, r, Call{}, "config", "hook.repo-"+e+".event", e)
		must(t, r, Call{}, "config", "hook.repo-"+e+".command", fmt.Sprintf("touch '%s'", filepath.Join(marks, "repo-"+e)))
		fmt.Fprintf(&conf, "[hook \"global-%s\"]\n\tevent = %[1]s\n\tcommand = touch '%s'\n", e, filepath.Join(marks, "global-"+e))
	}
	if err := os.WriteFile(global, []byte(conf.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	r.Env = []string{"GIT_CONFIG_GLOBAL=" + global}
	return r, marks
}

// Of the config-based hooks a repository's config or the user's names, none
// runs at a commit, a checkout or an update-ref through Run, synced or not;
// a plain git with every other setting (core.hooksPath=/dev/null among
// them) runs each one.
func TestRunSkipsConfigHooks(t *testing.T) {
	for _, sync := range []bool{false, true} {
		r, marks := noHooksConfigRepo(t)
		r.Sync = sync
		for _, args := range [][]string{{"add", "a.md"}, {"commit", "-q", "-m", "A"}, {"checkout", "-q", "-b", "b"}, {"update-ref", "refs/heads/c", "HEAD"}} {
			must(t, r, Call{}, args...)
		}
		if got := noHooksMarks(t, marks); len(got) != 0 {
			t.Errorf("Sync %v: ran %q", sync, got)
		}
		others := slices.DeleteFunc(slices.Clone(basePairs), func(p configPair) bool { return strings.HasPrefix(p.key, "hook.") })
		env := append(configEnv(others), r.Env...)
		for _, args := range [][]string{{"commit", "-q", "--allow-empty", "-m", "B"}, {"checkout", "-q", "-b", "d"}, {"update-ref", "refs/heads/e", "HEAD"}} {
			noHooksPlain(t, r, env, args...)
		}
		got := noHooksMarks(t, marks)
		if len(got) == 0 && !noHooksConfigKnown(t, r) {
			noHooksSkipOld(t, "this git has no config-based hooks: nothing to turn off")
		}
		for _, e := range noHooksConfigEvents {
			for _, want := range []string{"repo-" + e, "global-" + e} {
				if !slices.Contains(got, want) {
					t.Fatalf("plain git left %q, not %s: the test notices nothing", got, want)
				}
			}
		}
	}
}

// noHooksSkipOld skips a test where the git is too old for what it guards,
// but fails it under CI (CI set): CI's tools image has a git new enough, so
// a skip there would leave the guard unchecked unnoticed.
func noHooksSkipOld(t *testing.T, why string) {
	t.Helper()
	if os.Getenv("CI") != "" {
		t.Fatalf("%s, under CI, whose git must have them", why)
	}
	t.Skip(why)
}

// noHooksConfigKnown: whether r's git has config-based hooks, which came
// with its `git hook list`.
func noHooksConfigKnown(t *testing.T, r Repo) bool {
	t.Helper()
	res := r.Run(context.Background(), Call{Timeout: time.Minute}, "hook", "list", "pre-commit")
	return !strings.Contains(res.Stderr, "usage:") && !strings.Contains(res.Stderr, "unknown subcommand")
}

// Every event of hookEvents is turned off (hook.<event>.enabled=false
// among the settings) and no other hook.* key is set; the git under test is
// no newer than the one the list comes from (an event it added would run);
// and where git has a hook list of its own, each one is an event it knows,
// as it doesn't a made-up one.
func TestHookEventsGuard(t *testing.T) {
	var keys []string
	for _, p := range basePairs {
		if strings.HasPrefix(p.key, "hook.") {
			keys = append(keys, p.key+"="+p.value)
		}
	}
	var want []string
	for _, e := range hookEvents {
		want = append(want, "hook."+e+".enabled=false")
	}
	if !slices.Equal(keys, want) {
		t.Errorf("hook settings:\n got  %q\n want %q", keys, want)
	}
	r := repo(t)
	out := must(t, r, Call{}, "version")
	v, ok := gitVersion(out)
	if !ok {
		t.Fatalf("git's version unread: %q", out)
	}
	if v[0] > hookEventsGit[0] || v[0] == hookEventsGit[0] && v[1] > hookEventsGit[1] {
		t.Errorf("%s is newer than git %d.%d, whose hook events hookEvents lists: add the events it added "+
			"(git's hook.c, Documentation/config/hook.adoc and githooks.adoc), then set hookEventsGit", strings.TrimSpace(out), hookEventsGit[0], hookEventsGit[1])
	}
	if !noHooksConfigKnown(t, r) {
		t.Skip("this git has no hook list to check the events against")
	}
	for _, e := range append(slices.Clone(hookEvents), "no-such-event") {
		known := !strings.Contains(r.Run(context.Background(), Call{Timeout: time.Minute}, "hook", "list", e).Stderr, "unknown hook event")
		if known != (e != "no-such-event") {
			t.Errorf("git knows %s: %v", e, known)
		}
	}
}

// A git 2.54, with config-based hooks but no hook.<event>.enabled, is
// refused, as is one whose version can't be read; an older and a newer one,
// as the platforms spell them, aren't.
func TestHooksVersionGuard(t *testing.T) {
	for out, refused := range map[string]bool{
		"git version 2.54.0\n":                 true,
		"git version 2.54.1":                   true,
		"git version 2.54.0.windows.1\n":       true,
		"":                                     true,
		"git 2.56":                             true,
		"git version 2.53.0\n":                 false,
		"git version 2.55.0\n":                 false,
		"git version 2.56.1\n":                 false,
		"git version 2.43.0\n":                 false,
		"git version 2.39.5 (Apple Git-154)\n": false,
		"git version 3.0.0\n":                  false,
	} {
		err := hooksVersionError(out)
		if (err != nil) != refused {
			t.Errorf("%q: %v", out, err)
		}
	}
	if err := hooksVersionError("git version 2.54.1"); err == nil || err.Error() != "git 2.54 runs hooks Zonewiki can't turn off; use 2.55 or later, or 2.53 or earlier" {
		t.Errorf("2.54 says %v", err)
	}
}
