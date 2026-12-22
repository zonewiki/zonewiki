package store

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
	return SpaceRepoRun{Git: func(env []string, args ...string) GitResult {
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
	if !strings.HasPrefix(body, AppName+"|1700000000|") || !strings.Contains(body, history.SpaceTrailerKey+": a") {
		t.Fatalf("first commit: %q", body)
	}
	if got, want := makeRepoGit(t, dir, "log", "-1", "--format=%cn|%ce|%cd|%s", "--date=raw"),
		AppName+"|zonewiki@localhost|1700000000 +0000|"+commitwords.SpaceHistoryStarted.Say(); got != want {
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

// One key at one time makes one sha, in any folder: the format's rerun
// after a kill makes the stage again and finds the same first commits.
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
	empty := SpaceRepoRun{Git: func([]string, ...string) GitResult { return GitResult{} }}
	_, err = MakeSpaceRepo(dir, "a", 1, empty)
	if e, ok := err.(*RepoMakeError); !ok || e.Kind != "git" {
		t.Fatalf("an empty answer to rev-parse: %v", err)
	}
}

// With Ignored the first commit takes what an ignore rule names too, but
// never Zonewiki's own folder; without it, as every other maker has it,
// neither.
func TestMakeSpaceRepoIgnoredFiles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ignored bool
		want    string
	}{{false, ".gitignore\np.md"}, {true, ".gitignore\nbig.mp4\np.md"}} {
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
		run := makeRepoRun(dir)
		run.Ignored = c.ignored
		if _, err := MakeSpaceRepo(dir, "a", 1700000000, run); err != nil {
			t.Fatal(err)
		}
		if got := makeRepoGit(t, dir, "ls-tree", "-r", "--name-only", "HEAD"); got != c.want {
			t.Errorf("ignored %v: %q, want %q", c.ignored, got, c.want)
		}
	}
}
