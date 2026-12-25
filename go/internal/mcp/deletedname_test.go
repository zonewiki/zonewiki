package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// deletedNameWiki: alice in dev, bob not, and in main and dev the pages
// README, "Git Remote" and its neighbour git-remote under the slug that
// name would get, all changed by the same two versions; README and "Git
// Remote" deleted since.
func deletedNameWiki(t *testing.T) (*wiki.Wiki, *Tools) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	storetest.GitOn(t, wk.Store)
	for _, space := range []string{"main", "dev"} {
		for _, n := range []string{"one", "two"} {
			odd, neighbour := "# Odd\n\nodd "+n+"\n", "# Neighbour\n\nneighbour "+n+"\n"
			wikitest.LandTexts(t, wk, "alice", "Import "+n, map[string]*string{
				space + "/README.md": &odd, space + "/Git Remote.md": &odd, space + "/git-remote.md": &neighbour})
		}
	}
	tl := toolsFor(wk)
	for _, slug := range []string{"main/README", "main/Git Remote", "dev/README", "dev/Git Remote"} {
		if out, err := writeHeld(tl, (*Tools).deletePageTool, storeReadsArgs("slug", slug), "", access.AsUser("alice")); err != nil {
			t.Fatalf("delete_page %s: %v (%s)", slug, err, out)
		}
	}
	return wk, tl
}

// deletedNameSeen: the page history reads for a name.
func deletedNameSeen(tl *Tools) func(string, asker.Asker) (string, error) {
	return func(raw string, user asker.Asker) (string, error) {
		slug, _, _, err := tl.pageLog(raw, user)
		return slug, err
	}
}

// A deleted page whose name isn't a slug is found by its name as written:
// history lists its versions, not those of the page there under the
// slugged name, and restore_page brings it back under its old name with
// its text, that neighbour untouched.
func TestADeletedPageIsFoundByItsNameAsWritten(t *testing.T) {
	wk, tl := deletedNameWiki(t)
	alice := access.AsUser("alice")
	for _, slug := range []string{"main/README", "main/Git Remote"} {
		log, err := wk.Pages.PageLog(alice, false, wk.Access.PagePathKey(slug))
		if err != nil || len(log) != 3 {
			t.Fatalf("%s's log: %d versions, %v; want 3", slug, len(log), err)
		}
		first := string(log[2].Sha.ID)
		for _, raw := range []string{slug, "/page/" + slug + ".md", strings.Replace(slug, "/", "//", 1)} {
			got, err := tl.history(storeReadsArgs("slug", raw), "", alice)
			if err != nil || !strings.HasPrefix(got, "Versions of "+slug+" (deleted: ") {
				t.Errorf("history %s: %q, %v", raw, got, err)
			}
		}
		got, err := tl.history(storeReadsArgs("slug", slug, "version", first), "", alice)
		if err != nil || !strings.Contains(got, "odd one") || strings.Contains(got, "neighbour") {
			t.Errorf("history %s, its first version: %q, %v", slug, got, err)
		}
		got, err = writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", slug, "version", first), "", alice)
		if err != nil || !strings.HasPrefix(got, "Brought back the deleted page "+slug+" as of ") {
			t.Errorf("restore_page %s: %q, %v", slug, got, err)
		}
		if text, err := tl.pageText(slug); err != nil || !strings.Contains(text, "odd one") {
			t.Errorf("%s restored: %q, %v", slug, text, err)
		}
	}
	if text, err := tl.pageText("main/git-remote"); err != nil || !strings.Contains(text, "neighbour two") {
		t.Errorf("the neighbour after the restores: %q, %v", text, err)
	}
	if there, err := wk.Pages.PageThere(nil, "main/readme"); there || err != nil {
		t.Errorf("a page main/readme was made (%v)", err)
	}
}

// A name no page ever had is slugged as before: to the page there under
// its slug, else to the slug a new page gets, the guides' too.
func TestANameWithoutVersionsIsStillSlugged(t *testing.T) {
	_, tl := deletedNameWiki(t)
	alice := access.AsUser("alice")
	for raw, want := range map[string]string{
		"main/GIT Remote": "main/git-remote", "main/git-remote": "main/git-remote",
		"main/Brand New": "main/brand-new", "main/readme": "main/readme",
	} {
		for name, read := range map[string]func(string, asker.Asker) (string, error){
			"history": deletedNameSeen(tl), "pageOrNewSlug": tl.pageOrNewSlug, "guidedSlug": tl.guidedSlug} {
			if got, err := read(raw, alice); got != want || err != nil {
				t.Errorf("%s %q: %q, %v; want %s", name, raw, got, err, want)
			}
		}
	}
	got, err := writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", "main/README", "content", "# New\n"), "", alice)
	if err != nil || !strings.Contains(got, "main/readme") {
		t.Errorf("a new page of a deleted one's name: %q, %v; want main/readme", got, err)
	}
}

// Who doesn't see dev, bob and a connection of alice's not given it, is
// refused a deleted page of it as a name no page ever had, and the store
// is asked of neither. Who only reads main reads the deleted page's
// history and is refused its restore as that of any name there.
func TestADeletedPagesNameTellsAnUnseenPlaceNothing(t *testing.T) {
	wk, tl := deletedNameWiki(t)
	var asked []string
	wk.Store.Routed = func(rel string) {
		if strings.HasPrefix(rel, "dev/") {
			asked = append(asked, rel)
		}
	}
	main := []string{"main"}
	for who, user := range map[string]asker.Asker{
		"bob": access.AsUser("bob"), "alice's connection given main": access.Less{NoPrivate: true, Spaces: &main}.Asker("alice"),
	} {
		for name, read := range map[string]func(string, asker.Asker) (string, error){
			"history": deletedNameSeen(tl), "pageOrNewSlug": tl.pageOrNewSlug} {
			said := func(raw, slug string) string {
				asked = nil
				got, err := read(raw, user)
				if err == nil || got != "" || len(asked) > 0 {
					t.Errorf("%s: %s %q: %q, %v, the store asked of %q", who, name, raw, got, err, asked)
					return ""
				}
				return strings.ReplaceAll(err.Error(), slug, "SLUG")
			}
			never := said("dev/NEVER", "dev/never")
			for raw, slug := range map[string]string{"dev/README": "dev/readme", "dev/Git Remote": "dev/git-remote"} {
				if got := said(raw, slug); got != never {
					t.Errorf("%s: %s %q: %q, a name never there: %q", who, name, raw, got, never)
				}
			}
		}
	}
	wk.Store.Routed = nil
	wk.Store.Settings().Users["bob"].Role = people.RoleViewer
	bob := access.AsUser("bob")
	if got, err := tl.history(storeReadsArgs("slug", "main/README"), "", bob); err != nil || !strings.HasPrefix(got, "Versions of main/README ") {
		t.Errorf("a viewer's history of main/README: %q, %v", got, err)
	}
	_, never := tl.pageOrNewSlug("main/NEVER", bob)
	if _, err := tl.pageOrNewSlug("main/README", bob); err == nil || never == nil || err.Error() != never.Error() {
		t.Errorf("a viewer's restore of main/README: %v; of a name never there: %v", err, never)
	}
}

// Where git can't give the versions of the name as written, that is said:
// never taken for none, the neighbour's name for the page's.
func TestADeletedNamesLogFailingIsNotTheNeighbour(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	_, tl := deletedNameWiki(t)
	wikitest.FailingGit(t, "")
	for name, read := range map[string]func(string, asker.Asker) (string, error){
		"history": deletedNameSeen(tl), "pageOrNewSlug": tl.pageOrNewSlug} {
		got, err := read("main/Git Remote", access.AsUser("alice"))
		if got != "" || err == nil || !strings.Contains(err.Error(), "can't be read right now") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// The old name of a page renamed to its slug is that page's, live or
// deleted since: history gives its versions, and restore_page sets it
// back, making no second page under the old name; also once it was
// renamed there by way of another name. A page made anew under the old
// name and deleted is one of its own again.
func TestARenamedPagesOldNameIsThePageItBecame(t *testing.T) {
	wk, tl := deletedNameWiki(t)
	alice := access.AsUser("alice")
	call := func(tool func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error), kv ...string) string {
		t.Helper()
		got, err := writeHeld(tl, tool, storeReadsArgs(kv...), "", alice)
		if err != nil {
			t.Fatalf("%q: %v", kv, err)
		}
		return got
	}
	plan := "# My Plan\n\nplan one\n\nthe same in both\n"
	wikitest.LandTexts(t, wk, "alice", "Add plans", map[string]*string{"main/My Plan.md": &plan, "main/Long Way.md": &plan})
	first := wikitest.HeadSHA(t, wk, "main")
	call((*Tools).renamePageTool, "slug", "main/My Plan", "new_slug", "main/my-plan")
	call((*Tools).renamePageTool, "slug", "main/Long Way", "new_slug", "main/detour")
	call((*Tools).renamePageTool, "slug", "main/detour", "new_slug", "main/long-way")
	for raw, slug := range map[string]string{"main/My Plan": "main/my-plan", "main/Long Way": "main/long-way"} {
		call((*Tools).appendToPage, "slug", slug, "content", "plan two")
		if got, err := tl.history(storeReadsArgs("slug", raw), "", alice); err != nil || !strings.HasPrefix(got, "Versions of "+slug+",") {
			t.Errorf("history %s: %q, %v", raw, got, err)
		}
		if got := call((*Tools).restorePage, "slug", raw, "version", first); !strings.HasPrefix(got, "Restored "+slug+" as of ") {
			t.Errorf("restore_page %s: %q", raw, got)
		}
		if there, err := wk.Pages.PageThere(nil, raw); there || err != nil {
			t.Errorf("a second page %s was made (%v)", raw, err)
		}
	}
	call((*Tools).deletePageTool, "slug", "main/my-plan")
	if got, err := tl.pageOrNewSlug("main/My Plan", alice); got != "main/my-plan" || err != nil {
		t.Errorf("the page it became deleted: %q, %v", got, err)
	}
	wikitest.LandTexts(t, wk, "alice", "Add anew", map[string]*string{"main/Long Way.md": &plan})
	other := plan + "\nchanged by the commit that deletes the other\n"
	wikitest.LandTexts(t, wk, "alice", "Tidy up", map[string]*string{"main/Long Way.md": nil, "main/long-way.md": &other})
	if got, err := tl.pageOrNewSlug("main/Long Way", alice); got != "main/Long Way" || err != nil {
		t.Errorf("made anew and deleted: %q, %v", got, err)
	}
}

// A typed climb is refused for a deleted page as for a new one, though it
// would land on a page alice sees.
func TestADeletedPageIsNotFoundByAClimb(t *testing.T) {
	_, tl := deletedNameWiki(t)
	for _, raw := range []string{"main/../dev/README", "dev/./README"} {
		for name, read := range map[string]func(string, asker.Asker) (string, error){
			"history": deletedNameSeen(tl), "pageOrNewSlug": tl.pageOrNewSlug} {
			if got, err := read(raw, access.AsUser("alice")); err == nil || !strings.Contains(err.Error(), "is not a usable page name") {
				t.Errorf("%s %s: %q, %v", name, raw, got, err)
			}
		}
	}
}

// Git is asked only of a deleted page's name: with git failing, a page
// that is there is found by its odd name, and the guides for a new or a
// deleted one are read.
func TestAnOddNameAsksGitOnlyWhereThePageIsGone(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk, tl := deletedNameWiki(t)
	odd := "# Odd\n"
	wikitest.LandTexts(t, wk, "alice", "Add", map[string]*string{"main/Is There.md": &odd})
	wikitest.FailingGit(t, "")
	alice := access.AsUser("alice")
	if got, err := tl.pageOrNewSlug("main/Is There", alice); got != "main/Is There" || err != nil {
		t.Errorf("a page there: %q, %v", got, err)
	}
	for _, raw := range []string{"main/Brand New", "main/README"} {
		if got, err := tl.readGuides(storeReadsArgs("slug", raw), "", alice); err != nil {
			t.Errorf("read_guides %s: %q, %v", raw, got, err)
		}
	}
}
