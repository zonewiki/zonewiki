package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/modetest"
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

// deletedNameCall: a tool that writes, called as alice, its error failing t.
func deletedNameCall(t *testing.T, tl *Tools) func(tool func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error), kv ...string) string {
	return func(tool func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error), kv ...string) string {
		t.Helper()
		got, err := writeHeld(tl, tool, storeReadsArgs(kv...), "", access.AsUser("alice"))
		if err != nil {
			t.Fatalf("%q: %v", kv, err)
		}
		return got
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

// Where git can't give the versions of the name as written, or those of
// the slugged one, that is said: never taken for none, the neighbour's
// name for the page's or a renamed page for a deleted one.
func TestADeletedNamesLogFailingIsNotTheNeighbour(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	_, tl := deletedNameWiki(t)
	for _, failing := range []string{"git-remote.md", ""} { // the log of that name alone, then every one
		wikitest.FailingGit(t, failing)
		for name, read := range map[string]func(string, asker.Asker) (string, error){
			"history": deletedNameSeen(tl), "pageOrNewSlug": tl.pageOrNewSlug} {
			got, err := read("main/Git Remote", access.AsUser("alice"))
			if got != "" || err == nil || !strings.Contains(err.Error(), "can't be read right now") {
				t.Errorf("%s, git failing at %q: %q, %v", name, failing, got, err)
			}
		}
	}
}

// Where the place of the slugged name can't be looked into (its folder
// shut, a link there), whether the page was renamed to it isn't known:
// that is said, and restore_page makes no second page.
func TestAnOldNameWhoseSlugCantBeJudgedIsAnError(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder's rights, a link")
	for what, spoil := range map[string]func(t *testing.T, folder string){
		"shut": func(t *testing.T, folder string) { modetest.Unreadable(t, folder) },
		"link": func(t *testing.T, folder string) {
			if err := os.Rename(folder, folder+"-was"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(folder+"-was", folder); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			wk, tl := deletedNameWiki(t)
			alice := access.AsUser("alice")
			plan := "# Plan\n\nplan one\n\nthe same in both\n"
			wikitest.LandTexts(t, wk, "alice", "Add a plan", map[string]*string{"main/My Folder/Plan.md": &plan})
			first := wikitest.HeadSHA(t, wk, "main")
			deletedNameCall(t, tl)((*Tools).renamePageTool, "slug", "main/My Folder/Plan", "new_slug", "main/my-folder/plan")
			spoil(t, filepath.Join(wk.Store.Cfg.Data, "main", "my-folder"))
			if got, err := tl.history(storeReadsArgs("slug", "main/My Folder/Plan"), "", alice); err == nil {
				t.Errorf("history: %q", got)
			} else if strings.HasPrefix(err.Error(), "No ") {
				t.Errorf("history says that nothing is there: %v", err)
			}
			if got, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "main/My Folder/Plan", "version", first), "", alice); err == nil {
				t.Errorf("restore_page: %q", got)
			}
			if there, err := wk.Pages.PageThere(nil, "main/My Folder/Plan"); there || err != nil {
				t.Errorf("a second page was made (%v)", err)
			}
		})
	}
}

// A file where a folder of the slugged name would be: no page is there, so
// a deleted page's name as written stays its own, its history read and the
// page brought back. A text a hand put in the slugged page's place reads as
// an edit of it: restore_page writes over it once a version holds it.
func TestAnOldNameWithAFileOrAHandsTextAtItsSlug(t *testing.T) {
	wikitest.OnDiskOnly(t, "files put there by hand")
	wk, tl := deletedNameWiki(t)
	alice, call := access.AsUser("alice"), deletedNameCall(t, tl)
	plan, byHand := "# Plan\n\nplan one\n\nthe same in both\n", "# By hand\n\nwords of its own\n"
	wikitest.LandTexts(t, wk, "alice", "Add plans", map[string]*string{"main/My Folder/Plan.md": &plan, "main/My Plan.md": &plan})
	first := wikitest.HeadSHA(t, wk, "main")
	call((*Tools).deletePageTool, "slug", "main/My Folder/Plan")
	call((*Tools).renamePageTool, "slug", "main/My Plan", "new_slug", "main/my-plan")
	for name, text := range map[string]string{"my-folder": "a file\n", "my-plan.md": byHand} {
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := tl.history(storeReadsArgs("slug", "main/My Folder/Plan"), "", alice); err != nil || !strings.HasPrefix(got, "Versions of main/My Folder/Plan (deleted: ") {
		t.Errorf("history: %q, %v", got, err)
	}
	if got, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "main/My Folder/Plan", "version", first), "", alice); err != nil || !strings.HasPrefix(got, "Brought back the deleted page main/My Folder/Plan as of ") {
		t.Errorf("restore_page: %q, %v", got, err)
	}
	if got := call((*Tools).restorePage, "slug", "main/My Plan", "version", first); !strings.HasPrefix(got, "Restored main/my-plan as of ") {
		t.Errorf("restore_page over a hand's text: %q", got)
	}
	log, err := wk.Pages.PageLog(alice, false, wk.Access.PagePathKey("main/my-plan"))
	if err != nil || len(log) < 2 {
		t.Fatalf("versions: %v, %v", log, err)
	}
	call((*Tools).restorePage, "slug", "main/my-plan", "version", string(log[1].Sha.ID))
	if got, err := tl.pageText("main/my-plan"); got != byHand || err != nil {
		t.Errorf("the hand's text from its version: %q, %v", got, err)
	}
}

// The old name of a page renamed to its slug and since moved on from
// there, or deleted, is no name of the page made there after: history
// gives the old name's own past, and restore_page brings the page back
// under the old name, the other one untouched, whether that one is
// there, deleted too, or a file no version has yet.
func TestAnOldNameIsNotThePageMadeSinceAtItsSlug(t *testing.T) {
	wk, tl := deletedNameWiki(t)
	alice := access.AsUser("alice")
	call := deletedNameCall(t, tl)
	other := "# Fresh\n\nunrelated, in words of its own\nand some more\n"
	type step func(slug string)
	remove := func(slug string) { call((*Tools).deletePageTool, "slug", slug) }
	moveOn := func(slug string) { call((*Tools).renamePageTool, "slug", slug, "new_slug", slug+"-moved-on") }
	write := func(slug string) { call((*Tools).writePage, "slug", slug, "content", other) }
	cases := map[string][]step{"Moved On": {moveOn, write}, "Then Deleted": {remove, write}, "Deleted Twice": {remove, write, remove}}
	if !storetest.KeptWhole() { // a database has no file put there by hand
		cases["By Hand"] = []step{remove, func(slug string) {
			if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, slug+".md"), []byte(other), 0o644); err != nil {
				t.Fatal(err)
			}
		}}
	}
	for name, steps := range cases {
		old, slug := "main/"+name, "main/"+strings.ReplaceAll(strings.ToLower(name), " ", "-")
		text := "# " + name + "\n\nthe old text of " + name + "\nand a line more\n"
		wikitest.LandTexts(t, wk, "alice", "Add "+name, map[string]*string{old + ".md": &text})
		first := wikitest.HeadSHA(t, wk, "main")
		call((*Tools).renamePageTool, "slug", old, "new_slug", slug)
		for _, do := range steps {
			do(slug)
		}
		before, _ := wk.Pages.PageThere(nil, slug)
		if got, err := tl.history(storeReadsArgs("slug", old), "", alice); err != nil || !strings.HasPrefix(got, "Versions of "+old+" (deleted: ") {
			t.Errorf("history %s: %q, %v", old, got, err)
		}
		if got := call((*Tools).restorePage, "slug", old, "version", first); !strings.HasPrefix(got, "Brought back the deleted page "+old+" as of ") {
			t.Errorf("restore_page %s: %q", old, got)
		}
		if got, err := tl.pageText(old); err != nil || !strings.Contains(got, "the old text of "+name) {
			t.Errorf("%s restored: %q, %v", old, got, err)
		}
		if there, err := wk.Pages.PageThere(nil, slug); there != before || err != nil {
			t.Errorf("%s there: %v (%v), before the restore %v", slug, there, err, before)
		}
		if got, err := tl.pageText(slug); before && (err != nil || got != other) {
			t.Errorf("%s after the restore of %s: %q, %v", slug, old, got, err)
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
	call := deletedNameCall(t, tl)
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
