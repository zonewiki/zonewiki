package spacerepo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
)

// repoOfFiles: a space's repository made of the files a.md and b.md.
func repoOfFiles(t *testing.T) Repo {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"a.md", "b.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := MakeSpaceRepo(dir, "a", 1700000000, makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	return Repo{Repo: gitrepo.Repo{Dir: dir}}
}

// repoLongPaths: names of no file, n of them, 100 bytes each.
func repoLongPaths(n int) []string {
	paths := make([]string, n)
	for i := range paths {
		paths[i] = fmt.Sprintf("none/%095d", i)
	}
	return paths
}

// Git runs with the repository's environment, the call's own beside it,
// what it is handed on its input, and the time limit of the call.
func TestRepoRunGitEnvInputAndLimit(t *testing.T) {
	t.Parallel()
	r := repoOfFiles(t)
	r.Env = []string{"TZ=Asia/Tokyo"}
	if res := r.RunGit("log", "-1", "--date=format-local:%z", "--format=%ad"); res.Code != 0 || res.Stdout != "+0900\n" {
		t.Errorf("%+v, want the repository's timezone", res)
	}
	index := []string{"GIT_INDEX_FILE=" + filepath.Join(t.TempDir(), "index")}
	if res := r.RunGitEnv(time.Minute, "", index, "ls-files"); res.Code != 0 || res.Stdout != "" {
		t.Errorf("%+v, want the call's own index, which is empty", res)
	}
	if res := r.RunGitIn(time.Minute, "a.md\n", "hash-object", "--stdin-paths"); res.Code != 0 || len(strings.TrimSpace(res.Stdout)) != 40 {
		t.Errorf("%+v, want the id of the file named on the input", res)
	}
	if res := r.RunGitFor(50*time.Millisecond, "-c", "alias.hang=!sleep 5", "hang"); res.Code != 124 {
		t.Errorf("%+v, want a hung git ended at its limit", res)
	}
}

// RunGitPaths hands git a short list and one too long for arguments; none
// is no call of git, for which it would mean every file.
func TestRepoRunGitPaths(t *testing.T) {
	t.Parallel()
	for _, more := range []int{0, history.PathArgsCount} {
		r := repoOfFiles(t)
		paths := []string{"b.md"}
		for i := range more {
			paths = append(paths, fmt.Sprintf("more-%03d.md", i))
		}
		for _, name := range append(paths, "a.md") {
			if err := os.WriteFile(filepath.Join(r.Dir, name), []byte("changed\n"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		if res := r.RunGitPaths(nil, "add"); res != (gitrepo.Result{}) {
			t.Fatalf("no paths: %+v, want git not run", res)
		}
		if res := r.RunGitPaths(paths, "add"); res.Code != 0 {
			t.Fatalf("%d paths: %+v", len(paths), res)
		}
		if res := r.RunGit("diff", "--cached", "--name-only"); res.Stdout != strings.Join(paths, "\n")+"\n" {
			t.Errorf("%d paths: staged %.200q, want them alone", len(paths), res.Stdout)
		}
	}
}

// RunGitShares runs git once a share: the outputs one after the other, up
// to the first failure; with no paths once, on everything.
func TestRepoRunGitShares(t *testing.T) {
	t.Parallel()
	r := repoOfFiles(t)
	paths := append(append([]string{"a.md"}, repoLongPaths(2*history.PathShare/100)...), "b.md")
	if res := r.RunGitShares(paths, "ls-files"); res.Code != 0 || res.Stdout != "a.md\nb.md\n" {
		t.Errorf("%+v, want a.md from the first share and b.md from the last", res)
	}
	if res := r.RunGitShares(paths, "ls-files", "--error-unmatch"); res.Code == 0 || strings.Contains(res.Stdout, "b.md") {
		t.Errorf("code %d, %q: want the first share's failure and the last share not run", res.Code, res.Stdout)
	}
	if res := r.RunGitShares(nil, "ls-files"); res.Code != 0 || res.Stdout != ".gitignore\na.md\nb.md\n" {
		t.Errorf("no paths: %+v, want every file", res)
	}
}

// What the repository says of its history changes nothing of what
// HistoryGit's arguments read: a user's commit is found behind a replace
// ref, a mailmap and an output encoding.
func TestHistoryGitReadsTheHistoryAsItIs(t *testing.T) {
	t.Parallel()
	for name, hide := range map[string]func(r Repo, sha string) []string{
		"a replace ref": func(r Repo, sha string) []string {
			return []string{"replace", sha, strings.TrimSpace(r.RunGit("commit-tree", "-m", "Copy", sha+"^{tree}").Stdout)}
		},
		"a mailmap": func(r Repo, _ string) []string {
			id := r.RunGitIn(time.Minute, "Maria <maria@example.org> <maria@zone>\n", "hash-object", "-w", "--stdin")
			return []string{"config", "mailmap.blob", strings.TrimSpace(id.Stdout)}
		},
		"an output encoding": func(Repo, string) []string { return []string{"config", "i18n.logOutputEncoding", "UTF-16"} },
	} {
		r := repoOfFiles(t)
		if res := r.RunGit("commit", "-q", "--allow-empty", "--author=maria <maria@zone>", "-m", "Hers"); res.Code != 0 {
			t.Fatal(res.Stderr)
		}
		sha := strings.TrimSpace(r.RunGit("rev-parse", "HEAD").Stdout)
		if res := r.RunGit(hide(r, sha)...); res.Code != 0 {
			t.Fatalf("%s: %s", name, res.Stderr)
		}
		git, err := HistoryGit(r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if res := r.RunGit(append(git, "log", "--author=@zone>", "--format=%H")...); res.Stdout != sha+"\n" {
			t.Errorf("%s hides a user's commit: %+v", name, res)
		}
	}
}
