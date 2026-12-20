package router

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
)

// A store whose one file is a task file (a removed private space with
// its tasks alone, ~/alice/old) holds something: its folder is listed
// above the stores, though no page folder's rule takes _tasks; a store
// with nothing at all (~/alice/blank) is not, nor one whose one file is
// put by hand in a folder no rule takes (~/alice/odd: _junk/x.txt).
func TestHoldsTasksAloneListsTheFolder(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	keys := []Key{"main", "~/alice/old", "~/alice/blank", "~/alice/odd"}
	files := map[string]string{"main/a.md": "# A\n", "~/alice/old/_tasks/lists.json": "{}\n", "~/alice/odd/_junk/x.txt": "x\n"}
	for rel, text := range files {
		p := filepath.Join(data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Pages and files in no folder led by "_" but _tasks and _assets: as
	// the wiki's rules, which take no page folder named so.
	rules := storage.NameRules{
		Page: func(slug string) bool { return !strings.HasPrefix(slug, "_") && !strings.Contains(slug, "/_") },
		File: func(rel string) bool {
			return !strings.Contains("/"+rel, "/_") || strings.Contains("/"+rel, "/_tasks/") || strings.Contains("/"+rel, "/_assets/")
		},
	}
	for _, key := range keys {
		dir := filepath.Join(data, filepath.FromSlash(string(key)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		routerGitIn(t, dir, "init", "-q")
	}
	open := func(key Key, prefix string, rules storage.NameRules) (storage.Store, error) {
		dir := filepath.Join(data, filepath.FromSlash(prefix))
		return gitstore.Open(dir, rules, gitstore.Options{Git: routerGit{gitrepo.Repo{Dir: dir}}})
	}
	r := New(routerSpaces, func() []Key { return keys }, open, rules)
	got, err := r.Folders(context.Background(), "~/alice")
	if err != nil || !slices.Equal(got, []string{"~/alice/old"}) {
		t.Errorf("Folders(~/alice): %q, %v; want the store holding a task file alone", got, err)
	}
}
