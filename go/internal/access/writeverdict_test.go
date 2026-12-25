package access

import (
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// The tasks of verdictAccess: garden's, alice's own, and one bob uploads a
// file for before it is saved.
const (
	verdictGardenTask  = "0a1b2c3d-0000-4000-8000-00000000aaaa"
	verdictAlicesTask  = "0a1b2c3d-0000-4000-8000-00000000bbbb"
	verdictUnsavedTask = "0a1b2c3d-0000-4000-8000-00000000cccc"
)

// verdictWorld: the settings a refusal is worded from, as what they say
// other than verdictPut's own: users' lines ("removed": no account), who is
// in the space garden and how ("" not at all), its title, how its file ends
// (its state), and the main space's file.
type verdictWorld struct {
	users, in          map[string]string
	title, state, main string
}

// verdictPut: w in effect in ac: alice, bob, frank and gus, dana an admin,
// vera a viewer and carl disabled; garden, which alice and vera own, bob,
// carl and ghost (no user) write in and frank reads; and bob's private
// space journal.
func verdictPut(t *testing.T, ac *Access, w verdictWorld) {
	t.Helper()
	users := map[string]string{"alice": "", "bob": "", "frank": "", "gus": "", "dana": "role = admin\n", "vera": "role = viewer\n", "carl": "disabled = yes\n"}
	in := map[string]string{"alice": "owns", "vera": "owns", "bob": "writes", "carl": "writes", "ghost": "writes", "frank": "reads"}
	maps.Copy(users, w.users)
	maps.Copy(in, w.in)
	config, members := "", ""
	for _, name := range slices.Sorted(maps.Keys(users)) {
		if users[name] != "removed" {
			config += storetest.EntriesUser(name, users[name])
		}
	}
	for _, name := range slices.Sorted(maps.Keys(in)) {
		if in[name] != "" {
			members += ", " + name + ":" + in[name]
		}
	}
	title, main := w.title, w.main
	if title == "" {
		title = "The garden"
	}
	if main == "" {
		main = "members = everyone:writes, admins:owns\n"
	}
	configAccessTake(t, ac, config)
	writeSpace(t, ac, place.MainSpaceFile, main)
	writeSpace(t, ac, "garden", "title = "+title+"\nmembers = "+members[2:]+"\n"+w.state)
}

// verdictAccess: an access layer in which now followed was; the settings
// of each.
func verdictAccess(t *testing.T, was, now verdictWorld) (ac *Access, before, after *people.Settings) {
	t.Helper()
	ac = testAccess(t, nil)
	verdictPut(t, ac, verdictWorld{})
	writeSpace(t, ac, "~bob/journal", "title = Journal\n")
	writeTasks(t, ac, taskmodel.SpaceOwner("garden"), &Task{ID: verdictGardenTask, Title: "Water"})
	writeTasks(t, ac, taskmodel.UserOwner("alice"), &Task{ID: verdictAlicesTask, Title: "Call"})
	if !ac.ClaimUnsaved(AsUser("bob"), verdictUnsavedTask) {
		t.Fatal("bob can't upload a file for a task he hasn't saved")
	}
	verdictPut(t, ac, was)
	before = ac.Settings()
	verdictPut(t, ac, now)
	return ac, before, ac.Settings()
}
