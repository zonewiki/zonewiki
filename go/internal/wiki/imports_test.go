package wiki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/modetest"
)

// SweepImports removes an import past its hour and an upload cut off long
// ago, and keeps one within its hour, an upload under way and one being
// imported, whatever its age.
func TestSweepImports(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	set(t, &wk.Store.Clock, func() time.Time { return at })
	put := func(id string, uploaded time.Time, meta bool) {
		t.Helper()
		dir := filepath.Join(wk.importsDir(), id)
		if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o700); err != nil {
			t.Fatal(err)
		}
		if meta {
			b, _ := json.Marshal(WaitingImport{User: "alice", Folder: "v", At: uploaded})
			if err := os.WriteFile(filepath.Join(dir, "import.json"), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(dir, uploaded, uploaded); err != nil {
			t.Fatal(err)
		}
	}
	id := func(c byte) string {
		b := make([]byte, 32)
		for i := range b {
			b[i] = c
		}
		return string(b)
	}
	put(id('a'), at.Add(-59*time.Minute), true) // within its hour
	put(id('b'), at.Add(-61*time.Minute), true) // past it
	put(id('c'), at.Add(-61*time.Minute), true) // past it, but being imported
	put(id('d'), at.Add(-time.Minute), false)   // an upload under way
	put(id('e'), at.Add(-2*time.Hour), false)   // an upload cut off
	wk.ImportsMu.Lock()
	wk.ImportsMu.Busy = map[string]bool{id('c'): true}
	wk.ImportsMu.Unlock()
	wk.SweepImports()
	for c, want := range map[byte]bool{'a': true, 'b': false, 'c': true, 'd': true, 'e': false} {
		if _, err := os.Stat(filepath.Join(wk.importsDir(), id(c))); (err == nil) != want {
			t.Errorf("%c: there %v, want %v", c, err == nil, want)
		}
	}
	if _, ok, _ := wk.readWaiting(id('a')); !ok {
		t.Error("the import within its hour isn't read")
	}
	if _, ok, _ := wk.readWaiting(id('c')); ok {
		t.Error("an import past its hour is read")
	}
	wk.clearImports()
	if _, err := os.Stat(wk.importsDir()); !os.IsNotExist(err) {
		t.Errorf("a start leaves %s: %v", wk.importsDir(), err)
	}
}

// A waiting import whose import.json is there but can't be read is kept
// while its folder is within the hour (it may be one being imported, or
// whose file a backup holds), said in the log, and removed past it: never
// read as "past its hour" at once.
func TestSweepImportsKeepsAnUnreadableImportForItsHour(t *testing.T) {
	wk := testWiki(t, nil)
	at := time.Now()
	set(t, &wk.Store.Clock, func() time.Time { return at })
	young, old := strings.Repeat("a", 32), strings.Repeat("b", 32)
	for id, age := range map[string]time.Duration{young: 59 * time.Minute, old: 61 * time.Minute} {
		dir := filepath.Join(wk.importsDir(), id)
		if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o700); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(WaitingImport{User: "alice", Folder: "v", At: at})
		if err := os.WriteFile(filepath.Join(dir, "import.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		modetest.Unreadable(t, filepath.Join(dir, "import.json"))
		if err := os.Chtimes(dir, at.Add(-age), at.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	out := stderrOf(t, wk.SweepImports)
	if _, err := os.Stat(filepath.Join(wk.importsDir(), young)); err != nil {
		t.Errorf("the import within its folder's hour: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wk.importsDir(), old)); !os.IsNotExist(err) {
		t.Errorf("the import past its folder's hour: %v", err)
	}
	if !strings.Contains(out, young) || strings.Contains(out, old) {
		t.Errorf("the log: %q", out)
	}
}
