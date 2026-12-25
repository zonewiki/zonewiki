package wiki_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/probetest"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A whole start after a boot commits what the last commit, lost with the
// branch's file, had saved, before it commits a task file left behind,
// and marks the histories as checked.
func TestAStartCommitsWhatAPowerCutTook(t *testing.T) {
	dir, _ := t.TempDir(), restartGit(t)
	if out, err := spacesAwayStart(dir, "git"); err != nil {
		t.Fatalf("the first start: %v\n%s", err, out)
	}
	main, mark := filepath.Join(dir, "main"), filepath.Join(dir, ".zone", "booted")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = main
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
		return strings.TrimSpace(string(out))
	}
	lost := git("show", "--name-status", "--format=", "HEAD")
	git("update-ref", "HEAD", "HEAD~1")
	base := git("rev-parse", "HEAD")
	left := filepath.Join(main, "_tasks", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(left), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(left, []byte(`[{"id": "left1", "title": "Left behind"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if out, err := spacesAwayStart(dir, "git"); err != nil {
		t.Fatalf("the start after it: %v\n%s", err, out)
	}
	subjects := strings.Split(git("log", "--reverse", "--format=%an %s", base+"..HEAD"), "\n")
	if subjects[0] != "Zonewiki "+commitwords.SavedRepaired.Words() || len(subjects) < 2 || strings.Contains(strings.Join(subjects[1:], "\n"), commitwords.SavedRepaired.Words()) {
		t.Fatalf("the start's commits, the oldest first: %q", subjects)
	}
	first := strings.Fields(git("rev-list", "--reverse", base+"..HEAD"))[0]
	if got := git("show", "--name-status", "--format=", first); got == "" || got != lost {
		t.Errorf("the entry has %q, the lost commit had %q", got, lost)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Error(err)
	}
}

// The entry of a repair in a space shows nothing to who isn't in it: their
// Changes are as before, and the store isn't asked of that space. A member
// sees it, by Zonewiki.
func TestARepairsEntryShowsOnlyToItsSpacesReaders(t *testing.T) {
	wk, pr := wikitest.ProbeWiki(t)
	wk.Store.Cfg.Sync = true // or no saved note
	if err := wk.Store.TakeFolderLock(); err != nil {
		t.Fatal(err)
	}
	places := []string{probetest.Spaces.Made, probetest.Private.Made, probetest.Homes.Made}
	for _, k := range places {
		rel, text := k+"/"+probetest.Page+".md", "# Quillon again\n"
		if _, err := wk.Store.Land(store.Landing{User: "alice", Message: commitwords.Subject("Update " + k + "/" + probetest.Page), AsksNoRoom: true,
			Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
			t.Fatal(err)
		}
		if r := storetest.GitIn(t, wk.Store, k, "update-ref", "HEAD", "HEAD~1"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	changes := func(user access.Asker) []history.LogEntry {
		t.Helper()
		es, err := wk.Content.WikiChanges(user, history.ChangesOf{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		return es
	}
	repaired := func(es []history.LogEntry) (n int) {
		for _, e := range es {
			if strings.Contains(e.Msg, commitwords.SavedRepaired.Words()) {
				if n++; e.Author != "" { // Zonewiki itself
					t.Errorf("the entry is by %q", e.Author)
				}
			}
		}
		return n
	}
	outsiders := []access.Asker{probetest.Bob, probetest.Narrowed}
	before := []int{len(changes(outsiders[0])), len(changes(outsiders[1]))}
	_, _ = wk.Store.StartKind() // refused, as nothing named the wiki: after the check
	wk.Shared.WithPagesLocked(func(shared.PagesHeld) {
		wk.Access.TaskFiles.Lock()
		defer wk.Access.TaskFiles.Unlock()
		wk.Store.CommitSaved()
	})
	for i, user := range outsiders {
		pr.Unseen(func() {
			if es := changes(user); len(es) != before[i] || repaired(es) != 0 {
				t.Errorf("%+v sees %d changes, %d before, %d of a repair", user, len(es), before[i], repaired(es))
			}
		})
	}
	if n := repaired(changes(probetest.Alice)); n != len(places) {
		t.Errorf("alice sees %d entries of a repair, want %d", n, len(places))
	}
}
