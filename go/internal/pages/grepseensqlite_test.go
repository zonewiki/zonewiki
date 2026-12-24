package pages

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// grepSeenPages: a page with the word needle in main, in garden (alice's
// alone, two there, b the second) and in alice's and bob's own spaces.
var grepSeenPages = []string{"main/a.md", "garden/a.md", "garden/b.md", "~/alice/home/c.md", "~/bob/home/d.md"}

// grepSeenSlugs: the pages who's grep for needle hits, A–Z.
func grepSeenSlugs(t *testing.T, cn *Pages, who string) []string {
	t.Helper()
	hits, err := cn.GrepPages(access.AsUser(who), "needle", false)
	if err != nil {
		t.Errorf("%s's grep: %v", who, err)
	}
	var got []string
	for _, h := range hits {
		got = append(got, h.Slug)
	}
	slices.Sort(got)
	return got
}

// grepSeenOnSQLite: a SQLite wiki of alice and bob with grepSeenPages,
// its store handed out as wrap makes it.
func grepSeenOnSQLite(t *testing.T, wrap func(storage.Store) storage.Store) *Pages {
	t.Helper()
	cn := writersOnSQLiteAs(t, wrap)
	configTake(t, cn, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", ""))
	writeSpace(t, cn, "garden", "members = alice:owns\n")
	for _, rel := range grepSeenPages {
		writersLand(t, cn, "", rel, "# P\n\nneedle\n", false)
	}
	return cn
}

// On SQLite the grep reads the pages of the places the asker sees: their
// hits are found, and no other place's page is a hit. A damaged row in a
// space they aren't in (garden/b, not its folder's first) takes none of
// their hits away; who is in it is told that the grep failed.
func TestOnSQLiteTheGrepFindsWhatTheAskerSees(t *testing.T) {
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return s })
	bobs := []string{"main/a", "~/bob/home/d"}
	if got, want := grepSeenSlugs(t, cn, "alice"), []string{"garden/a", "garden/b", "main/a", "~/alice/home/c"}; !slices.Equal(got, want) {
		t.Errorf("alice's grep hits %q, want %q", got, want)
	}
	if got := grepSeenSlugs(t, cn, "bob"); !slices.Equal(got, bobs) {
		t.Errorf("bob's grep hits %q, want %q", got, bobs)
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(cn.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET stamp = 'broken' WHERE rel = 'garden/b.md'"); err != nil {
		t.Fatal(err)
	}
	if got := grepSeenSlugs(t, cn, "bob"); !slices.Equal(got, bobs) {
		t.Errorf("past garden's damaged row bob's grep hits %q, want %q", got, bobs)
	}
	if hits, err := cn.GrepPages(access.AsUser("alice"), "needle", false); err == nil {
		t.Errorf("alice's grep over garden's damaged row: %v, no error", hits)
	}
}

// grepSeenMeanwhile: a store that calls then once its texts are read, as
// a change of the settings beside a grep does.
type grepSeenMeanwhile struct {
	storage.Store
	then *func()
}

// Texts: the store's, then then.
func (s grepSeenMeanwhile) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	err := s.Store.Texts(ctx, in, see)
	(*s.then)()
	return err
}

// Close: the store's.
func (s grepSeenMeanwhile) Close() error { return s.Store.(interface{ Close() error }).Close() }

// A page the asker can't find once the store has answered is no hit:
// alice is taken off garden's list while her grep reads it.
func TestOnSQLiteTheGrepDropsAHitNoLongerFound(t *testing.T) {
	then := func() {}
	cn := grepSeenOnSQLite(t, func(s storage.Store) storage.Store { return grepSeenMeanwhile{s, &then} })
	then = func() { writeSpace(t, cn, "garden", "members = bob:owns\n") }
	if got, want := grepSeenSlugs(t, cn, "alice"), []string{"main/a", "~/alice/home/c"}; !slices.Equal(got, want) {
		t.Errorf("alice's grep hits %q, want %q", got, want)
	}
}

// On git a folder that can't be read in a space the asker isn't in takes
// none of their hits away.
func TestGrepKeepsItsHitsPastAnUnseenUnreadableFolder(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has folders with a mode")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "needle\n", "~/alice/home/sub/c.md": "needle\n", "~/bob/home/d.md": "needle\n"})
	locked := filepath.Join(cn.Cfg.Data, "~", "alice", "home")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("a folder of mode 0 is read all the same here")
	}
	if got, want := grepSeenSlugs(t, cn, "bob"), []string{"main/a", "~/bob/home/d"}; !slices.Equal(got, want) {
		t.Errorf("bob's grep hits %q, want %q", got, want)
	}
}

// A hit whose name the listing gives no page by is dropped: git's grep
// names a file by its lines, so one with a line break in its name reads
// as another page's (main/ghost), which isn't there.
func TestGrepDropsAHitOfNoListedPage(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has a file so named")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "needle\n", "main/x\nghost.md": "needle\n"})
	if got, want := grepSeenSlugs(t, cn, "bob"), []string{"main/a"}; !slices.Equal(got, want) {
		t.Errorf("bob's grep hits %q, want %q", got, want)
	}
}

// Where the SQLite store can't list its folders, or the pages of those the
// asker sees, the grep is refused.
func TestOnSQLiteTheGrepRefusesWhereTheStoreCantList(t *testing.T) {
	x3GrepRefusesWhereTheStoreCantList(t)
}

// A folder of a space the asker sees that can't be listed refuses their
// grep, at whatever depth; who isn't in the space gets their hits.
func TestGrepRefusesPastASeenUnreadableFolder(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("only a wiki kept as files on disk has folders with a mode")
	}
	cn := grepStoresWiki(t, map[string]string{"main/a.md": "needle\n", "~/alice/home/a.md": "needle\n", "~/alice/home/b/a.md": "needle\n", "~/alice/home/b/shut/c.md": "needle\n"})
	locked := filepath.Join(cn.Cfg.Data, "~", "alice", "home", "b", "shut") // past b/a.md, by which b is listed as a folder
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("a folder of mode 0 is read all the same here")
	}
	if hits, err := cn.GrepPages(access.AsUser("alice"), "needle", false); err == nil {
		t.Errorf("alice's grep past her unreadable folder: %v, no error", hits)
	}
	if got, want := grepSeenSlugs(t, cn, "bob"), []string{"main/a"}; !slices.Equal(got, want) {
		t.Errorf("bob's grep hits %q, want %q", got, want)
	}
}
