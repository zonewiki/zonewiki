package wiki

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/search"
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
		c.View(wk.Search, docs, func(search.DocPlace) bool { return true })
		for p := range c.Places {
			for _, d := range c.View(wk.Search, docs, func(at search.DocPlace) bool { return at == p }).All() {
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
		at := search.DocPlace{Place: Place{Kind: place.OfGuide}, Tasks: tasks}
		if at.SeenBy(wk.Search, access.AsUser("bob")) || !at.SeenBy(wk.Search, access.AsUser("alice")) {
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
