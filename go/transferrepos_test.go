package main

import (
	"os"
	"path/filepath"
	"testing"
)

// transferReposTree: a folder with the given files, HEAD naming a branch.
func transferReposTree(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		body := "{}"
		if filepath.Base(p) == "HEAD" {
			body = "ref: refs/heads/main\n"
		}
		if err := os.WriteFile(p, []byte(body), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// An export takes the users' files of the wiki's one repository from
// where Zonewiki keeps them today (.zone/watch/, .zone/seen/), into the
// archive's wiki/.zone/: nothing a user kept is lost on the way to
// repositories a space.
func TestTransferReposUsersFilesFromWhereTheyAre(t *testing.T) {
	wk := importFolder(t)
	data := wk.Store.Cfg.Data
	for _, name := range []string{".zone/watch/alice.json", ".zone/seen/alice.json", ".zone/watch/bob.json"} {
		p := filepath.Join(data, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(`{"watch":{"a":1}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repos, err := exportRepos(wk)
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 1 || repos[0].folder != "" || repos[0].dir != data {
		t.Fatalf("repos = %+v", repos)
	}
	clone := t.TempDir()
	if n, err := exportUserFiles(wk, filepath.Join(clone, repos[0].folder), []string{"alice", "bob"}); err != nil || n != 2 {
		t.Fatalf("%d users' files: %v", n, err)
	}
	for _, name := range []string{".zone/watch/alice.json", ".zone/seen/alice.json", ".zone/watch/bob.json"} {
		if b, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(name))); err != nil || string(b) != `{"watch":{"a":1}}` {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
}
