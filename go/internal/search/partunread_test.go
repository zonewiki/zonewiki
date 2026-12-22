package search_test

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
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
	if store.OpenerInUse() == nil {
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

// A task file that is there but can't be read as tasks is not one without
// tasks: who sees its space is refused, until it is mended.
func TestASearchPastATaskFileThatIsBroken(t *testing.T) {
	wk := partUnreadWiki(t)
	rel, _ := wk.WikiRel(wk.TaskFiles.PathIn(taskmodel.SpaceOwner("dev"), "general", "tasks.json"))
	was := searchFileTextOf(t, wk, rel)
	broken := "{not tasks"
	searchByHand(t, wk, rel, &broken)
	for range 2 {
		if _, err := partUnreadFound(t, wk, access.AsUser("bob")); !errors.Is(err, search.ErrPartUnread) {
			t.Errorf("bob: %v; want refused", err)
		}
		if _, err := wk.TaskDocsFor(access.AsUser("bob")); !errors.Is(err, search.ErrPartUnread) {
			t.Errorf("bob's tasks: %v; want refused", err)
		}
		if docs, err := wk.TaskDocsFor(access.AsUser("alice")); err != nil || len(docs) == 0 {
			t.Errorf("alice's tasks: %d, %v", len(docs), err)
		}
	}
	searchByHand(t, wk, rel, &was)
	if got, err := partUnreadFound(t, wk, access.AsUser("bob")); err != nil || !strings.Contains(got, "Sink the ferry") {
		t.Errorf("bob, mended: %v\n%s", err, got)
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
