package wiki_test

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/search"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A place nobody named is no one's (place's zero value), so code that
// forgets whose something is shows it to nobody: in each way the code comes
// by such a place, no asker sees it, with users and before them, and it is
// nothing a shared place is. The paths that name no place are no one's as
// they were, and what is everyone's still is: it says so (everyone).
func TestAPlaceNobodyNamedIsNoOnes(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	root := wk.Store.Cfg.Data
	if err := os.MkdirAll(filepath.Join(root, "main", "_assets"), 0o777); err != nil {
		t.Fatal(err)
	}
	askers := func() []access.Asker {
		alice := access.AsUser("alice")
		return []access.Asker{alice, access.AsUser("bob"), access.AsUser("dana"), access.AsUser("vera"), access.AsUser(store.Visitor), access.AsUser("carol"), {},
			{Name: "alice", NoPrivate: true}, {Name: "alice", ReadOnly: true}, alice.WithSpaces([]string{"main"}), alice.WithSpaces([]string{"main", "dev"})}
	}
	// Unnamed, each way there is.
	var unset wiki.Place
	unnamed := func() map[string]wiki.Place {
		noTask, _ := wk.Shared.TaskUploadPlace(access.AsUser("alice"), "no task's id", true)
		noUpload, _, _ := wk.Shared.UploadOf("main/notes/x.md")
		return map[string]wiki.Place{
			"place{}":                    {},
			"a variable":                 unset,
			"a key a map doesn't have":   map[string]wiki.Place{"_assets/a.png": place.Everyone()}["_assets/b.png"],
			"a field":                    pages.ImportInto{}.Up,
			"a DocPlace":                 search.DocPlace{}.Place,
			"a DocPlace of tasks":        search.DocPlace{Tasks: true}.Place,
			"a task's upload, of no id":  noTask,
			"a file that is no upload's": noUpload,
		}
	}
	noOnes := func(how string, p wiki.Place) {
		t.Helper()
		for _, user := range askers() {
			if wk.Access.Sees(p, user) || wk.Access.Own(p, user) || wk.Access.Theirs(p, user) {
				t.Errorf("%s: seen by %+v", how, user)
			}
		}
		if folder, kept := p.Folder(); p.Shared() || kept || folder != "" || p.User() != "" || p.Group() != "" || p == place.Everyone() {
			t.Errorf("%s: shared %v, folder %q %v, user %q, group %q", how, p.Shared(), folder, kept, p.User(), p.Group())
		}
		if who, name := wk.Access.PlaceWho(p).String(), access.PlaceName(p); who != "nobody" || name != "" || len(wk.Access.PlaceSeers(p)) != 0 {
			t.Errorf("%s: for %s, in:%s, seen by %v", how, who, name, wk.Access.PlaceSeers(p))
		}
		if path, ok := wk.Shared.UploadPath(p, "a.png"); ok {
			t.Errorf("%s: its upload is %s", how, path)
		}
		for _, q := range []wiki.Place{place.Everyone(), wk.Access.PlaceOf("~/alice/home/x"), wk.Access.PlaceOf("dev/x"), place.PlaceOfTask("t1", taskmodel.SharedOwner()), p} {
			if wk.Access.Within(q, p) {
				t.Errorf("%s: %+v is within it", how, q)
			}
		}
	}
	// What is everyone's: every asker sees it, and it is not the place nobody named.
	everyones := func(how string, p wiki.Place) {
		t.Helper()
		for _, user := range askers() {
			if !wk.Access.Sees(p, user) {
				t.Errorf("%s: not seen by %+v", how, user)
			}
		}
		if folder, kept := p.Folder(); !p.Shared() || p != place.Everyone() || p == (wiki.Place{}) || !kept || folder != place.MainFolder() || access.PlaceName(p) != textsearch.PlaceMain ||
			!wk.Access.Within(p, place.Everyone()) || !wk.Access.Within(wk.Access.PlaceOf("~/alice/home/x"), p) {
			t.Errorf("%s: %+v isn't everyone's", how, p)
		}
		if path, ok := wk.Shared.UploadPath(p, "a.png"); !ok || path != "main/_assets/a.png" {
			t.Errorf("%s: its upload is %q, %v", how, path, ok)
		}
	}
	sharedUploads := func(how string, user access.Asker) {
		t.Helper()
		if p, ok := wk.Shared.UploadPlace(user, "main/notes/x"); !ok {
			t.Errorf("%s: no upload for a shared page", how)
		} else {
			everyones(how+": a shared page's uploads", p)
		}
		if p, name, ok := wk.Shared.UploadOf("main/_assets/a.png"); !ok || name != "a.png" {
			t.Errorf("%s: main/_assets/a.png is no upload", how)
		} else {
			everyones(how+": the wiki's uploads", p)
		}
		if !wk.Access.CanSeePath(user, "main/_assets/a.png") {
			t.Errorf("%s: %+v doesn't see the wiki's uploads", how, user)
		}
	}

	// Not named yet: main everyone's (as the main space's file says), the
	// other spaces as their paths say, and a place nobody named still no one's.
	for how, p := range unnamed() {
		noOnes("not named yet, "+how, p)
	}
	for _, slug := range []string{"main/index", "main/notes/x", "main/notes/deep/down/x", "main/private", "main/groups", "main/private/alice/diary", "main/groups/dev/x"} {
		everyones("not named yet, "+slug, wk.Access.PlaceOf(slug))
		everyones("not named yet, the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		if !wk.Access.CanSee(access.Asker{}, slug) || !wk.Access.CanWrite(access.Asker{}, slug) || !wk.Access.CanSeePath(access.Asker{}, slug+".md") || !wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("not named yet, %s isn't everyone's", slug)
		}
	}
	for _, slug := range []string{"spaces", "~/alice/home/diary", "~/x", "dev/x", "x"} {
		if p := wk.Access.PlaceOf(slug); p.Shared() || wk.Access.CanSee(access.Asker{}, slug) || wk.Access.CanSee(access.AsUser("alice"), slug) || wk.Access.CanSeePath(access.Asker{}, slug+".md") {
			t.Errorf("not named yet, %s is seen: %+v", slug, p)
		}
	}
	everyones("not named yet, the shared tasks", wk.Access.OwnerPlace(taskmodel.SharedOwner()))
	for _, owner := range []access.Owner{taskmodel.UserOwner("alice"), taskmodel.SpaceOwner("dev")} {
		if wk.Access.CanSeeTask(access.Asker{}, &access.Task{ID: "t1", Owner: owner}) || wk.Access.CanSeeList(access.Asker{}, wiki.ListInfo{Name: "l", Owner: owner}) {
			t.Errorf("not named yet, the tasks of %q are seen", owner)
		}
	}
	sharedUploads("not named yet", access.Asker{})
	// A nameless asker sees no task files: no upload place for a task,
	// named or not yet (SeesTaskCopy, ClaimUnsaved).
	if p, err := wk.Shared.TaskUploadPlace(access.Asker{}, "t1", true); err == nil {
		t.Errorf("not named yet, a nameless asker uploads for a task: %+v", p)
	}

	// With users.
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "dana", "vera")
	wk.Store.Settings().Users["dana"].Role, wk.Store.Settings().Users["vera"].Role = people.RoleAdmin, people.RoleViewer
	if p, err := wk.Shared.TaskUploadPlace(access.Asker{}, "t1", true); err == nil {
		t.Errorf("a nameless asker uploads for a task: %+v", p)
	}
	for how, p := range unnamed() {
		noOnes(how, p)
	}
	if p, ok := wk.Shared.UploadPlace(access.AsUser("bob"), "~/alice/home/x"); ok {
		t.Error("bob uploads for alice's page")
	} else {
		noOnes("an upload that is refused", p)
	}
	// A path that names no place is no one's, as it was.
	for _, slug := range []string{"~/x", "~/carol/home/x", "~/alice", "~/dev/x", "~/x/y", "~", "~/alice/nospace/x",
		"Not_A_Group/x", "~/alice/home/../../bob/../x", "spaces", "x.md", "index"} {
		noOnes(slug, wk.Access.PlaceOf(slug))
		noOnes("the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if wk.Access.CanSee(user, slug) || wk.Access.CanWrite(user, slug) || wk.Access.CanSeePath(user, slug+".md") {
				t.Errorf("%s: seen by %+v", slug, user)
			}
		}
	}
	noOnes("the tasks of what can be no group", wk.Access.OwnerPlace(taskmodel.SpaceOwner("Not_A_Group")))
	for _, user := range askers() {
		if wk.Access.CanSeeTask(user, &access.Task{ID: "t1", Owner: taskmodel.SpaceOwner("Not_A_Group")}) || wk.Access.CanSeeList(user, wiki.ListInfo{Name: "l", Owner: taskmodel.SpaceOwner("Not_A_Group")}) {
			t.Errorf("the tasks of what can be no group: seen by %+v", user)
		}
	}
	// And what is everyone's still is, in main where Zonewiki 0.7 kept a
	// user's and a group's pages (private/, groups/) and 0.9 its spaces.
	for _, slug := range []string{"main/index", "main/notes/x", "main/notes/deep/down/x", "main/notes/spaces/~/alice/x", "main/notes/private/alice/x", "main/privately/x", "main/spacesx/~alice/x",
		"main/private", "main/groups", "main/private/x", "main/private/alice/diary", "main/private/groups/dev/x", "main/groups/x", "main/groups/dev/x", "main/groups/Not_A_Group/x", "main/spaces/dev/x", "main/~/alice/x"} {
		everyones(slug, wk.Access.PlaceOf(slug))
		everyones("the doc "+slug, wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Place)
		for _, user := range askers() {
			if !wk.Access.CanSee(user, slug) || !wk.Access.CanSeePath(user, slug+".md") {
				t.Errorf("%s: not seen by %+v", slug, user)
			}
		}
		if !wk.Access.CanWrite(access.AsUser("alice"), slug) || !wk.Search.PlaceOfDoc(&search.SearchDoc{Slug: slug}).Shared() {
			t.Errorf("%s: not alice's to write, or not among the shared docs", slug)
		}
	}
	everyones("a shared list's tasks", wk.Access.OwnerPlace(taskmodel.SharedOwner()))
	everyones("the readers of a shared list's tasks", wk.Pages.TaskReaders(taskmodel.SharedOwner()))
	for _, name := range []string{"alice", "bob", "dana", "vera"} {
		if user := access.AsUser(name); !wk.Access.CanSeeTask(user, &access.Task{ID: "t1", Owner: taskmodel.SharedOwner()}) || !wk.Access.CanSeeList(user, wiki.ListInfo{Name: "l", Owner: taskmodel.SharedOwner()}) {
			t.Errorf("a shared list's tasks: not seen by %s", name)
		}
		sharedUploads(name, access.AsUser(name))
	}
}
