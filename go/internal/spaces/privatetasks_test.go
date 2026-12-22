package spaces

import (
	"os"
	"slices"
	"testing"
	"zonewiki/internal/people"

	"zonewiki/internal/access"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// journalOwner: alice's private space journal's tasks and lists.
var journalOwner = taskmodel.PrivateSpaceOwner("alice", "journal")

// A space made in a request is an owner to that request (its asker under
// the settings it wrote), and to no other until the change is in effect.
func TestAPrivateSpaceMadeInARequestIsItsOwnerThere(t *testing.T) {
	t.Parallel()
	wk := spacesSpacesWiki(t)
	whileHeld(t, wk, func() {
		if err := wk.setPrivateTitle("alice", "journal", "Journal", func(*settingsfile.File, people.Space) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}, func() {
		under := access.AsUser("alice")
		under.Under = wk.LatestSettings()
		if !slices.Contains(wk.TaskFiles.Owners(under), journalOwner) || !wk.CanSeeTask(under, &access.Task{Owner: journalOwner}) {
			t.Error("the request that made the journal hasn't its tasks")
		}
		if slices.Contains(wk.TaskFiles.Owners(access.AsUser("alice")), journalOwner) {
			t.Error("another request has the journal before the change is in effect")
		}
	})
}

// journalList: alice's private space journal with the list name of its
// own (written past Zonewiki: no door makes one yet), a task in it.
func journalList(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	reg := &taskfiles.Registry{Lists: []*taskfiles.List{{Name: name, Owner: journalOwner}}}
	if _, err := pendingListsLanded(wk.TaskFiles, journalOwner, reg); err != nil {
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
