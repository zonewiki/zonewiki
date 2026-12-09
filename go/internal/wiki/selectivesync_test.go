package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// selectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path, "" for every file (atomicfile.SyncAll). at, when not nil, is called
// at each before it is kept. Not for a test that runs in parallel.
func selectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := ""
		if f != nil {
			path = f.Name()
		}
		if at != nil {
			at(path)
		}
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// durablyWritten: path was written by atomicfile.WriteDurable: a temp file
// of it synced, its folder after.
func durablyWritten(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
	return i >= 0 && slices.Contains(synced[i+1:], filepath.Clean(dir))
}

// The files whose old or cut copy would change who sees what, or break a
// recovery, are written durably: a space's file (its members set, an entry
// of a removed user taken out), a list registry, the data format, the
// records of a new task's uploads.
func TestTheFilesOfWhoSeesWhatAreWrittenDurably(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	synced := selectiveSyncs(t, nil)
	writeUnsaved := func() error {
		wk.UnsavedFiles.Lock()
		defer wk.UnsavedFiles.Unlock()
		wk.LoadUnsaved()
		return wk.WriteUnsaved()
	}
	dev := wk.StatePath(people.SpaceFilesDir, "dev")
	for _, c := range []struct {
		path  string
		write func() error
	}{
		{dev, func() error {
			return wk.SetSpaceMembers("", "dev", []SpaceEntry{{Who: "bob", Role: people.SpaceOwns}, {Who: "alice", Role: people.SpaceWrites}})
		}},
		{dev, func() error { return wk.rewriteSpaceMembers("", "dev", map[string]string{"bob": ""}) }},
		{wk.TaskFiles.ListsPath(taskmodel.SharedOwner), func() error { mustList(t, wk, "alice", "shop", false); return nil }},
		{wk.FormatPath(), func() error { _, err := wk.WriteWikiFormat(store.WikiFormat); return err }},
		{wk.StatePath("unsaved-files.json"), writeUnsaved},
	} {
		before := len(synced())
		if err := c.write(); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; !durablyWritten(got, c.path) {
			t.Errorf("%s not written durably: synced %q", c.path, got)
		}
	}
}

// A page and a task of one owner are written without a sync, where the
// task's file is there (a new one is written durably).
func TestAPageAndATaskAreWrittenWithoutASync(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	teamList(t, wk, "alice")
	newTestTask(t, wk, "alice", "First", false)
	synced := selectiveSyncs(t, nil)
	if err := wk.CreatePageOp(access.AsUser("alice"), "plan", "# Plan\n", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "alice", "Errand", false)
	if got := synced(); len(got) != 0 {
		t.Errorf("synced %q", got)
	}
}

// The move into spaces/ writes its journal and the spaces' files durably,
// the rest of its steps without a sync, and syncs every file before the
// journal goes: a crash of the host leaves the journal or all the steps'
// files. The past of the tasks' files it keeps after is durable too.
func TestTheMoveIntoSpacesIsOnDiskBeforeItsJournalGoes(t *testing.T) {
	wk := oldLayoutWiki(t)
	journal, journalAtSync := wk.spacesJournal(), false
	synced := selectiveSyncs(t, func(path string) {
		if path == "" {
			journalAtSync = pagefiles.Exists(journal)
		}
	})
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{journal, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile), wk.StatePath(people.SpaceFilesDir, "dev")} {
		if !durablyWritten(synced(), p) {
			t.Errorf("%s not written durably: synced %q", p, synced())
		}
	}
	if !slices.Contains(synced(), "") || !journalAtSync || pagefiles.Exists(journal) {
		t.Errorf("every file synced %v, the journal there then %v, there after %v", slices.Contains(synced(), ""), journalAtSync, pagefiles.Exists(journal))
	}
	if _, known := wk.MixedPast(); !known || !durablyWritten(synced(), wk.StatePath(access.MixedPastFile)) {
		t.Errorf("the past of the tasks' files known %v, written durably %v", known, durablyWritten(synced(), wk.StatePath(access.MixedPastFile)))
	}
}

// A watch file of 0 bytes (a write a crash of the host cut off) is none,
// and the next change writes it; one with anything in it that doesn't
// read stays as it is.
func TestAnEmptyWatchFileIsWrittenOver(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", " ", "{"} {
		wk := testWiki(t, map[string]string{"roadmap": "# Roadmap\n"})
		withUsers(t, wk, "alice")
		path := wk.WatchPath("alice")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(err)
		}
		wk.SetWatch(access.AsUser("alice"), "roadmap", true)
		_, watched := wk.WatchesOf("alice").Watch["roadmap"]
		b, _ := os.ReadFile(path)
		if written := strings.Contains(string(b), "roadmap"); watched != (text == "") || written != (text == "") {
			t.Errorf("%q: watched %v, the file %q", text, watched, b)
		}
	}
}

// The move's pages are written durably: a page a crash of the host left
// empty would be taken for one changed by hand when the steps run again,
// and stop the start (writeSpacesPages). (Review 1 of 6b5f3e14.)
func TestTheMovesPagesAreWrittenDurably(t *testing.T) {
	wk := oldLayoutWiki(t)
	synced := selectiveSyncs(t, nil)
	m := beginMove(t, wk)
	for i, step := range wk.spacesSteps(m)[:6] { // through writeSpacesPages
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	n := 0
	for _, rel := range tasksyntax.SortedKeys(m.Pages) {
		if p := wk.SafePath(strings.TrimSuffix(rel, ".md")); p != "" && pagefiles.Exists(p) {
			n++
			if !durablyWritten(synced(), p) {
				t.Errorf("%s not written durably", rel)
			}
		}
	}
	if n == 0 {
		t.Fatal("no page with a new text")
	}
}

// The move syncs every file before its links' commit, which a start that
// finds the journal reads as done (spacesLinked: it only finishes): alice's
// watch file, re-keyed without a sync and not in git, is on disk with its
// new keys while the commit isn't made yet. (Review 1 of 6b5f3e14.)
func TestTheMoveSyncsBeforeItsLinksCommit(t *testing.T) {
	wk := oldLayoutWiki(t)
	watch := wk.WatchPath("alice")
	var m *spacesMove
	before := false
	selectiveSyncs(t, func(path string) {
		if path != "" || m == nil {
			return
		}
		b, _ := os.ReadFile(watch)
		linked, _ := wk.spacesCommitted(m, linksCommit)
		before = before || !linked && !strings.Contains(string(b), "private/alice/plan") && strings.Contains(string(b), "spaces/~/alice/plan")
	})
	m = beginMove(t, wk)
	steps := wk.spacesSteps(m)
	for i, step := range steps[:len(steps)-1] { // all but finishSpacesMove
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if linked, err := wk.spacesCommitted(m, linksCommit); !linked || err != nil {
		t.Fatalf("no links' commit: %v", err)
	}
	if !before {
		t.Error("nothing synced the re-keyed watch file before the links' commit")
	}
}

// A sync of the disk that fails stops the move before its mark: no
// journal is written, so nothing reads the move as begun.
func TestAFailedSyncStopsTheMoveBeforeItsMark(t *testing.T) {
	wk := oldLayoutWiki(t)
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		if f == nil {
			return errors.New("no sync")
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	if _, err := startMove(t, wk); err == nil || pagefiles.Exists(wk.spacesJournal()) {
		t.Errorf("the move: %v, its journal there %v", err, pagefiles.Exists(wk.spacesJournal()))
	}
}
