package wiki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
)

// SweepImports removes an import past its hour and an upload cut off long
// ago, and keeps one within its hour, an upload under way and one being
// imported, whatever its age.
func TestSweepImports(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	at := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	plaintest.Set(t, &wk.Store.Clock, func() time.Time { return at })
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
	plaintest.Set(t, &wk.Store.Clock, func() time.Time { return at })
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
	out := plaintest.StderrOf(t, wk.SweepImports)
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

// ImportFor takes private:<space> of the asker's own private spaces alone,
// and ImportFolder puts it in that space's folder; a space the asker hasn't
// (another's, one removed since the form) is no folder at all, never one of
// the main space's.
func TestImportIntoAPrivateSpace(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	writeSpace(t, wk, "seen", "members = alice:reads, bob:owns\n")
	writeSpace(t, wk, "~carol/journal", "title = Journal\n")
	p := wk.Access.StatePath(people.SpaceFilesDir, "~alice/journal")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	if got := wk.ImportFor(alice, "private:journal", ""); got != "private:journal" {
		t.Errorf("alice's journal: For %q", got)
	}
	for _, who := range []string{"private:", "private:diary"} {
		if got := wk.ImportFor(alice, who, ""); got != "" {
			t.Errorf("%s: For %q, want none", who, got)
		}
	}
	if got := wk.ImportFor(bob, "private:journal", ""); got != "" {
		t.Errorf("bob, of alice's journal: For %q, want none", got)
	}
	if got := typedImportFolder(t, wk, alice, "private:journal", "", "My Vault.zip"); got != "~/alice/journal/my-vault" {
		t.Errorf("folder %q", got)
	}
	if got := typedImportFolder(t, wk, alice, "private:journal", "~/alice/journal/notes", "x.zip"); got != "~/alice/journal/notes" {
		t.Errorf("a typed folder in it: %q", got)
	}
	for _, c := range []struct {
		user access.Asker
		who  string
	}{{bob, "private:journal"}, {alice, "private:diary"}, {alice, "private:"}} {
		if got := typedImportFolder(t, wk, c.user, c.who, "", "My Vault.zip"); got != "" {
			t.Errorf("%s, %s: folder %q, want none", c.user.Name, c.who, got)
		}
	}
	if _, err := wk.Pages.ImportOptions(alice, ""); err == nil {
		t.Error("no folder is imported into")
	}
	// An upload's Space the user can't choose is refused, never read as
	// the main space; the main space chosen ("") and alice's own are taken.
	for _, c := range []struct {
		user         access.Asker
		who, private string
		want         string
		refused      bool
	}{
		{alice, "private:journal", "", "private:journal", false},
		{alice, "", "", "", false},
		{alice, "", "1", "private", false},
		{bob, "private:journal", "", "", true},
		{alice, "private:diary", "", "", true},
		{alice, "group:dev", "", "", true},
		{bob, "group:seen", "", "group:seen", false},
		{alice, "group:seen", "", "", true},                       // she only reads it
		{access.AsUser("carol"), "private:journal", "", "", true}, // a viewer, of her own
	} {
		got, err := wk.ImportSpace(c.user, c.who, c.private)
		if got != c.want || (err != nil) != c.refused {
			t.Errorf("%s, for=%q private=%q: %q, %v; want %q, refused %v", c.user.Name, c.who, c.private, got, err, c.want, c.refused)
		}
	}
	// Her space's file no longer one: that nothing was written, the same for a
	// space that isn't there, never that it is gone; bob is told as before.
	if err := os.WriteFile(p, []byte("title = \"broken\n[\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
	for _, c := range []struct {
		user   access.Asker
		who    string
		untold bool
	}{{alice, "private:journal", true}, {alice, "group:none", true}, {alice, "x", false}, {bob, "private:journal", false}} {
		if got, err := wk.ImportSpace(c.user, c.who, ""); got != "" || err == nil || pagefiles.NothingChanged(err) != c.untold {
			t.Errorf("a file broken, %s, for=%q: %q, %v; want untold %v", c.user.Name, c.who, got, err, c.untold)
		}
	}
}

// typedImportFolder: wk.ImportFolder's folder, the test failed where it
// refuses the name.
func typedImportFolder(t *testing.T, wk *Wiki, user access.Asker, who, typed, zip string) string {
	t.Helper()
	folder, err := wk.ImportFolder(user, who, typed, zip)
	if err != nil {
		t.Fatalf("ImportFolder(%q, %q): %v", who, typed, err)
	}
	return folder
}
