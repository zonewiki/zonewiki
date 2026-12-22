package pages

import (
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// listPastFacts: the slugs ListedFacts lists for who, and of the
// request's PageFiles those they find; nil, nil where it fails.
func listPastFacts(t *testing.T, cn *Pages, who string) (facts, files []string) {
	t.Helper()
	rq := &shared.Req{User: access.AsUser(who)}
	listed, err := cn.ListedFacts(rq)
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
		t.Errorf("bob's ListedFacts %q, PageFiles %q; want both %q", facts, files, bobs)
	}
	if got, err := cn.ListedFacts(&shared.Req{User: access.AsUser("alice")}); err == nil {
		t.Errorf("alice's ListedFacts past her own unlisted place: %d pages, no error", len(got))
	}
	rq := &shared.Req{User: access.AsUser("bob")}
	rq.PageFiles(cn.Shared)
	if stats, whole, err := rq.ShownStats(cn.Shared); err != nil || whole || len(stats) != len(bobs) {
		t.Errorf("bob's ShownStats: %d pages, whole %v, %v; want %d, not whole", len(stats), whole, err, len(bobs))
	}
	if _, err := rq.ListedStats(cn.Shared); err == nil || rq.Files != nil {
		t.Errorf("the listing the shared caches take: %v, %d files kept; want its error, none", err, len(rq.Files))
	}
	if refs, err := cn.Backlinks(rq, "main/a"); err != nil || !slices.Equal(refs, []pagefiles.PageRef{{Slug: "~/bob/home/d", Title: "D"}}) {
		t.Errorf("bob's backlinks of main/a: %v, %v; want his page's", refs, err)
	}
}

// Another user's home that can't be listed takes no page out of bob's
// lists, on git.
func TestListedFactsPastAPlaceNotSeen(t *testing.T) {
	if store.OpenerInUse() != nil {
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
func TestOnSQLiteListedFactsPastAPlaceNotSeen(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	writersLand(t, cn, "", "~/bob/home/d.md", "# D\n\n[[/main/a]]\n", false)
	bobs := []string{"main/a", "~/bob/home/d"}
	if facts, _ := listPastFacts(t, cn, "bob"); !slices.Equal(facts, bobs) {
		t.Fatalf("bob is listed %q before, want %q", facts, bobs)
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET stamp = 'broken' WHERE rel = 'garden/b.md'"); err != nil {
		t.Fatal(err)
	}
	listPastWant(t, cn, bobs)
}
