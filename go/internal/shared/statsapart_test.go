package shared

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// statsApartOnStores: run on statsApartWiki kept on git and, under the tag
// sqlitestore, in the SQLite store (as foldersOnStores).
func statsApartOnStores(t *testing.T, run func(t *testing.T, sh *Shared)) {
	t.Helper()
	t.Run("git", func(t *testing.T) { run(t, statsApartWiki(t)) })
	t.Run("sqlite", func(t *testing.T) {
		if writersSQLiteOpen == nil {
			t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
		}
		before := storetest.OpenerInUse()
		storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)})
		t.Cleanup(func() { storetest.UseStore(before) })
		run(t, statsApartWiki(t))
	})
}

// statsApartWiki: alice in zeta, bob in dev and zeta, a page or two in each
// place.
func statsApartWiki(t *testing.T) *Shared {
	t.Helper()
	sh := testShared(t, nil)
	accesstest.Groups(t, sh.Access, nil, "alice:zeta", "bob:dev,zeta")
	storetest.GitOn(t, sh.Store, "dev", "zeta", "~/alice/home")
	sh.PageStore() // opened before the first landing
	for _, slug := range []string{"main/a", "main/z", "dev/a", "dev/b", "zeta/a", "~/alice/home/a"} {
		accesstest.LandEdit(t, sh.Access, "", slug+".md", "# "+slug+"\n", false)
	}
	return sh
}

// statsApartShut: dev can't be listed: on git its folder can't be read, in
// the SQLite store the row of dev/ page is damaged.
func statsApartShut(t *testing.T, sh *Shared, page string) {
	t.Helper()
	if !storetest.KeptWhole() {
		shut := filepath.Join(sh.Cfg.Data, "dev")
		if err := os.Chmod(shut, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
		return
	}
	db, err := sql.Open("sqlite", "file:"+(&url.URL{Path: filepath.Join(sh.Cfg.Data, store.DBName)}).EscapedPath()+"?_pragma=busy_timeout(10000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE entries SET stamp = 'broken' WHERE rel = ?", "dev/"+page+".md"); err != nil {
		t.Fatal(err)
	}
}

// statsApartSlugs: what StatsApart lists for rq, and PagesApart the same.
func statsApartSlugs(t *testing.T, sh *Shared, rq *Req) ([]string, access.Unlisted) {
	t.Helper()
	stats, unlisted, err := rq.StatsApart(sh)
	if err != nil {
		t.Fatal(err)
	}
	files, _, err := (&Req{}).PagesApart(sh)
	if err != nil {
		t.Fatal(err)
	}
	var slugs, names []string
	for _, p := range stats {
		if p.At.IsZero() {
			t.Errorf("%s has no stamp", p.Slug)
		}
		slugs = append(slugs, p.Slug)
	}
	for _, p := range files {
		names = append(names, p.Slug)
	}
	if !slices.Equal(slugs, names) {
		t.Errorf("StatsApart lists %q, PagesApart %q", slugs, names)
	}
	return slugs, unlisted
}

// A space that can't be listed, at its first page or a later one, takes its
// own pages alone from the listing, none of them handed over, and they are
// unknown, not gone, to who sees it; listed whole nothing is.
func TestStatsApartLeavesOutTheUnlistedSpaceOnEveryStore(t *testing.T) {
	statsApartOnStores(t, func(t *testing.T, sh *Shared) {
		statsApartPast(t, sh, "b")
		statsApartPast(t, statsApartWiki(t), "a")
	})
}

// statsApartPast: TestStatsApartLeavesOutTheUnlistedSpaceOnEveryStore with dev's
// page the one that can't be listed.
func statsApartPast(t *testing.T, sh *Shared, page string) {
	t.Helper()
	all, unlisted := statsApartSlugs(t, sh, &Req{})
	if len(all) != 6 || unlisted.Has("dev/a") || unlisted.SeenBy(access.AsUser("bob")) {
		t.Fatalf("all listed: %q, dev unknown %v", all, unlisted.Has("dev/a"))
	}
	statsApartShut(t, sh, page)
	want := slices.DeleteFunc(slices.Clone(all), func(slug string) bool { return strings.HasPrefix(slug, "dev/") })
	rq := &Req{}
	for range 2 { // the second from what the request keeps
		got, unlisted := statsApartSlugs(t, sh, rq)
		if !slices.Equal(got, want) {
			t.Errorf("dev/%s shut: %q; want %q", page, got, want)
		}
		if !unlisted.Has("dev/a") || !unlisted.Has("dev/gone") || unlisted.Has("zeta/gone") ||
			!unlisted.SeenBy(access.AsUser("bob")) || unlisted.SeenBy(access.AsUser("alice")) {
			t.Errorf("dev/%s shut: dev unknown %v, zeta %v; bob told %v, alice %v", page, unlisted.Has("dev/a"), unlisted.Has("zeta/gone"),
				unlisted.SeenBy(access.AsUser("bob")), unlisted.SeenBy(access.AsUser("alice")))
		}
	}
}

// StatsApart keeps its listing for the request, walks a healthy wiki once
// and gives a request that ended nothing.
func TestStatsApartWalksOnceOnEveryStore(t *testing.T) { statsApartOnStores(t, statsApartWalks) }

// statsApartWalks: TestStatsApartWalksOnceOnEveryStore on one store.
func statsApartWalks(t *testing.T, sh *Shared) {
	t.Helper()
	walks := func(rq *Req) int64 {
		before := sh.PageWalks.Load()
		for range 3 {
			if _, _, err := rq.StatsApart(sh); err != nil {
				t.Fatal(err)
			}
			if _, _, err := rq.PagesApart(sh); err != nil {
				t.Fatal(err)
			}
		}
		return int64(sh.PageWalks.Load() - before)
	}
	if n := walks(&Req{}); n != 1 {
		t.Errorf("a healthy wiki walked %d times; want once", n)
	}
	statsApartShut(t, sh, "a")
	parts, err := sh.EveryPart()
	if n := walks(&Req{}); err != nil || n != int64(1+len(parts)) {
		t.Errorf("dev shut: %d walks; want the whole's and one of each of %d parts", n, len(parts))
	}
	ctx, end := context.WithCancel(context.Background())
	end()
	if stats, unlisted, err := (&Req{Ctx: ctx}).StatsApart(sh); !errors.Is(err, context.Canceled) || stats != nil || unlisted.Has("dev/a") {
		t.Errorf("a request that ended: %v, %v", stats, err)
	}
}

// A space that can't be listed is in the log once, with its cause, however
// many requests list its pages.
func TestStatsApartLogsAPartOnceOnEveryStore(t *testing.T) { statsApartOnStores(t, statsApartLogs) }

// statsApartLogs: TestStatsApartLogsAPartOnceOnEveryStore on one store.
func statsApartLogs(t *testing.T, sh *Shared) {
	t.Helper()
	statsApartShut(t, sh, "a")
	said := func() int {
		return strings.Count(plaintest.StderrOf(t, func() { _, _, _ = (&Req{}).StatsApart(sh) }), "the pages of dev couldn't be listed")
	}
	if first, then := said(), said(); first != 1 || then != 0 {
		t.Errorf("%d lines, then %d; want 1, then none", first, then)
	}
}

// A request that listed the pages before a space went can't look at that
// space's then: its stats are those of the other parts, dev's unknown, not
// a whole listing without them; asked again it walks no more, and its pages
// stay as it listed them.
func TestStatsApartAfterTheRequestListedOnEveryStore(t *testing.T) {
	statsApartOnStores(t, statsApartListed)
}

// statsApartListed: TestStatsApartAfterTheRequestListedOnEveryStore on one
// store.
func statsApartListed(t *testing.T, sh *Shared) {
	t.Helper()
	rq := &Req{User: access.AsUser("bob")}
	if files, err := rq.pageListing(sh); err != nil || len(files) != 6 {
		t.Fatalf("listed %d pages, %v", len(files), err)
	}
	statsApartShut(t, sh, "a")
	parts, err := sh.EveryPart()
	if err != nil {
		t.Fatal(err)
	}
	before := sh.PageWalks.Load()
	for range 3 {
		if stats, err := rq.ListedStats(sh); err == nil {
			t.Errorf("ListedStats without dev's pages: %d, no error", len(stats))
		}
		stats, unlisted, err := rq.StatsApart(sh)
		if err != nil || len(stats) != 4 || !unlisted.Has("dev/a") || !unlisted.SeenBy(rq.User) {
			t.Errorf("%d pages, dev unknown %v, bob told %v, %v", len(stats), unlisted.Has("dev/a"), unlisted.SeenBy(rq.User), err)
		}
	}
	if n := int(sh.PageWalks.Load() - before); n != 1+len(parts) {
		t.Errorf("%d walks; want the whole's and one of each of %d parts", n, len(parts))
	}
	if files, err := rq.pageListing(sh); err != nil || len(files) != 6 {
		t.Errorf("the request's own pages then: %d, %v", len(files), err)
	}
}
