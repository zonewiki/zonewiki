package spaces

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// What changes a private space's file, or who may, between the question or
// the last look at the files and the write; and what lies in a closed one
// or is on its way there.

// closeWhilePut: the file of alice's journal holding text as a hand writes
// it ("" empty; gone: taken away), not taken up yet.
func closeWhilePut(t *testing.T, wk *spacesTestWiki, text string, gone bool) (path string) {
	t.Helper()
	path = wk.StatePath(people.SpaceFilesDir, "~alice", "journal")
	if gone {
		mustDo(t, os.Remove(path))
	} else {
		mustDo(t, os.WriteFile(path, []byte(text), 0o600))
	}
	return path
}

// closeWhileKept: the file at path holds text still; gone: there is none.
func closeWhileKept(t *testing.T, what, path, text string, gone bool) {
	t.Helper()
	if b, err := os.ReadFile(path); gone != errors.Is(err, os.ErrNotExist) || !gone && (err != nil || string(b) != text) {
		t.Errorf("%s: the file is %q, %v", what, b, err)
	}
}

// In a request running across a change, an admin under one of the two
// settings only reopens no one's private space, and nobody one whose user
// is in the wiki under one of them only (reopensPrivate): there is none.
func TestReopeningAPrivateSpaceIsAskedUnderBothSettings(t *testing.T) {
	alice := userSection("alice", "")
	admin, editor := userSection("dana", "role = admin\n"), userSection("dana", "")
	for what, c := range map[string]struct{ now, after string }{
		"demoted in the change":       {alice + admin, alice + editor},
		"made an admin in the change": {alice + editor, alice + admin},
		"alice removed in the change": {alice + admin, admin},
		"alice added in the change":   {admin, alice + admin},
	} {
		wk, path := heldWiki(t)
		spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\nended = yes\n")
		dana := access.AsUser("dana")
		var ask *shared.AskError
		if err := restoreLocked(wk, dana, "~alice/journal", ""); !errors.As(err, &ask) {
			t.Fatalf("dana, an admin, is told %v", err)
		}
		writeSettings(t, wk, path, c.now)
		dana = acrossChange(t, wk, func() { writeSettings(t, wk, path, c.after+"\n") })(dana)
		if err := restoreLocked(wk, dana, "~alice/journal", ask.Digest()); err != refusal.ErrNotFound {
			t.Errorf("%s: %v", what, err)
		}
		closeWhileKept(t, what, wk.StatePath(people.SpaceFilesDir, "~alice", "journal"), "title = Quillwort\nended = yes\n", false)
	}
}

// A private space whose file went since the last look, or was emptied, is
// neither closed, reopened nor given a title: it isn't there, and no file
// is written in its place (changeClosing, PrivateSpaceTitleOp).
func TestAPrivateSpacesFileGoneMeanwhileIsntWrittenAnew(t *testing.T) {
	for _, gone := range []bool{true, false} {
		for step, was := range map[string]string{"close": "title = Journal\n", "title": "title = Journal\n", "reopen": "title = Journal\nended = yes\n"} {
			wk := spacesSpacesWiki(t)
			ph := sharedtest.HoldPages(t, wk)
			spacesWriteSpace(t, wk, "~alice/journal", was)
			alice := access.AsUser("alice")
			do := func(yes string) error {
				switch step {
				case "close":
					return wk.EndSpaceOp(ph, alice, "~alice/journal", yes)
				case "reopen":
					return wk.RestoreSpaceOp(ph, alice, "~alice/journal", yes)
				}
				return wk.PrivateSpaceTitleOp(alice, "journal", "Diary")
			}
			yes := ""
			if step != "title" {
				var ask *shared.AskError
				if err := do(""); !errors.As(err, &ask) {
					t.Fatalf("%s asks nothing: %v", step, err)
				}
				yes = ask.Digest()
			}
			path := closeWhilePut(t, wk, "", gone)
			if err := do(yes); err != refusal.ErrNotFound {
				t.Errorf("%s, gone %v: %v", step, gone, err)
			}
			closeWhileKept(t, step, path, "", gone)
		}
	}
}

// A private space closed since the last look is given no title: it isn't
// there (PrivateSpaceTitleOp, under the file's lock).
func TestAPrivateSpaceClosedMeanwhileTakesNoTitle(t *testing.T) {
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\n")
	const closed = "title = Journal\nended = yes\n"
	path := closeWhilePut(t, wk, closed, false)
	if err := wk.PrivateSpaceTitleOp(access.AsUser("alice"), "journal", "Diary"); err != refusal.ErrNotFound {
		t.Errorf("a title: %v", err)
	}
	closeWhileKept(t, "a title", path, closed, false)
}

// The file of another user's private space broken since the last look is
// quoted to no admin: to them the space isn't there, as it is once the
// break is taken up; the server's log says what is wrong. Its user is told.
func TestAnAdminIsntQuotedAPrivateSpacesBrokenFile(t *testing.T) {
	for _, text := range []string{"title = Journal\nended = Quillwort\n", "title = Journal\nQuillwort\n"} {
		wk := spacesSpacesWiki(t)
		ph := sharedtest.HoldPages(t, wk)
		privateReopenWiki(t, ph, wk)
		closeWhilePut(t, wk, text, false)
		var err error
		said := plaintest.StderrOf(t, func() { err = wk.RestoreSpaceOp(ph, access.AsUser("dana"), "~alice/journal", "") })
		if err != refusal.ErrNotFound {
			t.Errorf("dana, of %q: %v", text, err)
		}
		if !strings.Contains(said, "~alice/journal") {
			t.Errorf("the log, of %q: %q", text, said)
		}
		spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\nended = yes\n") // the break was taken up
		closeWhilePut(t, wk, text, false)
		if err := wk.RestoreSpaceOp(ph, access.AsUser("alice"), "~alice/journal", ""); err == nil || !strings.Contains(err.Error(), "can't be read") {
			t.Errorf("alice, of %q: %v", text, err)
		}
	}
}

// An admin's Reopen whose file can't be written isn't in the log as one.
func TestAReopenThatFailedIsntLogged(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	privateReopenWiki(t, ph, wk)
	dana := access.AsUser("dana")
	var ask *shared.AskError
	if err := wk.RestoreSpaceOp(ph, dana, "~alice/journal", ""); !errors.As(err, &ask) { // makes the lock's file too
		t.Fatal(err)
	}
	dir := filepath.Dir(wk.StatePath(people.SpaceFilesDir, "~alice", "journal"))
	mustDo(t, os.Chmod(dir, 0o500))
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if f, err := os.CreateTemp(dir, "probe"); err == nil {
		f.Close()
		t.Skip("the process writes where it may not (root)")
	}
	var err error
	said := plaintest.StderrOf(t, func() { err = wk.RestoreSpaceOp(ph, dana, "~alice/journal", ask.Digest()) })
	if err == nil || errors.As(err, &ask) {
		t.Fatalf("Reopen where nothing can be written: %v", err)
	}
	if strings.Contains(said, "reopened") {
		t.Errorf("the log: %q", said)
	}
}

// A list's pin and a task's due date come back with Reopen, the pin too
// where another list was pinned while the space was closed; while it is
// closed neither shows.
func TestAPinAndADueDateComeBackWithReopen(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	journalWithLists(t, ph, wk)
	alice := access.AsUser("alice")
	spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j1", Title: "milk", List: "errands", Owner: journalOwner, DueDate: "2026-12-24"})
	mustDo(t, wk.PinListOp(alice, "private/journal/errands", "1"))
	pins := func() (refs []string) {
		for _, l := range wk.PinnedLists(alice, wk.TaskLists(alice)) {
			refs = append(refs, l.Ref)
		}
		return refs
	}
	due := func() (days []string) {
		all, _ := wk.TaskFiles.All(alice)
		for _, task := range all {
			if task.DueDate != "" {
				days = append(days, task.DueDate)
			}
		}
		return days
	}
	if !slices.Contains(pins(), "private/journal/errands") || !slices.Equal(due(), []string{"2026-12-24"}) {
		t.Fatalf("before: %v, %v", pins(), due())
	}
	mustDo(t, journalClosed(t, ph, wk))
	if slices.Contains(pins(), "private/journal/errands") || due() != nil {
		t.Errorf("closed: %v, %v", pins(), due())
	}
	if _, err := wk.CreateListOp(ph, alice, "plums", true, true, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if got := pins(); len(got) == 0 {
		t.Fatal("no list pinned while it is closed")
	}
	privateReopened(t, ph, wk, alice, "alice", "journal")
	if !slices.Contains(pins(), "private/journal/errands") || !slices.Equal(due(), []string{"2026-12-24"}) {
		t.Errorf("reopened: %v, %v", pins(), due())
	}
}

// An import converted before a private space was closed, its pages or its
// tasks, lands nothing in it after: refused, its files as they were. (Close
// and both imports hold the page lock, so none runs beside another.)
func TestAnImportOnItsWayLandsNothingInAClosedPrivateSpace(t *testing.T) {
	wk := spacesSpacesWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	journalWithLists(t, ph, wk)
	alice := access.AsUser("alice")
	folder := layouttest.Private("alice", "journal", "vault")
	plan := &mdimport.Plan{Pages: []mdimport.Page{{Slug: folder + "/day", Text: "# Vaultday\n"}}, Index: mdimport.Page{Slug: folder + "/index", Text: "# Vault\n\n- [[" + folder + "/day]]\n"}}
	file := json.RawMessage(`[{"title": "Vaulttask", "private": true, "space": "private/journal", "list": "private/journal/errands"}]`)
	mustDo(t, journalClosed(t, ph, wk))
	before := filesUnder(t, wk, filepath.Join(wk.Cfg.Data, filepath.FromSlash(layouttest.Private("alice", "journal"))))
	if _, err := wk.ImportOp(ph, alice, folder, plan, fstest.MapFS{}, "", ""); err == nil {
		t.Error("the pages landed")
	}
	_, taskErr := wk.ImportTasksOp(ph, alice, file, "", "", "", "")
	after := filesUnder(t, wk, filepath.Join(wk.Cfg.Data, filepath.FromSlash(layouttest.Private("alice", "journal"))))
	for p, text := range after {
		if before[p] != text {
			t.Errorf("%s in the closed space is %q now (the tasks: %v)", p, text, taskErr)
		}
	}
	if len(after) != len(before) {
		t.Errorf("%d files in the closed space, there were %d", len(after), len(before))
	}
}
