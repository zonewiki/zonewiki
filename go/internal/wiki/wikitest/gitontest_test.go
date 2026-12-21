package wikitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// storetest.GitOn on a New wiki: each store (main, dev once a space) and
// each key it is given made a repository of its pages and listed as the
// format's, a write then committed in its space's repository; called
// again, it makes nothing anew. On a wiki kept whole, its one repository
// at the top.
func TestGitOnMakesEachStoreAListedRepository(t *testing.T) {
	OnDiskOnly(t, "repositories in the wiki's folders")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := New(t, map[string]string{"main/a": "# A\n", "dev/x": "# X\n"})
	WithGroups(t, wk, nil, "alice:dev")
	storetest.GitOn(t, wk.Store, "ops")
	data := wk.Store.Cfg.Data
	list, err := os.ReadFile(filepath.Join(data, people.StateDirName, store.ReposListName))
	if err != nil {
		t.Fatal(err)
	}
	for key, file := range map[string]string{"main": "a.md", "dev": "x.md", "ops": ".gitignore"} {
		if got := gitOnGit(t, data, key, "ls-files"); !strings.Contains(got, file) {
			t.Errorf("%s's first commit holds %q: want %s", key, got, file)
		}
		if !strings.Contains(string(list), "\n"+key+"\t"+store.RepoByFormat+"\t") && !strings.HasPrefix(string(list), key+"\t"+store.RepoByFormat+"\t") {
			t.Errorf("%s isn't listed as the format's: %q", key, list)
		}
	}
	b := "# B\n"
	LandTexts(t, wk, "alice", "Save", map[string]*string{"main/b.md": &b})
	if got := gitOnGit(t, data, "main", "rev-list", "--count", "HEAD"); got != "2" {
		t.Errorf("main's commits after a write: %s, want 2", got)
	}
	storetest.GitOn(t, wk.Store)
	if got := gitOnGit(t, data, "main", "rev-list", "--count", "HEAD"); got != "2" {
		t.Errorf("main's commits after GitOn again: %s, want 2", got)
	}

	old := oneStoreWiki(t, map[string]string{"a": "# A\n"})
	storetest.GitOn(t, old.Store)
	if got := gitOnGit(t, old.Store.Cfg.Data, "", "rev-list", "--count", "HEAD"); got != "1" {
		t.Errorf("a wiki kept whole: %s commits at its top, want 1", got)
	}
}

// gitOnGit: git's output, trimmed, run in the folder key of the wiki's
// folder data; the test fails where git does.
func gitOnGit(t *testing.T, data, key string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(data, key)}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s: %v: %s", args[0], key, err, out)
	}
	return strings.TrimSpace(string(out))
}
