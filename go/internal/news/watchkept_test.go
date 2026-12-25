package news

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
)

// A page watched, or no longer, with a watch file that can't be read isn't
// said done, and the file is left as it is.
func TestAWatchThatCantBeKeptIsAnError(t *testing.T) {
	wk, alice := testNews(t, map[string]string{"main/a": "# A\n"}), access.AsUser("alice")
	if err := wk.SetWatch(alice, "main/a", true); err != nil {
		t.Fatal(err)
	}
	path := wk.WatchPath("alice")
	if err := errors.Join(os.Remove(path), os.Symlink(path, path)); err != nil {
		t.Fatal(err)
	}
	wk.WatchStore.By = nil // as at a start
	for _, on := range []bool{false, true} {
		if err := wk.SetWatch(alice, "main/a", on); !pagefiles.NothingChanged(err) {
			t.Errorf("on %v: %v", on, err)
		}
	}
	if _, err := os.Readlink(path); err != nil {
		t.Errorf("written over: %v", err)
	}
}
