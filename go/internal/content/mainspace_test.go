package content

// A main space narrowed to a group: what reads its files asks its list.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
)

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Content {
	t.Helper()
	cn := spacesWiki(t)
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return cn
}

// What reads the files itself, or keeps them, asks the main space's list:
// grep's folders (the top and its folders only to who is in it), the
// uploads (none kept for who isn't), the task store (no shared task file
// read for who isn't), the tasks every reader of a page sees (the shared
// ones only in the main space itself, where every reader is in it: a
// connection given a made space alone may lack the main space).
func TestWhatReadsTheMainSpacesFilesAsksItsList(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	writePages(t, cn, "plans", "notes/x", "spaces/~/bob/mine")
	for who, want := range map[string]string{"alice": "|notes", "dana": "|notes", "bob": "spaces/~/bob", "frank": ""} {
		folders, err := cn.SeenFolders(access.AsUser(who))
		if got := strings.Join(folders, "|"); err != nil || got != want {
			t.Errorf("%s greps %q, want %q", who, got, want)
		}
	}
	if _, ok := cn.UploadPlace(access.AsUser("bob"), "plans"); ok {
		t.Error("an upload for a page of the main space kept for bob")
	}
	if p, ok := cn.UploadPlace(access.AsUser("alice"), "plans"); !ok || p != place.Everyone() {
		t.Errorf("alice's upload for plans: %+v %v", p, ok)
	}
	if p, ok := cn.UploadPlace(access.AsUser("bob"), "spaces/~/bob/mine"); !ok || !p.Personal() {
		t.Errorf("bob's upload for his own page: %+v %v", p, ok)
	}
	for who, shared := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		if got := slices.Contains(cn.TaskFiles.Owners(access.AsUser(who)), access.Owner("")); got != shared {
			t.Errorf("%s: the store reads the shared tasks %v", who, got)
		}
	}
	task := newTestTask(t, cn, "alice", "Shared word", false)
	writeSpace(t, cn, "everyone", "members = everyone\n") // no space's name: never read
	writeSpace(t, cn, "all", "members = everyone\n")
	writeSpace(t, cn, "devs", "members = @dev\n")
	for slug, want := range map[string]bool{"plans": true, "spaces/devs/x": false, "spaces/all/x": false, "spaces/~/bob/x": false} {
		got := cn.TasksEveryReaderSees(cn.PlaceOf(slug), []string{task.ID})[task.ID] != nil
		if got != want {
			t.Errorf("%s: the shared task's title %v, want %v", slug, got, want)
		}
	}
}

// A search by who sees no folder (frank, outside a narrowed main space)
// reads no page, with git or without: a pattern too hard to match on
// alice's private line failed his search, one bit a query of what her
// page holds; not even the pattern is looked at (one no regex reads).
func TestGrepOfWhoSeesNoFolderReadsNoPage(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	p := filepath.Join(cn.Cfg.Data, "spaces", "~", "alice", "diary.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("zzsecret"+strings.Repeat("a", 40)+"b\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		for _, pattern := range []string{"zzsecret(a|aa)*c", "(", "a(?=b)"} {
			if hits, err := cn.GrepPages(access.AsUser("frank"), pattern, false); err != nil || len(hits) != 0 {
				t.Errorf("git %v, %q: %v %v", git, pattern, hits, err)
			}
		}
	}
}
