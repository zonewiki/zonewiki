package spaces

import (
	"os"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// journalOwner: alice's private space journal's tasks and lists.
var journalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

// A private space made is an owner at once, not under the settings from
// before.
func TestAPrivateSpaceMadeIsAnOwnerAtOnce(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	alice, under := access.AsUser("alice"), access.AsUser("alice")
	under.Under = wk.Settings()
	if err := wk.setPrivateTitle("alice", "journal", "Journal", func(*settingsfile.File, people.Space) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(wk.TaskFiles.Owners(alice), journalOwner) || !wk.CanSeeTask(alice, &access.Task{Owner: journalOwner}) {
		t.Error("the journal, just made, hasn't its tasks")
	}
	if slices.Contains(wk.TaskFiles.Owners(under), journalOwner) {
		t.Error("the journal is there under the settings from before")
	}
}

// journalList: alice's private space journal with the list name of its
// own (written past Zonewiki: no door makes one yet), a task in it.
func journalList(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: journalOwner}}}
	if _, err := storetest.PendingListsLanded(wk.TaskFiles, journalOwner, reg); err != nil {
		t.Fatal(err)
	}
	spacesWriteTasks(t, wk, journalOwner, &access.Task{ID: "j-" + name, Title: "day", List: name, Owner: journalOwner})
}

// unreadable: path made unreadable for the test (back at its end); skips
// where the process reads it anyway (root keeping DAC_OVERRIDE).
func unreadable(t *testing.T, path string) {
	t.Helper()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	} else if _, err := os.ReadDir(path); err == nil {
		t.Skip("the process reads what it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
}
