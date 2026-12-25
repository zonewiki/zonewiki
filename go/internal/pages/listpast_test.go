package pages

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// listPastFacts: the slugs ShownStats lists for who, and of the
// request's PageFiles those they find; nil, nil where it fails.
func listPastFacts(t *testing.T, cn *Pages, who string) (facts, files []string) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(who)}
	listed, _, err := rq.ShownStats(cn.Shared)
	if err != nil {
		return nil, nil
	}
	for _, p := range listed {
		if !cn.HiddenPage(rq, p.Slug) {
			facts = append(facts, p.Slug)
		}
	}
	for _, p := range rq.PageFiles(cn.Shared) {
		if !cn.HiddenPage(rq, p.Slug) {
			files = append(files, p.Slug)
		}
	}
	slices.Sort(facts)
	slices.Sort(files)
	return facts, files
}

// listPastWant: bob, who isn't in the place that can't be listed, is
// listed all his pages, and what the request keeps for the caches every
// request shares stays empty; alice, who is, is refused.
func listPastWant(t *testing.T, cn *Pages, bobs []string) {
	t.Helper()
	if facts, files := listPastFacts(t, cn, "bob"); !slices.Equal(facts, bobs) || !slices.Equal(files, bobs) {
		t.Errorf("bob's ShownStats %q, PageFiles %q; want both %q", facts, files, bobs)
	}
	if got, _, err := (&shared.Req{User: access.AsUser("alice")}).ShownStats(cn.Shared); err == nil {
		t.Errorf("alice's ShownStats past her own unlisted place: %d pages, no error", len(got))
	}
	rq := &shared.Req{User: access.AsUser("bob")}
	rq.PageFiles(cn.Shared)
	if stats, whole, err := rq.ShownStats(cn.Shared); err != nil || whole || len(stats) != len(bobs) {
		t.Errorf("bob's ShownStats: %d pages, whole %v, %v; want %d, not whole", len(stats), whole, err, len(bobs))
	}
	if _, err := rq.ListedStats(cn.Shared); err == nil || rq.Files != nil {
		t.Errorf("the listing the shared caches take: %v, %d files kept; want its error, none", err, len(rq.Files))
	}
	if refs, _, err := cn.Backlinks(rq, "main/a"); err != nil || !slices.Equal(refs, []pagefiles.PageRef{{Slug: "~/bob/home/d", Title: "D"}}) {
		t.Errorf("bob's backlinks of main/a: %v, %v; want his page's", refs, err)
	}
}

// Another user's home that can't be listed takes no page out of bob's
// lists, on git.
func TestShownStatsPastAPlaceNotSeen(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has folders with a mode")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "# A\n", "~/alice/home/c.md": "# C\n", "~/bob/home/d.md": "# D\n\n[[/main/a]]\n"})
	bobs := []string{"main/a", "~/bob/home/d"}
	if facts, _ := listPastFacts(t, cn, "bob"); !slices.Equal(facts, bobs) {
		t.Fatalf("bob is listed %q before, want %q", facts, bobs)
	}
	locked := filepath.Join(cn.Cfg.Data, "~", "alice", "home")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("a folder of mode 0 is read all the same here")
	}
	listPastWant(t, cn, bobs)
}

// On SQLite a damaged row of a space bob isn't in, which comes before his
// pages, takes none of them out of his lists either.
func TestOnSQLiteShownStatsPastAPlaceNotSeen(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	writersLand(t, cn, "", "~/bob/home/d.md", "# D\n\n[[/main/a]]\n", false)
	bobs := []string{"main/a", "~/bob/home/d"}
	if facts, _ := listPastFacts(t, cn, "bob"); !slices.Equal(facts, bobs) {
		t.Fatalf("bob is listed %q before, want %q", facts, bobs)
	}
	listPastDamage(t, cn, "garden/b.md")
	listPastWant(t, cn, bobs)
}

// listPastDamage damages the row of rel in cn's SQLite store, at which
// every listing that comes to it fails.
func listPastDamage(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET stamp = 'broken' WHERE rel = ?", rel); err != nil {
		t.Fatal(err)
	}
}

// A page deleted once and made again is no deleted page to bob past a
// damaged row of a space he isn't in; alice, who is in it, is refused the
// list, as a page there would read as deleted.
func TestOnSQLiteDeletedPagesPastAPlaceNotSeen(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	deletedB6Gone(t, cn, "main/gone.md", "# Gone\n")
	deletedB6Gone(t, cn, "main/again.md", "# Again\n")
	writersLand(t, cn, "", "main/again.md", "# Again\n", false)
	deleted := func(who string) (slugs []string) {
		listed, err := cn.DeletedPagesFor(&shared.Req{User: access.AsUser(who)})
		if (err != nil) != (who == "alice") {
			t.Errorf("the deleted pages, to %s: %v", who, err)
		}
		for _, p := range listed {
			slugs = append(slugs, p.Slug)
		}
		return slugs
	}
	if got := deleted("bob"); !slices.Equal(got, []string{"main/gone"}) {
		t.Fatalf("deleted before, to bob: %q", got)
	}
	listPastDamage(t, cn, "garden/b.md")
	if got := deleted("bob"); !slices.Equal(got, []string{"main/gone"}) {
		t.Errorf("deleted, to bob: %q; want main/gone alone", got)
	}
	if got := deleted("alice"); len(got) != 0 {
		t.Errorf("deleted, to alice, who sees the place that can't be listed: %q; want refused", got)
	}
}

// Backlinks' listing cut to the places bob sees drops no other page's
// entry from the cache every request shares.
func TestOnSQLiteBacklinksPastAPlaceNotSeenKeepTheCache(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	if _, _, err := cn.Backlinks(&shared.Req{User: access.AsUser("alice")}, "main/a"); err != nil {
		t.Fatal(err)
	}
	listPastDamage(t, cn, "garden/b.md")
	cn.MetaMu.Lock()
	cn.metaPruned = time.Time{} // a look at every page is due again
	cn.MetaMu.Unlock()
	if _, _, err := cn.Backlinks(&shared.Req{User: access.AsUser("bob")}, "main/a"); err != nil {
		t.Fatal(err)
	}
	cn.MetaMu.Lock()
	defer cn.MetaMu.Unlock()
	if _, ok := cn.MetaCache["garden/a"]; !ok {
		t.Error("garden/a's entry is gone from the shared cache")
	}
}
