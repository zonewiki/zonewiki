package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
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

// An export takes the users' files from where Zonewiki keeps them today
// (.zone/watch/, .zone/seen/), into the archive's wiki/.zone/, beside the
// stores' repositories: nothing a user kept is lost on the way to
// repositories a space.
func TestTransferReposUsersFilesFromWhereTheyAre(t *testing.T) {
	wk := wikitest.New(t, nil)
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
	clone := t.TempDir()
	if n, _, _, err := exportUserFiles(wk, clone, []string{"alice", "bob"}); err != nil || n != 2 {
		t.Fatalf("%d users' files: %v", n, err)
	}
	for _, name := range []string{".zone/watch/alice.json", ".zone/seen/alice.json", ".zone/watch/bob.json"} {
		if b, err := os.ReadFile(filepath.Join(clone, filepath.FromSlash(name))); err != nil || string(b) != `{"watch":{"a":1}}` {
			t.Errorf("%s: %q %v", name, b, err)
		}
	}
}

// A user's file an export can't read is said in the log, by its name, and
// the export goes on with the others; one that isn't there is no news.
// Not parallel: it swaps os.Stderr, the process's.
func TestTransferSaysWhichUsersFileItCantRead(t *testing.T) {
	wk := wikitest.New(t, nil)
	data, clone := wk.Store.Cfg.Data, t.TempDir()
	bobs := filepath.Join(data, ".zone", "watch", "bob.json")
	log, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err == nil {
		err = os.MkdirAll(filepath.Join(data, ".zone", "watch", "alice.json"), 0o777) // a folder: unreadable for root too
	}
	if err == nil {
		err = os.WriteFile(bobs, []byte("{}"), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = log
	n, _, _, err := exportUserFiles(wk, clone, []string{"alice", "bob"})
	os.Stderr = was
	log.Close()
	if err != nil || n != 1 {
		t.Errorf("%d users' files: %v, want bob's alone", n, err)
	}
	if _, err := os.Stat(filepath.Join(clone, ".zone", "watch", "bob.json")); err != nil {
		t.Errorf("bob's file: %v", err)
	}
	said, err := os.ReadFile(log.Name())
	if err != nil || strings.Count(string(said), "\n") != 1 || !strings.Contains(string(said), ".zone/watch/alice.json can't be read") {
		t.Errorf("the log: %q %v, want one line, of alice's watch file", said, err)
	}
}
