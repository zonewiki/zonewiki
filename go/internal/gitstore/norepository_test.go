package gitstore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// A folder with no repository where none was set up (Options.NoRepository
// says so) has a history with no version: Log answers none, no error. A
// NoRepository that can't tell is Log's error, and without one a .git
// that isn't there is an error too, never "no version".
func TestTheLogOfNoRepositorySetUpHasNoVersion(t *testing.T) {
	ask := storage.LogAsk{In: storage.Whole(), Author: "carol"}
	log := func(no func() (bool, error)) (int, error) {
		st, err := Open(t.TempDir(), storagetest.Rules(), Options{NoRepository: no})
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		err = st.Log(context.Background(), ask, func(storage.Change) bool { seen++; return true })
		return seen, err
	}
	if seen, err := log(func() (bool, error) { return true, nil }); seen != 0 || err != nil {
		t.Errorf("none set up: %d versions, %v; want none, no error", seen, err)
	}
	broken := errors.New("can't look at .git")
	if _, err := log(func() (bool, error) { return false, broken }); !errors.Is(err, broken) {
		t.Errorf("NoRepository failed: %v, want its error", err)
	}
	if _, err := log(func() (bool, error) { return false, nil }); err == nil || !strings.Contains(err.Error(), "repository") {
		t.Errorf("a repository said to be there, and none: %v, want an error", err)
	}
	if _, err := log(nil); err == nil {
		t.Error("no NoRepository and no .git: no error")
	}
}
