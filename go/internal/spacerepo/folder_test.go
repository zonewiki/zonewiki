package spacerepo

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
)

// folderGit: git run in dir, looking for its repository as a person's does.
func folderGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	res := gitrepo.Repo{Dir: dir, Find: true}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
	if res.Code != 0 {
		t.Fatalf("git %v: %s", args, res.Stderr)
	}
}

// folderRepo: the Repo of a new folder, with files (by rel) in it.
func folderRepo(t *testing.T, files map[string]string) Repo {
	t.Helper()
	dir := t.TempDir()
	for rel, text := range files {
		path := filepath.Join(dir, rel)
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o777), os.WriteFile(path, []byte(text), 0o666)); err != nil {
			t.Fatal(err)
		}
	}
	return Repo{Repo: gitrepo.Repo{Dir: dir}}
}

// Usable takes what git takes for a repository with a working tree, and
// refuses a .git git doesn't take, even in another repository's folder,
// which git would find instead, and a bare one.
func TestRepoUsable(t *testing.T) {
	t.Parallel()
	fresh := folderRepo(t, nil)
	folderGit(t, fresh.Dir, "init", "-q")
	apart := folderRepo(t, nil)
	folderGit(t, apart.Dir, "init", "-q", "--separate-git-dir="+filepath.Join(t.TempDir(), "repo.git"))
	bare := folderRepo(t, nil)
	folderGit(t, bare.Dir, "clone", "-q", "--mirror", repoOfFiles(t).Dir, bare.GitDir())
	inner := Repo{Repo: gitrepo.Repo{Dir: filepath.Join(fresh.Dir, "wiki")}}
	if err := os.MkdirAll(inner.GitDir(), 0o777); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		r    Repo
		want string // the refusal's words, "": none
	}{
		"one with commits":                 {repoOfFiles(t), ""},
		"one without":                      {fresh, ""},
		"a .git file naming one":           {apart, ""},
		"an empty .git in another's":       {inner, "is there but git takes it for no repository"},
		"a .git file naming none":          {folderRepo(t, map[string]string{".git": "gitdir: gone\n"}), "is there but git takes it for no repository"},
		"a mirror, which has no work tree": {bare, "is a bare repository"},
	} {
		if err := c.r.Usable(); (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
}

// OuterRepo refuses a folder in another repository's working tree unless
// that one ignores it, whatever characters its name has; a check-ignore
// that fails is no word that it does, and a git out of time none that no
// repository is there, nor one that can't read the repository there.
func TestRepoOuterRepo(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ignore, folder string
		breaks         bool   // the outer index, which check-ignore reads
		want           string // the refusal's words after the outer folder, "": none
	}{
		"not ignored":                  {"", "docs/wiki", false, ", which doesn't ignore it"},
		"ignored":                      {"docs/wiki/\n", "docs/wiki", false, ""},
		"the one above ignored":        {"docs/\n", "docs/wiki", false, ""},
		"check-ignore that fails":      {"docs/\n", "docs/wiki", true, ", and whether that one ignores it can't be told"},
		"glob characters, ignored":     {`docs/a\*b\?\[c]\\d/`, `docs/a*b?[c]\d`, false, ""},
		"glob characters, not ignored": {"docs/axb/\n", "docs/a*b", false, ", which doesn't ignore it"},
		"a : in front, ignored":        {"/:wiki/\n", ":wiki", false, ""},
	} {
		outer := folderRepo(t, map[string]string{".gitignore": c.ignore, c.folder + "/p.md": "# P\n"})
		folderGit(t, outer.Dir, "init", "-q")
		if c.breaks {
			if err := os.WriteFile(filepath.Join(outer.GitDir(), "index"), []byte("no index"), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		err := Repo{Repo: gitrepo.Repo{Dir: filepath.Join(outer.Dir, c.folder)}}.OuterRepo(history.GitTimeout)
		if (err != nil) != (c.want != "") || err != nil && !strings.Contains(err.Error(), "is inside the git repository "+outer.Dir+c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
		if err := outer.OuterRepo(history.GitTimeout); err != nil {
			t.Errorf("%s: the repository's own folder: %v", name, err)
		}
	}
	alone := folderRepo(t, nil)
	if err := alone.OuterRepo(history.GitTimeout); err != nil {
		t.Errorf("a folder in no repository: %v", err)
	}
	broken := folderRepo(t, map[string]string{"wiki/p.md": "# P\n"})
	folderGit(t, broken.Dir, "init", "-q")
	inner := Repo{Repo: gitrepo.Repo{Dir: filepath.Join(broken.Dir, "wiki")}}
	inGit := Repo{Repo: gitrepo.Repo{Dir: filepath.Join(broken.GitDir(), "objects")}}
	if err := inGit.OuterRepo(history.GitTimeout); err != nil {
		t.Errorf("a folder in a .git, no working tree: %v", err)
	}
	if err := os.WriteFile(filepath.Join(broken.GitDir(), "config"), []byte("[core\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := inner.OuterRepo(history.GitTimeout); err == nil || !strings.Contains(err.Error(), "can't be told (git ended with 128: ") {
		t.Errorf("in a repository whose config is broken: %v", err)
	}
	if err := alone.OuterRepo(time.Nanosecond); err == nil || !strings.Contains(err.Error(), "can't be told (git ended with 124: git timed out") {
		t.Errorf("a git out of time: %v", err)
	}
}

// NoCommit: HEAD's branch has no commit, said in the log only where the
// repository has commits elsewhere; refs kept in no files are asked of git.
// Not in parallel: it reads the log.
func TestRepoNoCommit(t *testing.T) {
	other := repoOfFiles(t)
	folderGit(t, other.Dir, "symbolic-ref", "HEAD", "refs/heads/other")
	empty := folderRepo(t, map[string]string{"a.md": "# A\n"})
	folderGit(t, empty.Dir, "init", "-q")
	folderGit(t, empty.Dir, "add", "a.md")
	cases := map[string]struct {
		r    Repo
		none bool
		said string
	}{
		"a branch with commits":              {repoOfFiles(t), false, ""},
		"one without, the commits elsewhere": {other, true, "HEAD in " + other.Dir + " names a branch without a commit (refs/heads/other)"},
		"no commit yet, a file added":        {empty, true, ""},
	}
	if table := folderRepo(t, nil); table.RunGit("init", "-q", "--ref-format=reftable").Code == 0 { // git 2.45 on
		folderGit(t, table.Dir, "-c", "user.name=Ann", "-c", "user.email=ann@example.org", "commit", "-q", "--allow-empty", "-m", "First")
		cases["refs in a reftable"] = struct {
			r    Repo
			none bool
			said string
		}{table, false, ""}
	}
	for name, c := range cases {
		said := plaintest.StderrOf(t, func() {
			if none := c.r.NoCommit(context.Background(), time.Minute); none != c.none {
				t.Errorf("%s: no commit: %v, want %v", name, none, c.none)
			}
		})
		if (said == "") != (c.said == "") || !strings.Contains(said, c.said) {
			t.Errorf("%s: the log says %q, want %q", name, said, c.said)
		}
	}
}
