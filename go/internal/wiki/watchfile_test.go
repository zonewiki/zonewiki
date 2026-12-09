package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
)

// brokenWatchFile writes user's watch file with text that doesn't read.
func brokenWatchFile(t *testing.T, wk *Wiki, user string) string {
	t.Helper()
	path := filepath.Join(wk.WatchDir(), user+".json")
	if err := os.MkdirAll(wk.WatchDir(), 0o700); err != nil {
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

// A key this version doesn't know (written by a newer one) neither refuses
// the file nor is dropped by the next write.
func TestAWatchFilesUnknownKeyIsKept(t *testing.T) {
	t.Parallel()
	wk, _ := askWiki(t)
	path := brokenWatchFile(t, wk, "alice")
	if err := os.WriteFile(path, []byte(`{"watch": {"notes": 1}, "later": {"a": [1, 2]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.SetMails(wk.Settings(), "alice", []string{"mentioned"})
	b, _ := os.ReadFile(path)
	if w := wk.WatchesOf("alice"); w.Watch["notes"] != 1 || len(w.Mail) != 1 || !strings.Contains(string(b), `"later": {`) {
		t.Errorf("after a write: %+v\n%s", w, b)
	}
}

// Tell names who it couldn't tell, a user whose watch file can't be read,
// and doesn't count them told.
func TestTellNamesWhoItCouldntTell(t *testing.T) {
	t.Parallel()
	wk, _, _ := digestWiki(t)
	if err := wk.GitCommit("bob", "Save roadmap", writePageSaying(t, wk, "roadmap.md", "Q1 and Q2.")); err != nil {
		t.Fatal(err)
	}
	path := brokenWatchFile(t, wk, "alice")
	wk.watchStore.Lock()
	wk.watchStore.by = nil // read again, as at a start
	wk.watchStore.Unlock()
	told, untold, err := wk.TellPage(access.AsUser("bob"), "roadmap", []string{"alice"}, nil, "")
	if err != nil || len(told) != 0 || !slices.Equal(untold, []string{"alice"}) {
		t.Errorf("told %v, not %v: %v", told, untold, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("written over: %q", b)
	}
}
