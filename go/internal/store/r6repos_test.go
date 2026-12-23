package store

import (
	"os/exec"
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// NoRepository asks the store key's repository: none before a start
// where its folder has no .git, there where one was made by hand or by
// GitSetup; none for a key not among the wiki's stores (the wiki's
// folder's "" in a store per space, ops).
func TestR6NoRepositoryOfEachStore(t *testing.T) {
	st, _, dev := perRepoStore(t, false)
	has := func(key storage.StoreKey) bool {
		none, err := st.NoRepository(key)
		if err != nil {
			t.Fatalf("NoRepository(%q): %v", key, err)
		}
		return !none
	}
	if has("main") || has("dev") {
		t.Fatal("a repository before any was made")
	}
	if out, err := exec.Command("git", "init", "-q", dev.dir()).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if has("main") || !has("dev") {
		t.Errorf("dev's made by hand: main %v, dev %v", has("main"), has("dev"))
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[storage.StoreKey]bool{"main": true, "dev": true, "": false, "ops": false} {
		if got := has(key); got != want {
			t.Errorf("a repository of %q after the start: %v, want %v", key, got, want)
		}
	}
}

// Repositories names each store's repository by its key, its folder in
// the wiki's and that folder: the wiki's folder itself, "" by name, for
// a wiki kept whole.
func TestR6RepositoriesOfEachStore(t *testing.T) {
	st, main, dev := perRepoStore(t, false)
	want := []Repository{{Key: "main", Folder: "main", Dir: main.dir()}, {Key: "dev", Folder: "dev", Dir: dev.dir()}}
	if got, err := st.Repositories(); err != nil || !slices.Equal(got, want) {
		t.Errorf("two stores: %+v, want %+v", got, want)
	}
	whole, _ := openStoreFaked(t)
	if got, err := whole.Repositories(); err != nil || !slices.Equal(got, []Repository{{Key: "", Folder: "", Dir: whole.Cfg.Data}}) {
		t.Errorf("one store: %+v, %v", got, err)
	}
}
