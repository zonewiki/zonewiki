package search_test

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// partUnreadWiki: alice in zeta, bob in dev and zeta, carol an admin in
// neither; "ferry" is on a page or two and in a task of each place, and a
// page of main and one of dev name a task.
func partUnreadWiki(t *testing.T) *searchWiki {
	t.Helper()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol")
	wk.Settings().Users["carol"].Role = "admin"
	storetest.GitOn(t, wk.Store, "dev", "zeta")
	mine := searchNewTask(t, wk, "alice", "Paint the ferry", false)
	devs := searchNewTask(t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
	for rel, text := range map[string]string{
		"main/a.md": "# A\n\nThe ferry leaves.\n", "main/t.md": "# T\n\nferry [[task:" + mine.ID + "]]\n",
		"zeta/a.md": "# Z\n\nA ferry in zeta.\n", "dev/a.md": "# Dev\n\nThe ferry of dev.\n", "dev/b.md": "# Dev b\n\nferry ferry\n",
		"dev/t.md": "# Dev t\n\nferry [[task:" + devs.ID + "]]\n",
	} {
		searchByHand(t, wk, rel, &text)
	}
	return wk
}

// partUnreadShut: what is at folder can't be read: on git the folder, in the
// SQLite store the row of the file rel in it. The answer mends it.
func partUnreadShut(t *testing.T, wk *searchWiki, folder, rel string) (mend func()) {
	t.Helper()
	if !storetest.KeptWhole() {
		dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder))
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
		mend = func() { _ = os.Chmod(dir, 0o755) }
		t.Cleanup(mend)
		return mend
	}
	stamp := func(to string) (was string) {
		db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(wk.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := db.QueryRow("SELECT stamp FROM entries WHERE rel = ?", folder+"/"+rel).Scan(&was); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("UPDATE entries SET stamp = ? WHERE rel = ?", to, folder+"/"+rel); err != nil {
			t.Fatal(err)
		}
		return was
	}
	was := stamp("broken")
	return func() { stamp(was) }
}

// partUnreadFound: all a search for ferry hands user, with the scores and
// the size of the index it is counted in; the error of one refused, whose
// indexes must then be empty.
func partUnreadFound(t *testing.T, wk *searchWiki, user access.Asker) (string, error) {
	t.Helper()
	rq := &shared.Req{User: user}
	refused := wk.PagesListed(rq)
	var b strings.Builder
	for _, x := range []*search.DocIndex{wk.SearchIndex(rq), wk.ChunkIndex(rq)} {
		n := len(searchDocsOf(x))
		if refused != nil && n != 0 {
			t.Errorf("%s, refused, has an index of %d docs", user.Name, n)
		}
		fmt.Fprintf(&b, "%d docs\n", n)
	}
	for _, d := range wk.Retrieve(rq, "ferry", 20, "", false) {
		text, _ := d.Body(wk.Search)
		fmt.Fprintf(&b, "%s %s %q\n", d.Slug, d.Title, text)
	}
	return b.String(), refused
}

// partUnreadReads: how many pages are read to make the docs user searches (a
// changed one's words are read again for its index).
func partUnreadReads(t *testing.T, wk *searchWiki, user access.Asker) int64 {
	t.Helper()
	before, rq := wk.PageReads.Load(), &shared.Req{User: user}
	if err := wk.PagesListed(rq); err != nil {
		t.Fatal(err)
	}
	wk.PageSearchDocs(rq)
	wk.ChunkDocs(rq)
	return wk.PageReads.Load() - before
}

// partUnreadCases: what of dev can't be read.
var partUnreadCases = map[string][2]string{"dev": {"dev", "a.md"}, "dev's tasks": {"dev/_tasks", "lists/general/tasks.json"}}

// While dev can't be read, or its tasks alone, whoever doesn't see it finds
// what they find in a healthy wiki, to the byte; who sees it is refused, as
// is who joins it meanwhile, and Zonewiki itself. No page is read again
// for it, by a page with [[task:…]] neither, not when dev is back, unless
// it changed; what was deleted meanwhile is gone.
func TestASearchPastAPartThatCantBeRead(t *testing.T) {
	for name, shut := range partUnreadCases {
		t.Run(name, func(t *testing.T) {
			wk := partUnreadWiki(t)
			narrowed := access.Asker{Name: "bob", OnlySpaces: true, Spaces: []string{"main"}}
			outside := map[string]access.Asker{"alice": access.AsUser("alice"), "carol": access.AsUser("carol"),
				"a visitor": access.AsUser(store.Visitor), "bob in main alone": narrowed}
			bob := access.AsUser("bob")
			before := map[string]string{}
			for who, user := range outside {
				got, err := partUnreadFound(t, wk, user)
				if err != nil {
					t.Fatal(who, err)
				}
				before[who] = got
			}
			bobs, err := partUnreadFound(t, wk, bob)
			if err != nil || !strings.Contains(bobs, "Sink the ferry") || !strings.Contains(bobs, "dev/b") {
				t.Fatalf("bob: %v\n%s", err, bobs)
			}

			devs := search.DocPlace{Place: wk.PlaceOf("dev/a")}
			index := wk.SearchIndexCache.Places[devs].Base
			mend := partUnreadShut(t, wk, shut[0], shut[1])
			check := func() {
				t.Helper()
				for who, user := range outside {
					if got, err := partUnreadFound(t, wk, user); err != nil || got != before[who] {
						t.Errorf("%s: %v\n%s\nwant as before:\n%s", who, err, got, before[who])
					}
				}
				for who, user := range map[string]access.Asker{"bob": bob, "Zonewiki": {}} {
					if _, err := partUnreadFound(t, wk, user); !errors.Is(err, search.ErrPartUnread) {
						t.Errorf("%s: %v; want refused", who, err)
					}
				}
			}
			check() // pages that name a task are made anew once, as the tasks changed
			reads := wk.PageReads.Load()
			check()
			if n := wk.PageReads.Load() - reads; n != 0 {
				t.Errorf("%d pages read again while it stays unread", n)
			}
			mend()
			if n := partUnreadReads(t, wk, bob); n > 2 { // main/t and dev/t name tasks
				t.Errorf("%d pages read for dev's return", n)
			}
			if got, err := partUnreadFound(t, wk, bob); err != nil || got != bobs {
				t.Errorf("bob, mended: %v\n%s\nwant as before:\n%s", err, got, bobs)
			}
			if wk.SearchIndexCache.Places[devs].Base != index {
				t.Error("the index of dev's pages was built again")
			}

			partUnreadShut(t, wk, shut[0], shut[1])
			searchWriteSpace(t, wk, "dev", "members = alice, bob\n")
			if _, err := partUnreadFound(t, wk, access.AsUser("alice")); !errors.Is(err, search.ErrPartUnread) {
				t.Errorf("alice, in dev now: %v; want refused", err)
			}
		})
	}
}

// What changed in dev while it couldn't be read is read when it is back,
// what was deleted is gone; the same after a start with dev unread, whose
// docs come from its index files.
func TestAPartBackIsReadWhereItChanged(t *testing.T) {
	for _, start := range []bool{false, true} {
		t.Run(fmt.Sprintf("a start %v", start), func(t *testing.T) {
			wk := partUnreadWiki(t)
			wk.WriteIndexFiles = true
			bob, alice := access.AsUser("bob"), access.AsUser("alice")
			for _, user := range []access.Asker{alice, bob} {
				if _, err := partUnreadFound(t, wk, user); err != nil {
					t.Fatal(err)
				}
			}
			mend := partUnreadShut(t, wk, "dev", "a.md")
			if start {
				restartSearch(wk)
			}
			if _, err := partUnreadFound(t, wk, alice); err != nil {
				t.Fatal(err)
			}
			mend()
			changed := "# Dev b\n\nThe ferry was changed.\n"
			searchByHand(t, wk, "dev/b.md", &changed)
			if n := partUnreadReads(t, wk, bob); n > 3 { // dev/b, and main/t and dev/t, which name tasks
				t.Errorf("%d pages read for dev's return", n)
			}
			got, err := partUnreadFound(t, wk, bob)
			if err != nil || !strings.Contains(got, "was changed") || !strings.Contains(got, "of dev") {
				t.Errorf("bob: %v\n%s", err, got)
			}
			searchByHand(t, wk, "dev/b.md", nil)
			if got, err := partUnreadFound(t, wk, bob); err != nil || strings.Contains(got, "dev/b") {
				t.Errorf("dev/b, deleted: %v\n%s", err, got)
			}
		})
	}
}

// The vectors of what can't be read stay, and nothing is embedded anew for
// its being away nor for its return.
func TestTheVectorsOfAPartThatCantBeReadStay(t *testing.T) {
	for name, shut := range partUnreadCases {
		t.Run(name, func(t *testing.T) {
			wk := partUnreadWiki(t)
			x, err := wk.SemanticForTest(`{"name":"fake:concepts","model_name":"fake","concepts":{"ferry":0,"paint":1,"sink":2},"dim":4}`)
			if err != nil {
				t.Fatal(err)
			}
			if !x.Sync() || x.Sync() {
				t.Fatal("not in line after one sync")
			}
			mend := partUnreadShut(t, wk, shut[0], shut[1])
			if x.Sync() {
				t.Error("the index changed as dev couldn't be read")
			}
			mend()
			if x.Sync() {
				t.Error("the index changed as dev was back")
			}
		})
	}
}

// One task file that can't be read as tasks (of dev, or of main, whose tasks
// everyone sees) refuses nobody: its tasks alone aren't found, by nobody,
// until it is mended, and nobody's vector goes.
func TestASearchPastATaskFileThatIsBroken(t *testing.T) {
	for space, title := range map[string]string{"dev": "Sink the ferry", "main": "Moor the ferry"} {
		t.Run(space, func(t *testing.T) {
			wk := partUnreadWiki(t)
			searchNewTask(t, wk, "alice", "Moor the ferry", false, "list", "general")
			x, err := wk.SemanticForTest(`{"name":"fake:concepts","model_name":"fake","concepts":{"ferry":0,"paint":1,"sink":2},"dim":4}`)
			if err != nil {
				t.Fatal(err)
			}
			x.Sync()
			owner := taskmodel.SharedOwner()
			if space == "dev" {
				owner = taskmodel.SpaceOwner("dev")
			}
			rel, _ := wk.WikiRel(wk.TaskFiles.PathIn(owner, "general", "tasks.json"))
			was := searchFileTextOf(t, wk, rel)
			healthy := map[string]string{}
			for _, who := range []string{"alice", "bob"} {
				if healthy[who], err = partUnreadFound(t, wk, access.AsUser(who)); err != nil {
					t.Fatal(err)
				}
			}
			if !strings.Contains(healthy["bob"], title) {
				t.Fatalf("no %q:\n%s", title, healthy["bob"])
			}
			broken := "{not tasks"
			searchByHand(t, wk, rel, &broken)
			for _, who := range []string{"alice", "bob"} {
				got, err := partUnreadFound(t, wk, access.AsUser(who))
				if err != nil || !strings.Contains(got, "main/a") || strings.Contains(got, title) {
					t.Errorf("%s: %v; want all but %q:\n%s", who, err, title, got)
				}
				if who == "alice" && space == "dev" && got != healthy[who] {
					t.Errorf("alice:\n%s\nwant as before:\n%s", got, healthy[who])
				}
				if docs, err := wk.TaskDocsFor(&shared.Req{User: access.AsUser(who)}); err != nil || len(docs) == 0 {
					t.Errorf("%s's tasks: %d, %v", who, len(docs), err)
				}
			}
			if x.Sync() {
				t.Error("the vectors changed")
			}
			searchByHand(t, wk, rel, &was)
			for who, want := range healthy {
				if got, err := partUnreadFound(t, wk, access.AsUser(who)); err != nil || got != want {
					t.Errorf("%s, mended: %v\n%s\nwant as before:\n%s", who, err, got, want)
				}
			}
		})
	}
}

// A search of filters alone sorts by the day, so pages edited on one day
// tie: they stand in one order whether dev can be read or not, in spaces
// whose names begin alike too. So do the pages as their vectors are made.
func TestTiesStandAlikeBesideAnUnreadPart(t *testing.T) {
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:main-x", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev", "main-x")
	text := "# A\n\nThe ferry.\n"
	for _, rel := range []string{"main-x/a.md", "main-x/b.md", "main/a.md", "main/b.md", "dev/a.md"} {
		searchByHand(t, wk, rel, &text)
	}
	found := func() string {
		rq := &shared.Req{User: access.AsUser("alice")}
		var out []string
		for _, d := range wk.RankedDocs(textsearch.ParseQuery("is:page"), wk.SearchIndex(rq), nil, 20) {
			out = append(out, d.Slug)
		}
		return strings.Join(out, " ")
	}
	embedded := func(when string) {
		t.Helper()
		_, order, _, err := wk.SemanticSource().Files()
		order = slices.DeleteFunc(order, func(slug string) bool { return slug == "dev/a" })
		if got := strings.Join(order, " "); err != nil || got != "main/a main/b main-x/a main-x/b" {
			t.Errorf("vectors, %s: %s, %v", when, got, err)
		}
	}
	healthy := found()
	if want := "main/a main/b main-x/a main-x/b"; healthy != want {
		t.Errorf("%s; want %s", healthy, want)
	}
	embedded("all read")
	partUnreadShut(t, wk, "dev", "a.md")
	if got := found(); got != healthy {
		t.Errorf("dev unread: %s; want as before: %s", got, healthy)
	}
	embedded("dev unread")
}

// dev's tasks fail after a search asked whether all could be read
// (PagesListed) and before it read them: asked again after it, who sees dev
// is refused, and who doesn't isn't.
func TestTasksThatFailWhileASearchRunsRefuseIt(t *testing.T) {
	for name, index := range map[string]func(wk *searchWiki, rq *shared.Req) *search.DocIndex{
		"the pages'":    func(wk *searchWiki, rq *shared.Req) *search.DocIndex { return wk.SearchIndex(rq) },
		"the sections'": func(wk *searchWiki, rq *shared.Req) *search.DocIndex { return wk.ChunkIndex(rq) },
	} {
		t.Run(name, func(t *testing.T) {
			wk := partUnreadWiki(t)
			asked := map[string]*shared.Req{}
			for _, who := range []string{"alice", "bob"} {
				asked[who] = &shared.Req{User: access.AsUser(who)}
				if err := wk.PagesListed(asked[who]); err != nil {
					t.Fatal(err)
				}
			}
			shut := partUnreadCases["dev's tasks"]
			partUnreadShut(t, wk, shut[0], shut[1])
			for who, rq := range asked {
				index(wk, rq)
				if err := wk.PagesListed(rq); errors.Is(err, search.ErrPartUnread) != (who == "bob") {
					t.Errorf("%s: %v", who, err)
				}
			}
		})
	}
}

// Only dev's objects of git are gone: a search reads the files, so everyone
// finds what they found.
func TestASearchWithoutASpacesObjects(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only git has objects")
	}
	wk := partUnreadWiki(t)
	healthy := map[string]string{}
	for _, who := range []string{"alice", "bob"} {
		got, err := partUnreadFound(t, wk, access.AsUser(who))
		if err != nil {
			t.Fatal(err)
		}
		healthy[who] = got
	}
	objects := filepath.Join(wk.Cfg.Data, "dev", ".git", "objects")
	if err := os.Rename(objects, filepath.Join(t.TempDir(), "objects")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, start := range []bool{false, true} {
		if start {
			restartSearch(wk)
		}
		for who, want := range healthy {
			if got, err := partUnreadFound(t, wk, access.AsUser(who)); err != nil || got != want {
				t.Errorf("%s, a start %v: %v\n%s\nwant as before:\n%s", who, start, err, got, want)
			}
		}
	}
}

// searchFileTextOf: the text of the file rel as the wiki's store has it.
func searchFileTextOf(t *testing.T, wk *searchWiki, rel string) string {
	t.Helper()
	f, err := wk.FileStore().Open(t.Context(), rel)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The docs PageDocsFor hands out are those of the pages its user finds as it
// is asked, not as they were listed; a page they find without a doc, as it
// was made after the listing, refuses them all, and no one else; one gone
// since refuses nobody.
func TestPageDocsForAreThoseItsUserFindsNow(t *testing.T) {
	wk := partUnreadWiki(t)
	found := func(rq *shared.Req) string {
		docs, err := wk.PageDocsFor(rq)
		if err != nil {
			return err.Error()
		}
		var slugs []string
		for _, d := range docs {
			slugs = append(slugs, d.Slug)
		}
		return strings.Join(slugs, " ")
	}
	alice, bob := &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("bob")}
	if a, b := found(alice), found(bob); a != "main/a main/t zeta/a" || b != "dev/a dev/b dev/t main/a main/t zeta/a" {
		t.Fatalf("alice %q, bob %q", a, b)
	}
	searchWriteSpace(t, wk, "zeta", "members = bob\n")
	if a := found(alice); a != "main/a main/t" {
		t.Errorf("alice, out of zeta since the listing: %q", a)
	}

	alice, bob = &shared.Req{User: access.AsUser("alice")}, &shared.Req{User: access.AsUser("bob")}
	for _, rq := range []*shared.Req{alice, bob} {
		if err := wk.PagesListed(rq); err != nil {
			t.Fatal(err)
		}
	}
	text := "# New\n"
	searchByHand(t, wk, "dev/new.md", &text)
	if a, b := found(alice), found(bob); a != "main/a main/t" || b != search.ErrPartUnread.Error() {
		t.Errorf("a page of dev without a doc: alice %q, bob %q; want bob alone refused", a, b)
	}
	searchByHand(t, wk, "dev/new.md", nil)
	if b := found(bob); b != "dev/a dev/b dev/t main/a main/t zeta/a" {
		t.Errorf("that page gone: bob %q; want the others' docs", b)
	}
	partUnreadShut(t, wk, "dev", "a.md")
	if b := found(&shared.Req{User: access.AsUser("bob")}); b != search.ErrPartUnread.Error() {
		t.Errorf("dev unlisted: bob %q; want refused", b)
	}
}

// A page or folder in a listed space that the listing went past, as it
// couldn't be read, refuses who sees that space, and no one else; a folder
// of a page's name is no page, and refuses nobody.
func TestPageDocsForRefuseBesideAFolderThatCantBeRead(t *testing.T) {
	wk := partUnreadWiki(t)
	text := "# Deep\n"
	searchByHand(t, wk, "dev/sub/deep.md", &text)
	refused := func(who string) bool {
		t.Helper()
		_, err := wk.PageDocsFor(&shared.Req{User: access.AsUser(who)})
		if err != nil && !errors.Is(err, search.ErrPartUnread) {
			t.Fatal(err)
		}
		return err != nil
	}
	if !storetest.KeptWhole() {
		if err := os.Mkdir(filepath.Join(wk.Cfg.Data, "dev", "folder.md"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if refused("alice") || refused("bob") {
		t.Fatal("refused with every page read")
	}
	for _, shut := range []string{"dev/sub", "dev/sub/deep.md"} {
		if shut == "dev/sub/deep.md" && storetest.KeptWhole() {
			break // a row has no mode of its own: broken above
		}
		mend := partUnreadShut(t, wk, shut, "deep.md")
		if a, b := refused("alice"), refused("bob"); a || !b {
			t.Errorf("%s unread: alice refused %v, bob %v; want bob alone", shut, a, b)
		}
		mend()
		if refused("bob") {
			t.Errorf("bob, %s read again: refused", shut)
		}
	}
}

// partUnreadWays: a search as search_wiki makes it (Retrieve) and as the web
// does (SearchIndex, RankedDocs), each reading the texts of what it found:
// the titles of those whose text it could.
var partUnreadWays = map[string]func(wk *searchWiki, rq *shared.Req, raw, under string, notes bool) string{
	"the tools'": func(wk *searchWiki, rq *shared.Req, raw, under string, notes bool) string {
		return partUnreadTitles(wk, wk.Retrieve(rq, raw, 20, under, notes))
	},
	"the web's": func(wk *searchWiki, rq *shared.Req, raw, _ string, _ bool) string {
		hidden := wk.DocHider(rq)
		return partUnreadTitles(wk, wk.RankedDocs(textsearch.ParseQuery(raw), wk.SearchIndex(rq), func(d *search.SearchDoc) bool { return !hidden(d) }, 20))
	},
}

func partUnreadTitles(wk *searchWiki, docs []*search.SearchDoc) string {
	var titles []string
	for _, d := range docs {
		if _, ok := d.Body(wk.Search); ok {
			titles = append(titles, d.Title)
		}
	}
	return strings.Join(titles, ", ")
}

// partUnreadAsk: what a search of who's for raw finds, and whether it is
// told that something was left out.
func partUnreadAsk(t *testing.T, wk *searchWiki, way, who, raw string) (found string, told bool) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(who)}
	if err := wk.PagesListed(rq); err != nil {
		t.Fatal(err)
	}
	found = partUnreadWays[way](wk, rq, raw, "", false)
	return found, wk.LeftOut(rq, textsearch.ParseQuery(raw), "", false)
}

// A text that fails to be read again for a doc made before, a task's as its
// index is made or a page's as it is shown, is told to who sees it and
// logged once, whichever way is searched, and found again once it can be
// read, after a start too: nothing made without it is kept.
func TestATextThatFailedOnceIsToldAndFoundAgainOnSQLite(t *testing.T) { // no t.Parallel: StderrOf
	if !storetest.KeptWhole() {
		t.Skip("a read that fails is a double's of the SQLite store")
	}
	sqlite := storetest.OpenerInUse().Open
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) { return sqlite }, "", wrap)
	for way := range partUnreadWays {
		for _, files := range []bool{false, true} {
			for what, c := range map[string]struct{ fails, raw, title, logged string }{
				"a task":           {"Open dev/_tasks/lists/general/tasks.json", "kumquat", "Eat fruit", "dev/_tasks/lists/general/tasks.json"},
				"a task, a phrase": {"Open dev/_tasks/lists/general/tasks.json", `"a kumquat"`, "Eat fruit", "dev/_tasks/lists/general/tasks.json"},
				"a page":           {"Read dev/a", `"ferry of dev"`, "Dev", "dev/a"},
			} {
				t.Run(fmt.Sprintf("%s, %s, index files %v", way, what, files), func(t *testing.T) {
					wk := partUnreadWiki(t)
					wk.WriteIndexFiles = files
					searchNewTask(t, wk, "bob", "Eat fruit", false, "list", "dev/general", "description", "a kumquat")
					if what == "a page" { // its index is there, its text isn't kept
						partUnreadAsk(t, wk, way, "bob", c.raw)
						wk.DocTexts = search.TextCache{}
					} else { // its record is there, its index isn't
						wk.TaskSearchDocs()
						wk.TaskFiles.ForgetParsed()
					}
					*fail = c.fails
					for i := range 2 {
						said := plaintest.StderrOf(t, func() {
							if found, told := partUnreadAsk(t, wk, way, "bob", c.raw); strings.Contains(found, c.title) || !told {
								t.Errorf("bob found %q, told %v; want told", found, told)
							}
						})
						if _, told := partUnreadAsk(t, wk, way, "alice", c.raw); told {
							t.Error("alice, who doesn't see dev, is told")
						}
						if n := strings.Count(said, c.logged); n != 1-i {
							t.Errorf("search %d: logged %d times, want %d:\n%s", i+1, n, 1-i, said)
						}
					}
					*fail = ""
					for _, when := range []string{"mended", "again", "after a start"} {
						if when == "after a start" {
							restartSearch(wk)
						}
						if found, told := partUnreadAsk(t, wk, way, "bob", c.raw); !strings.Contains(found, c.title) || told {
							t.Errorf("%s: bob found %q, told %v; want %q", when, found, told, c.title)
						}
					}
				})
			}
		}
	}
}

// A task whose file fails to be read again as its text is to be embedded is
// left for the next sync, with no vector until then: one of no text, kept
// under the task's hash, would stay when the file can be read again.
func TestATaskUnreadAsItIsEmbeddedIsLeftForTheNextSyncOnSQLite(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a read that fails is a double's of the SQLite store")
	}
	sqlite := storetest.OpenerInUse().Open
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) { return sqlite }, "", wrap)
	wk := partUnreadWiki(t)
	const spec = `{"name":"fake:concepts","model_name":"fake","concepts":{"ferry":0,"paint":1,"sink":2,"kumquat":3},"dim":4,"task_min_score":0.5}`
	x, err := wk.SemanticForTest(spec)
	if err != nil {
		t.Fatal(err)
	}
	x.Sync()
	searchNewTask(t, wk, "bob", "Eat a kumquat", false, "list", "dev/general")
	wk.TaskSearchDocs() // its record is there, its text isn't kept
	wk.TaskFiles.ForgetParsed()
	*fail = "Open dev/_tasks/lists/general/tasks.json"
	for range 2 {
		if x.Sync() {
			t.Error("unread: the index changed")
		}
	}
	*fail = ""
	for _, when := range []string{"read again", "after a start"} {
		if when == "after a start" {
			if x, err = wk.SemanticForTest(spec); err != nil {
				t.Fatal(err)
			}
		}
		x.Sync()
		if got := x.SearchTasks("kumquat", nil, 10); len(got) != 1 {
			t.Errorf("%s: found %v, want the task", when, got)
		}
	}
}

// A page gone since it was listed is not one left out, neither where its doc
// is made nor where a kept doc's text is read again.
func TestAPageGoneSinceItWasListedIsNotLeftOut(t *testing.T) {
	for way, find := range partUnreadWays {
		for _, kept := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, docs kept %v", way, kept), func(t *testing.T) {
				wk := partUnreadWiki(t)
				const raw = `"ferry of dev"`
				if kept {
					if found, _ := partUnreadAsk(t, wk, way, "bob", raw); found != "Dev" {
						t.Fatalf("found %q", found)
					}
					wk.DocTexts = search.TextCache{}
				}
				rq := &shared.Req{User: access.AsUser("bob")}
				if err := wk.PagesListed(rq); err != nil {
					t.Fatal(err)
				}
				searchByHand(t, wk, "dev/a.md", nil)
				if found := find(wk, rq, raw, "", false); found != "" || wk.LeftOut(rq, textsearch.ParseQuery(raw), "", false) {
					t.Errorf("found %q, told %v; want neither", found, wk.LeftOut(rq, textsearch.ParseQuery(raw), "", false))
				}
			})
		}
	}
}

// Lists that couldn't be read (Req.TasksPart) are told of only where the
// search takes tasks; in:'s place doesn't tell whose lists they are.
func TestListsLeftOutAreToldWhereTasksAreSearched(t *testing.T) {
	wk := partUnreadWiki(t)
	for _, c := range []struct {
		raw, under  string
		notes, told bool
	}{
		{raw: "ferry", told: true}, {raw: "ferry is:task", told: true}, {raw: "ferry is:done", told: true}, {raw: "ferry in:main", told: true},
		{raw: "ferry is:page"}, {raw: "ferry -is:task"}, {raw: "ferry", under: "main"}, {raw: "ferry", notes: true},
	} {
		if got := wk.LeftOut(&shared.Req{User: access.AsUser("bob"), TasksPart: true}, textsearch.ParseQuery(c.raw), c.under, c.notes); got != c.told {
			t.Errorf("%+v: told %v", c, got)
		}
	}
}

// A search tells its door that it may lack something (LeftOut) only for a
// page its user finds, of what was asked for (the folder, the notes alone,
// the query's is: and in:), also while a space they don't see can't be
// listed, when the pages are listed part by part.
func TestASearchSaysWhatItLeftOutOfWhatWasAsked(t *testing.T) {
	searchOnDiskOnly(t, "a file and a folder with a mode")
	for _, apart := range []bool{false, true} {
		for shut, about := range map[string]string{"main/sub/deep.md": "main", "main/sub": "main", "zeta/a.md": "zeta"} {
			t.Run(fmt.Sprintf("%s, dev unlisted %v", shut, apart), func(t *testing.T) {
				wk := partUnreadWiki(t)
				text := "# Deep\n\nA ferry\n"
				searchByHand(t, wk, "main/sub/deep.md", &text)
				partUnreadShut(t, wk, shut, "")
				if apart {
					partUnreadShut(t, wk, "dev", "")
				}
				for who, sees := range map[string]bool{"alice": true, "carol": about == "main"} {
					for _, c := range []struct {
						q, under string
						notes    bool
						told     bool
					}{
						{q: "ferry", told: true}, {q: "zeppelin", told: true}, {q: "ferry", under: about, told: true},
						{q: "ferry", under: "main/sub", told: about == "main"}, {q: "ferry", under: "main/other"}, {q: "ferry", notes: true},
						{q: "ferry in:" + about, told: true}, {q: "ferry -in:" + about}, {q: "ferry is:page", told: true},
						{q: "ferry is:task"}, {q: "ferry is:note"},
					} {
						rq := &shared.Req{User: access.AsUser(who)}
						if err := wk.PagesListed(rq); err != nil {
							t.Fatal(err)
						}
						wk.Retrieve(rq, c.q, 20, c.under, c.notes)
						if got := wk.LeftOut(rq, textsearch.ParseQuery(c.q), c.under, c.notes); got != (sees && c.told) {
							t.Errorf("%s, %+v: told %v", who, c, got)
						}
					}
				}
			})
		}
	}
}
