package store

import (
	"os"
	"testing"
)

// A store in place whose listing failed (a stop at the write of
// .zone/repos) is listed by the next start with its first commit, as its
// first write would have: without it another repository in its folder
// would pass for it (backErr).
func TestAPlacedStoreIsListedWithItsFirstCommit(t *testing.T) {
	st := firstWriteStore(t, true)
	list := reposListPath(st.Cfg.Data)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore { // a folder at the list's name: its write fails
			if err := os.RemoveAll(list); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(list, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Fatal("the first write landed with its listing failed")
	}
	st.Steps = nil
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if _, err := st.listPlacedStores(""); err != nil {
		t.Fatal(err)
	}
	first := firstWriteGit(t, st, "plans", "rev-list", "--max-parents=0", "HEAD")
	if got := reposListOf(t, st)["plans"]; first == "" || got != (RepoMade{Key: "plans", How: repoByWrite, Sha: first}) {
		t.Errorf("listed %+v, want plans by write at %s", got, first)
	}
}
