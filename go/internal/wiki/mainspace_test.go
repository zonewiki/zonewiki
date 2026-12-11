package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Wiki {
	t.Helper()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return wk
}

// What reads the files itself, or keeps them, asks the main space's list:
// grep's folders (the top and its folders only to who is in it), the
// uploads (none kept for who isn't), the task store (no shared task file
// read for who isn't), the tasks every reader of a page sees (the shared
// ones only in the main space itself, where every reader is in it: a
// connection given a made space alone may lack the main space).
func TestWhatReadsTheMainSpacesFilesAsksItsList(t *testing.T) {
	t.Parallel()
	wk := narrowedMain(t)
	writePages(t, wk, "plans", "notes/x", "spaces/~/bob/mine")
	for who, want := range map[string]string{"alice": "|notes", "dana": "|notes", "bob": "spaces/~/bob", "frank": ""} {
		if got := strings.Join(wk.SeenFolders(access.AsUser(who)), "|"); got != want {
			t.Errorf("%s greps %q, want %q", who, got, want)
		}
	}
	if _, ok := wk.UploadPlace(access.AsUser("bob"), "plans"); ok {
		t.Error("an upload for a page of the main space kept for bob")
	}
	if p, ok := wk.UploadPlace(access.AsUser("alice"), "plans"); !ok || p != place.Everyone() {
		t.Errorf("alice's upload for plans: %+v %v", p, ok)
	}
	if p, ok := wk.UploadPlace(access.AsUser("bob"), "spaces/~/bob/mine"); !ok || !p.Personal() {
		t.Errorf("bob's upload for his own page: %+v %v", p, ok)
	}
	for who, shared := range map[string]bool{"alice": true, "dana": true, "bob": false, "frank": false} {
		if got := slices.Contains(wk.TaskFiles.Owners(access.AsUser(who)), access.Owner("")); got != shared {
			t.Errorf("%s: the store reads the shared tasks %v", who, got)
		}
	}
	task := newTestTask(t, wk, "alice", "Shared word", false)
	writeSpace(t, wk, "everyone", "members = everyone\n") // no space's name: never read
	writeSpace(t, wk, "all", "members = everyone\n")
	writeSpace(t, wk, "devs", "members = @dev\n")
	for slug, want := range map[string]bool{"plans": true, "spaces/devs/x": false, "spaces/all/x": false, "spaces/~/bob/x": false} {
		got := wk.TasksEveryReaderSees(wk.PlaceOf(slug), []string{task.ID})[task.ID] != nil
		if got != want {
			t.Errorf("%s: the shared task's title %v, want %v", slug, got, want)
		}
	}
}

// guideWiki: narrowedMain with the wiki's guide (wiki-guide pulling in
// notes/style, and a page of the space devs, which it can't), the top's
// AGENTS.md, a guide of the main space's folder (notes/AGENTS) and pages.
func guideWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := narrowedMain(t)
	writeSpace(t, wk, "devs", "members = @dev, frank:owns\n")
	for rel, text := range map[string]string{
		"wiki-guide.md": "# Guide\n\n@notes/style.md\n@spaces/devs/x.md\n", "AGENTS.md": "# Top\n",
		"notes/style.md": "# Style\n", "notes/AGENTS.md": "# Notes\n", "notes/x.md": "# X\n", "spaces/devs/x.md": "# Devs\n",
	} {
		p := wk.Cfg.Data + "/" + rel
		_ = os.MkdirAll(p[:strings.LastIndex(p, "/")], 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// The search's docs are split by their places anew when what decides a
// place changes though no doc did: the users, the spaces' files, and the
// pages the wiki's guide pulls in. A page a line pulls in is searched as
// the guide's then, and as the main space's once the line is gone.
func TestTheSearchSplitsItsDocsAnewWhenThePlacesChange(t *testing.T) {
	t.Parallel()
	wk := guideWiki(t)
	docs := wk.PageSearchDocs(nil)
	var c IndexCache
	placeOf := func() Place {
		c.View(wk, docs, func(DocPlace) bool { return true })
		for p, l := range c.Places {
			for _, d := range l.docs {
				if d.Slug == "notes/x" {
					return p.Place
				}
			}
		}
		return Place{Kind: place.OfNoOne}
	}
	before := placeOf()
	if err := os.WriteFile(wk.Cfg.Data+"/wiki-guide.md", []byte("# Guide\n\n@notes/style.md\n@notes/x.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GuidePulls.Lock()
	wk.GuidePulls.Slugs = nil
	wk.GuidePulls.Unlock()
	if pulled := placeOf(); before != place.Everyone() || pulled != (Place{Kind: place.OfGuide}) {
		t.Errorf("notes/x, pulled into the guide, is searched in %+v (before: %+v)", pulled, before)
	}
	// The guide's docs, with the tasks a page of it names too, are read
	// by the searches of who is in the main space alone.
	for _, tasks := range []bool{false, true} {
		at := DocPlace{Place: Place{Kind: place.OfGuide}, Tasks: tasks}
		if at.SeenBy(wk, access.AsUser("bob")) || !at.SeenBy(wk, access.AsUser("alice")) {
			t.Errorf("the guide's docs (tasks: %v) are searched by bob, outside the main space, or not by alice", tasks)
		}
	}
}

// The main space never ends: an ended = yes written into its file by hand
// leaves it a space like any other, managed by its owners and on the
// host, never listed under Ended with nothing that brings it back.
func TestTheMainSpaceEndsNotByHand(t *testing.T) {
	t.Parallel()
	wk := spacesWiki(t)
	writeSpace(t, wk, place.MainSpaceFile, "members = everyone:writes, admins:owns\nended = yes\n")
	dana := access.AsUser("dana")
	if !wk.ManagesSpace(dana, place.MainSpaceFile) {
		t.Error("an admin doesn't manage the main space once its file says ended")
	}
	if err := wk.SpaceMembersOnHost(place.MainSpaceFile, []SpaceEntry{{Who: "frank", Role: people.SpaceOwns}}, nil); err != nil {
		t.Errorf("the host can't change the main space's list: %v", err)
	}
	if got := wk.EndedSpaces(&Req{User: dana}); len(got) != 0 {
		t.Errorf("the main space is listed under Ended: %v", got)
	}
}

// A search by who sees no folder (frank, outside a narrowed main space)
// reads no page: a pattern too hard to match on alice's private line
// failed his search, one bit a query of what her page holds.
func TestGrepOfWhoSeesNoFolderReadsNoPage(t *testing.T) {
	t.Parallel()
	wk := narrowedMain(t)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	p := filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "diary.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("zzsecret"+strings.Repeat("a", 40)+"b\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if hits, err := wk.GrepPages(access.AsUser("frank"), "zzsecret(a|aa)*c", false); err != nil || len(hits) != 0 {
		t.Errorf("%v %v", hits, err)
	}
}

// The start's warnings of what lies in spaces/ (SpacesStartLines) before
// naming too: a wiki not named yet lists what lies there, which no one
// sees then or after, but says nothing of the main space's file, which the
// naming writes; a fresh one says nothing at all. Once named, a main space
// with no file is said.
func TestSpacesStartLinesBeforeNaming(t *testing.T) {
	t.Parallel()
	old := testWiki(t, map[string]string{"spaces/x/p": "# P\n", "notes/a": "# A\n"})
	_ = os.Remove(old.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	old.TakeSpacesNow()
	lines := strings.Join(old.SpacesStartLines(), "\n")
	if !strings.Contains(lines, "spaces/x") || strings.Contains(lines, "isn't there") {
		t.Errorf("not named yet, with spaces/x: %q", lines)
	}
	fresh := testWiki(t, nil)
	_ = os.Remove(fresh.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	fresh.TakeSpacesNow()
	if lines := fresh.SpacesStartLines(); len(lines) != 0 {
		t.Errorf("a fresh wiki warns: %q", lines)
	}
	withUsers(t, fresh, "alice")
	if lines := strings.Join(fresh.SpacesStartLines(), "\n"); !strings.Contains(lines, "isn't there") {
		t.Errorf("named, no main file isn't said: %q", lines)
	}
}
