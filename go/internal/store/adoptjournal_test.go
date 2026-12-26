package store

import (
	"os"
	"testing"
)

// RepoListed: a key on the list is listed, one not on it isn't, and a
// list that can't be read is an error, never "not listed".
func TestRepoListedFailsClosed(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	st := &Store{Cfg: &Config{Data: data}}
	if err := os.MkdirAll(StateDirIn(data), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, listed, err := st.RepoListed("barn"); listed || err != nil {
		t.Fatalf("no list: %v %v", listed, err)
	}
	if err := ListRepos(data, false, RepoMade{Key: "barn", How: RepoByAdopt}); err != nil {
		t.Fatal(err)
	}
	if m, listed, err := st.RepoListed("barn"); !listed || m.How != RepoByAdopt || err != nil {
		t.Errorf("barn: %v %v", listed, err)
	}
	if _, listed, err := st.RepoListed("loft"); listed || err != nil {
		t.Errorf("loft: %v %v", listed, err)
	}
	if err := os.WriteFile(reposListPath(data), []byte("barn\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RepoListed("loft"); err == nil {
		t.Error("a list that can't be read: no error")
	}
}
