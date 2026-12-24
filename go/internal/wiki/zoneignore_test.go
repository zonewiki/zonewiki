package wiki

import (
	"os"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
)

// Every start writes .zone/.gitignore where it is missing (IgnoreState): a
// new wiki's first, and the next one of a wiki that has none; a link there
// stays, and the wiki starts all the same.
func TestAStartWritesZoneIgnore(t *testing.T) {
	wk := namingWiki(t, true)
	ignore := wk.Store.StatePath(store.StateIgnoreName)
	for _, start := range []string{"the first", "the next"} {
		namingStart(wk)
		if got := plaintest.FileText(t, ignore); got != "*\n" {
			t.Errorf("%s start: %q, want *", start, got)
		}
		if err := os.Remove(ignore); err != nil {
			t.Fatal(err)
		}
		wk = namingNext(t, wk)
	}
	if err := os.Symlink("nowhere", ignore); err != nil {
		t.Fatal(err)
	}
	namingStart(wk)
	if to, err := os.Readlink(ignore); err != nil || to != "nowhere" || wk.SessionKey == nil {
		t.Errorf("a link there: now %q, %v; session key made: %v", to, err, wk.SessionKey != nil)
	}
}
