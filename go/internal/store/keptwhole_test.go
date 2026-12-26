package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
)

// KeptWhole is the build's store alone: false on git, whatever is known
// of the wiki's stores (a store that took no folder, one with a repository
// per space, one whose table refuses), true under an opener, taken or not, one that
// can't open its store too. StoreOf goes by it. Not parallel: the opener
// is the process's.
func TestKeptWholeIsTheBuildsStoreAlone(t *testing.T) {
	st, _, _ := perRepoStore(t, true) // skipped on another store
	if new(Store).KeptWhole() || st.KeptWhole() {
		t.Error("on git: kept whole")
	}
	if key, _, ok := st.StoreOf("dev/x.md"); !ok || key != "dev" {
		t.Errorf("on git dev/x.md is in %q, %v; want dev", key, ok)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, FormatFileName), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if st.tableErr() == nil {
		t.Fatal("the table of stores isn't refused")
	}
	if st.KeptWhole() {
		t.Error("on git, the table refused: kept whole")
	}
	plaintest.Alone(t)
	t.Cleanup(func() { UseStore(nil) })
	for _, o := range []*Opener{{}, {Open: func(string, storage.NameRules, bool) (storage.Store, error) { return nil, os.ErrPermission }}} {
		UseStore(o)
		if !new(Store).KeptWhole() || !st.KeptWhole() {
			t.Error("under an opener: not kept whole")
		}
		if key, _, ok := st.StoreOf("dev/x.md"); !ok || key != "" {
			t.Errorf("under an opener dev/x.md is in %q, %v; want the one \"\"", key, ok)
		}
	}
}
