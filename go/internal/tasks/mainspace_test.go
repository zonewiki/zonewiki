package tasks

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// What reads the files itself, or keeps them, asks the main space's list:
// grep's folders (the top and its folders only to who is in it), the
// uploads (none kept for who isn't), the task store (no shared task file
// read for who isn't), the tasks every reader of a page sees (the shared
// ones only in the main space itself, where every reader is in it: a
// connection given a made space alone may lack the main space).
func TestWhatReadsTheMainSpacesFilesAsksItsList(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	accesstest.WritePages(t, cn.Access, "main/plans", "main/notes/x", layouttest.Own("bob", "mine"))
	storetest.StartStores(t, cn.Store, cn.Settings())
	for who, want := range map[string]string{"alice": "dev|main|ops|product|" + layouttest.Own("alice"), "dana": "main|" + layouttest.Own("dana"),
		"bob": "design|product|" + layouttest.Own("bob"), "frank": layouttest.Own("frank")} {
		folders, err := cn.SeenFolders(access.AsUser(who))
		if got := strings.Join(folders, "|"); err != nil || got != want {
			t.Errorf("%s greps %q, want %q", who, got, want)
		}
	}
	if _, ok := cn.UploadPlace(access.AsUser("bob"), "main/plans"); ok {
		t.Error("an upload for a page of the main space kept for bob")
	}
	if p, ok := cn.UploadPlace(access.AsUser("alice"), "main/plans"); !ok || p != place.Everyone() {
		t.Errorf("alice's upload for plans: %+v %v", p, ok)
	}
	if p, ok := cn.UploadPlace(access.AsUser("bob"), layouttest.Own("bob", "mine")); !ok || !p.Personal() {
		t.Errorf("bob's upload for his own page: %+v %v", p, ok)
	}
	for who, shared := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		if got := slices.Contains(cn.TaskFiles.Owners(access.AsUser(who)), taskmodel.SharedOwner()); got != shared {
			t.Errorf("%s: the store reads the shared tasks %v", who, got)
		}
	}
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Shared word", false)
	accesstest.WriteSpace(t, cn.Access, "everyone", "members = everyone\n") // no space's name: never read
	accesstest.WriteSpace(t, cn.Access, "all", "members = everyone\n")
	accesstest.WriteSpace(t, cn.Access, "devs", "members = @dev\n")
	for slug, want := range map[string]bool{"main/plans": true, layouttest.Space("devs", "x"): false, layouttest.Space("all", "x"): false, layouttest.Own("bob", "x"): false} {
		got := cn.TasksEveryReaderSees(cn.PlaceOf(slug), []string{task.ID})[task.ID] != nil
		if got != want {
			t.Errorf("%s: the shared task's title %v, want %v", slug, got, want)
		}
	}
}
