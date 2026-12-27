package spacerepo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
)

// makeRepoRun: SpaceRepoRun running real git in dir.
func makeRepoRun(dir string) SpaceRepoRun {
	return SpaceRepoRun{Git: func(env []string, args ...string) gitrepo.Result {
		return gitrepo.Repo{Dir: dir, Env: env}.Run(context.Background(), gitrepo.Call{Timeout: time.Minute}, args...)
	}}
}

func makeRepoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	res := makeRepoRun(dir).Git(nil, args...)
	if res.Code != 0 {
		t.Fatalf("git %v: %s", args, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout)
}

func TestMakeSpaceRepoFirstCommitTrailer(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a")
	sha, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir))
	if err != nil {
		t.Fatal(err)
	}
	if got := makeRepoGit(t, dir, "rev-parse", "HEAD"); got != sha {
		t.Fatalf("sha %q, HEAD %q", sha, got)
	}
	body := makeRepoGit(t, dir, "log", "-1", "--format=%an|%ct|%B")
	if !strings.HasPrefix(body, history.OwnName+"|1700000000|") || !strings.Contains(body, history.SpaceTrailerKey+": a") {
		t.Fatalf("first commit: %q", body)
	}
	if got, want := makeRepoGit(t, dir, "log", "-1", "--format=%cn|%ce|%cd|%s", "--date=raw"),
		history.OwnName+"|zonewiki@localhost|1700000000 +0000|"+commitwords.SpaceHistoryStarted.Words(); got != want {
		t.Errorf("committer and subject %q, want %q", got, want)
	}
}

// The exclude rules are set before the first commit: Zonewiki's own
// folder and a write's temp files in the folder stay out of it.
func TestMakeSpaceRepoExcludesState(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, rel := range []string{people.StateDirName + "/config", "p.md"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	if got := makeRepoGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md" {
		t.Errorf("committed: %q, want Zonewiki's folder left out", got)
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); err != nil || !strings.Contains(string(b), atomicfile.TempGlob) {
		t.Errorf("exclude rules %q (%v), want the temp files' %q", b, err, atomicfile.TempGlob)
	}
}

// One key at one time makes one sha, in any folder: nothing of the folder
// or the run goes into the first commit.
func TestMakeSpaceRepoSameShaAgain(t *testing.T) {
	t.Parallel()
	var shas []string
	for range 2 {
		dir := filepath.Join(t.TempDir(), "a")
		sha, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir))
		if err != nil {
			t.Fatal(err)
		}
		shas = append(shas, sha)
	}
	if shas[0] != shas[1] {
		t.Errorf("two shas for one key at one time: %q", shas)
	}
}

func TestMakeSpaceRepoKeepsFilesInPlace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.md"), []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("mine\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(b) != "mine\n" {
		t.Fatalf(".gitignore: %q", b)
	}
	if got := makeRepoGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md" {
		t.Fatalf("committed: %q", got)
	}
}

func TestMakeSpaceRepoTwoKeysTwoHashes(t *testing.T) {
	t.Parallel()
	var shas []string
	for _, key := range []string{"a", "b"} {
		dir := filepath.Join(t.TempDir(), key)
		sha, err := MakeSpaceRepo(dir, key, 1700000000, makeRepoRun(dir))
		if err != nil {
			t.Fatal(err)
		}
		shas = append(shas, sha)
	}
	if shas[0] == shas[1] {
		t.Fatalf("one sha for two keys: %s", shas[0])
	}
}

func TestMakeSpaceRepoWithoutGitFolderOnly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a")
	sha, err := MakeSpaceRepo(dir, "a", 1, SpaceRepoRun{})
	if err != nil || sha != "" {
		t.Fatalf("sha %q, err %v", sha, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Fatalf(".git: %v", err)
	}
}

func TestMakeSpaceRepoRefuses(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	_, err := MakeSpaceRepo(filepath.Join(file, "a"), "a", 1, SpaceRepoRun{})
	if e, ok := err.(*RepoMakeError); !ok || e.Kind != "folder" {
		t.Fatalf("a folder under a file: %v", err)
	}
	dir := filepath.Join(t.TempDir(), "a")
	empty := SpaceRepoRun{Git: func([]string, ...string) gitrepo.Result { return gitrepo.Result{} }}
	_, err = MakeSpaceRepo(dir, "a", 1, empty)
	if e, ok := err.(*RepoMakeError); !ok || e.Kind != "git" {
		t.Fatalf("an empty answer to rev-parse: %v", err)
	}
	noInit := SpaceRepoRun{Git: func([]string, ...string) gitrepo.Result { return gitrepo.Result{Code: 128, Stderr: "no room\n"} }}
	_, err = MakeSpaceRepo(filepath.Join(t.TempDir(), "a"), "a", 1, noInit)
	if e, ok := err.(*RepoMakeError); !ok || e.Kind != "init" || e.Cause == nil || e.Cause.Error() != "no room" {
		t.Fatalf("git init failing: %v", err)
	}
	dir = t.TempDir() // a .gitignore that can't be looked at isn't one there
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	_, err = MakeSpaceRepo(dir, "a", 1, SpaceRepoRun{})
	if _, closed := os.Lstat(filepath.Join(dir, ".gitignore")); !os.IsPermission(closed) {
		t.Skip("permissions aren't enforced here (root)")
	}
	if e, ok := err.(*RepoMakeError); !ok || e.Kind != "folder" {
		t.Errorf("a .gitignore that can't be looked at: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil || makeRepoGit(t, dir, "ls-files") != ".gitignore" {
		t.Errorf("made again: %v, without its .gitignore", err)
	}
}

// Git's template is left out: no sample hooks and no description beside
// the repository's own files, whose exclude rules and attributes are
// written still.
func TestMakeSpaceRepoLeavesTheTemplateOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"hooks", "description"} {
		if _, err := os.Lstat(filepath.Join(dir, ".git", name)); !os.IsNotExist(err) {
			t.Errorf(".git/%s of a new repository: %v, want none", name, err)
		}
	}
	for _, name := range []string{"exclude", "attributes"} {
		if b, err := os.ReadFile(filepath.Join(dir, ".git", "info", name)); err != nil || len(b) == 0 {
			t.Errorf(".git/info/%s: %q, %v", name, b, err)
		}
	}
}

// The repository's config names Zonewiki as its committer, and no hook
// (from the host's git template) runs at its first commit.
func TestMakeSpaceRepoConfigAndNoHooks(t *testing.T) {
	t.Parallel()
	dir, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	run := makeRepoRun(dir)
	git := run.Git
	run.Git = func(env []string, args ...string) gitrepo.Result {
		res := git(env, args...)
		if args[0] == "init" {
			for _, hook := range []string{"pre-commit", "commit-msg", "post-commit"} {
				p := filepath.Join(dir, ".git", "hooks", hook)
				if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
					t.Error(err)
				}
				if err := os.WriteFile(p, []byte("#!/bin/sh\necho "+hook+" >> '"+ran+"'\nexit 1\n"), 0o755); err != nil {
					t.Error(err)
				}
			}
		}
		return res
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, run); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(ran); !os.IsNotExist(err) {
		t.Errorf("hooks ran: %s (%v)", b, err)
	}
	if got := makeRepoGit(t, dir, "config", "--local", "--get-regexp", "^user"); got != "user.email "+history.OwnEmail+"\nuser.name "+history.OwnName {
		t.Errorf("the repository's config names %q", got)
	}
}

// Stopped at any of git's steps it gives an error and no sha, so no caller
// takes the folder for made; made again there it is whole, with one commit.
func TestMakeSpaceRepoStoppedAtEachStep(t *testing.T) {
	t.Parallel()
	for stop := 1; ; stop++ {
		dir, steps := t.TempDir(), 0
		if err := os.WriteFile(filepath.Join(dir, "p.md"), []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
		run := makeRepoRun(dir)
		git := run.Git
		run.Git = func(env []string, args ...string) gitrepo.Result {
			if steps++; steps == stop {
				return gitrepo.Result{Code: 1, Stderr: "stopped"}
			}
			return git(env, args...)
		}
		sha, err := MakeSpaceRepo(dir, "a", 1700000000, run)
		if steps < stop {
			if err != nil || stop < 6 { // init, two of config, add, commit at least
				t.Errorf("%d steps, the last run: %v", steps, err)
			}
			break
		}
		if e, ok := err.(*RepoMakeError); !ok || sha != "" || !strings.Contains(e.Error(), "stopped") {
			t.Errorf("stopped at step %d: sha %q, %v", stop, sha, err)
		}
		if steps != stop {
			t.Errorf("stopped at step %d, git ran on to %d", stop, steps)
		}
		if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
			t.Fatalf("again after a stop at step %d: %v", stop, err)
		}
		if got := makeRepoGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md" {
			t.Errorf("again after a stop at step %d: committed %q", stop, got)
		}
	}
}

// The first commit takes neither what an ignore rule names nor Zonewiki's
// own folder.
func TestMakeSpaceRepoIgnoredFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for rel, text := range map[string]string{".gitignore": "*.mp4\n", "big.mp4": "B", "p.md": "# P\n", people.StateDirName + "/config": "x"} {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	if got, want := makeRepoGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"), ".gitignore\np.md"; got != want {
		t.Errorf("the first commit holds %q, want %q", got, want)
	}
}
