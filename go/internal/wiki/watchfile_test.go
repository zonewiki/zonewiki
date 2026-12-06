package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	path := filepath.Join(wk.watchDir(), user+".json")
	if err := os.MkdirAll(wk.watchDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A watch file that couldn't be read, repaired on disk, is shown without
// a write by or for its user: read again at a read, at most once a minute.
func TestAWatchFileRepairedIsShownWithoutAWrite(t *testing.T) {
	t.Parallel()
	wk, clock := askWiki(t)
	path := brokenWatchFile(t, wk, "alice")
	if w := wk.WatchesOf("alice"); !w.Empty() {
		t.Fatalf("broken: %+v", w)
	}
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := wk.WatchesOf("alice"); !w.Empty() {
		t.Errorf("read again within the minute: %+v", w)
	}
	*clock = clock.Add(2 * time.Minute)
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 {
		t.Errorf("after the repair and a minute: %+v", w)
	}
}
