package access

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A message kept raw (a commit made by hand, one of a wiki kept in one
// store) reads whole to who sees the page of dev it names, and to who
// doesn't ends there, whatever the page's name holds; as a Source too.
func TestOddNameOfAnotherSpaceReadPerReader(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, name := range []string{"Plan (wombat)", "Layoffs to wombat", "Plan and wombat", "Plan, wombat", "Plan. wombat", "(wombat) plan", "A&B wombat"} {
		src := "dev/" + name
		msg := "Append to main/plans: Taken from " + src + " (MCP)"
		if got := ac.HideCommitNames(AsUser("alice"), hidePrivateNamesCommit, msg, nil, "main/plans.md"); got != msg {
			t.Errorf("alice: %q: %q", msg, got)
		}
		for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor)} {
			if got := ac.HideCommitNames(who, hidePrivateNamesCommit, msg, nil, "main/plans.md"); got != "Append to main/plans: Taken from a group's page" {
				t.Errorf("%s: %q: %q", who.Name, msg, got)
			}
			if got := ac.HideSourceNames(who, hidePrivateNamesCommit, src); got != "a group's page" {
				t.Errorf("%s: Source %q: %q", who.Name, src, got)
			}
		}
	}
}

// The commit's own files that its reader sees are read whole, a word in
// their names that is no store's, or another's, too: Zonewiki's own
// message loses nothing to who sees all of it, and to who doesn't see dev
// a page of main in a folder called dev keeps the words after it. A word
// of no store typed by hand hides to the line's end, from everyone.
func TestOddNameOwnFilesReadWhole(t *testing.T) {
	ac := placeSpacedAccess(t)
	quit := []string{"main/how to quit/plan.md", "main/x.md"}
	for _, c := range []struct {
		who, msg string
		seen     []string
		want     string
	}{
		{"alice", "Rename main/how to quit/plan to main/x", quit, "Rename main/how to quit/plan to main/x"},
		{"alice", "Rename main/how to quit/plan to main/x", nil, "Rename main/how to a group's page"},
		{"alice", "Move main/how to quit/ to main/notes/y/ and 3 files", quit, "Move main/how to quit/ to main/notes/y/ and 3 files"},
		{"bob", "Update main/dev/plan: fixed", []string{"main/dev/plan.md"}, "Update a private page: fixed"},
		{"bob", "Update main/dev/plan: fixed", []string{"main/x.md"}, "Update a private page"},
		{"bob", "Update main/web-dev/x: fixed", []string{"main/web-dev/x.md"}, "Update a private page: fixed"},
		{"bob", "Update main/plans--dev/Plan (wombat)", []string{"main/plans.md"}, "Update a private page"},
		{"alice", "Update main/x: fix and/or list (see main/y)", []string{"main/x.md"}, "Update main/x: fix a group's page"},
		{"alice", "Update main/x: from gone/Plan (wombat)", []string{"main/x.md"}, "Update main/x: from a group's page"},
	} {
		if got := ac.HideCommitNames(AsUser(c.who), hidePrivateNamesCommit, c.msg, nil, c.seen...); got != c.want {
			t.Errorf("%s: %q, seeing %q: %q, want %q", c.who, c.msg, c.seen, got, c.want)
		}
	}
}

// On format 3's paths a name its reader doesn't see ends its line too.
func TestOddNameOnOneStoresPaths(t *testing.T) {
	ac := placeSpacedAccess(t)
	ac.SplitStores(place.OneStore, []storage.StoreKey{""})
	msg := "Append to plans: Taken from spaces/dev/Plan (wombat), and more"
	if got := ac.HideNames(AsUser("bob"), msg+"\n\nWhy: plans", nil); got != "Append to plans: Taken from a group's page\n\nWhy: plans" {
		t.Errorf("bob: %q", got)
	}
	if got := ac.HideNames(AsUser("alice"), msg, nil); got != msg {
		t.Errorf("alice: %q", got)
	}
}
