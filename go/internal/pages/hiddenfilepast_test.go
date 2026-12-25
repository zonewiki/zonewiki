package pages

import (
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
)

// The history shows no file of a folder not for sharing in sharing mode,
// whatever it is: an upload, one in a folder below the uploads, a task's
// file, one put there by hand, also in the tasks' folder. The tasks and
// lists themselves stay, as noshare hides no task.
func TestTheHistoryInSharingModeHidesFilesNotForSharing(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/p": "# P\n", "main/plan.csv": "---\ntags: noshare\n---\n# Plan\n"})
	s := noshareSwapTo(cn, []string{"~/alice/"}, "noshare")
	s.Users = map[string]*people.User{"alice": {Name: "alice", Role: people.RoleEditor}}
	cn.Current.Store(s)
	const own, id = "~/alice/home/", "d0000000-0000-4000-8000-00000000000d"
	past := cn.PastSeer(access.AsUser("alice"))
	for path, shared := range map[string]bool{
		own + "_assets/quince.pdf":                         false,
		own + "_assets/sub/quince.pdf":                     false,
		own + "_tasks/files/" + id + "/_assets/quince.pdf": false,
		own + "_tasks/files/" + id + "/quince.pdf":         false,
		own + "_tasks/quince.pdf":                          false,
		own + "quince.csv":                                 false,
		own + "p.md":                                       false,
		own + "_tasks/tasks.json":                          true,
		own + "_tasks/closed-2026-01.json":                 true,
		own + "_tasks/lists.json":                          true,
		own + "_tasks/lists/garden/tasks.json":             true,
		"main/_assets/quince.pdf":                          true,
		"main/quince.csv":                                  true,
		"main/plan.csv":                                    false, // by the tag of the page of that name: which it is can't be told
		"main/p.md":                                        true,
	} {
		if !cn.ShownAt(past, false)("", path) {
			t.Errorf("%s isn't shown without sharing mode", path)
		}
		if got := cn.ShownAt(past, true)("", path); got != shared {
			t.Errorf("%s in sharing mode: shown %v, want %v", path, got, shared)
		}
	}
}
