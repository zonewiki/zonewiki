package store

import (
	"os/exec"
	"testing"
	"zonewiki/internal/storage"
)

// HasRepository asks the store key's repository: none before a start
// where its folder has no .git, there where one was made by hand or by
// GitSetup; never for a key not among the wiki's stores (the wiki's
// folder's "" under SpaceStores, ops).
func TestR6HasRepositoryOfEachStore(t *testing.T) {
	st, _, dev := perRepoStore(t, false)
	if st.HasRepository("main") || st.HasRepository("dev") {
		t.Fatal("a repository before any was made")
	}
	if out, err := exec.Command("git", "init", "-q", dev.dir()).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if st.HasRepository("main") || !st.HasRepository("dev") {
		t.Errorf("dev's made by hand: main %v, dev %v", st.HasRepository("main"), st.HasRepository("dev"))
	}
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[storage.StoreKey]bool{"main": true, "dev": true, "": false, "ops": false} {
		if got := st.HasRepository(key); got != want {
			t.Errorf("HasRepository(%q) after the start: %v, want %v", key, got, want)
		}
	}
}
