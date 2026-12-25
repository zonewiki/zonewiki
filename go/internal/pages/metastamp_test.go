package pages

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// A page's meta entry or noshare answer cached by its stamp is never
// served once the stamp can't be read: the meta entry is the slug's name
// alone (and goes from the cache), and sharing mode hides the page.
func TestCachesByStampServeNothingWithoutAStamp(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/a": "# Alpha\n\n[[b]]\n"})
	if e := cn.PageMetaEntryOf("main/notes/a"); e.Title != "Alpha" {
		t.Fatalf("title %q", e.Title)
	}
	if cn.IsNoshare("main/notes/a") {
		t.Fatal("notes/a is noshare")
	}
	metaStampNoFile(t, cn, "main/notes/a")
	if e := cn.PageMetaEntryOf("main/notes/a"); e.Title == "Alpha" || e.Targets["main/b"] {
		t.Errorf("the cached entry served without a stamp: %+v", e)
	}
	cn.MetaMu.Lock()
	_, kept := cn.MetaCache["main/notes/a"]
	cn.MetaMu.Unlock()
	if kept {
		t.Error("the entry of a page whose stamp can't be read stays cached")
	}
	if !cn.IsNoshare("main/notes/a") {
		t.Error("the cached noshare answer served without a stamp")
	}
}

// A page at a name every store refuses whatever the rules say
// (storage.CleanRel: a file system's own folder at the top), which
// SafeSlug names (SafePath asks the store, which refuses it), is not
// known to be for sharing: hidden in sharing mode, with its noshare tag
// or without.
func TestSharingModeHidesAPageTheStoreWontRead(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/index": "# Notes\n"})
	dir := filepath.Join(cn.Cfg.Data, "lost+found")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"tagged": "---\ntags: noshare\n---\n# T\n", "plain": "# P\n"} {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		slug := "lost+found/" + name
		if _, named := cn.SafeSlug(slug); !named {
			t.Fatalf("SafeSlug refuses %s: the test asks nothing", slug)
		}
		if !cn.IsNoshare(slug) {
			t.Errorf("%s, which the store won't read, is for sharing", slug)
		}
	}
}

// The meta cache's first fill reads every page in one listing of their
// texts, each entry by the stamp of the text read; a listing that fails
// as a whole after it handed out pages (the request's context ended)
// keeps nothing, and a filled cache isn't filled again.
func TestPageMetaFillsThroughTexts(t *testing.T) {
	t.Parallel()
	// SQLite's rows end on the context's Done, which database/sql watches
	// from a goroutine of its own: no Err between pages to fail at.
	storeOnDiskOnly(t, "a listing failed after its pages by its context's Err, asked between pages by git's walk alone")
	cn := testPages(t, map[string]string{"main/a": "# A\n\n[[b]]\n", "main/b": "# B\n"})
	ctx, count := context.Background(), &metaStampEnding{Context: context.Background(), left: 1 << 30}
	if err := cn.PageStore().Texts(count, storage.Whole(), func(storage.PageInfo, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	asks, handed := 1<<30-count.left, 0
	err := cn.PageStore().Texts(&metaStampEnding{ctx, asks - 1}, storage.Whole(), func(storage.PageInfo, string) bool { handed++; return true })
	if err == nil || handed == 0 {
		t.Fatalf("the listing ending at its last ask handed %d pages, %v: the test asks nothing", handed, err)
	}
	cn.fillPageMeta(&metaStampEnding{ctx, asks - 1})
	if n := len(cn.MetaCache); n != 0 {
		t.Fatalf("%d entries kept of a listing that failed", n)
	}
	cn.fillPageMeta(ctx)
	for _, slug := range []string{"main/a", "main/b"} {
		pi, err := cn.PageStore().Stat(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := cn.MetaCache[slug]; !ok || e.At != pi.At {
			t.Errorf("%s: kept %v, at %v, now %v", slug, ok, e.At, pi.At)
		}
	}
	if !cn.MetaCache["main/a"].Targets["main/b"] {
		t.Errorf("a's targets %v", cn.MetaCache["main/a"].Targets)
	}
	delete(cn.MetaCache, "main/b")
	if cn.fillPageMeta(ctx); len(cn.MetaCache) != 1 {
		t.Errorf("a filled cache filled again: %d entries", len(cn.MetaCache))
	}
}

// A page asked once as for sharing, then given a noshare tag (a new
// stamp), is hidden in sharing mode: the cached answer holds only for
// its stamp.
func TestSharingModeHidesAPageTaggedSinceItWasAsked(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/a": "# A\n"})
	if cn.IsNoshare("main/notes/a") {
		t.Fatal("notes/a is noshare before its tag")
	}
	accesstest.ByHand(t, cn.Access, "main/notes/a.md", storeText("---\ntags: noshare\n---\n# A\n"))
	if !cn.IsNoshare("main/notes/a") {
		t.Error("notes/a tagged noshare since it was asked: still for sharing")
	}
}

// A page that can be stamped but not read is not known to be for
// sharing: hidden, and nothing is kept, so it shows again once it reads.
func TestSharingModeHidesAPageItStampsButCantRead(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/plain": "# Plain\n"})
	if !cn.noshareIn(cn.Settings(), metaStampUnread{cn.PageStore()}, "main/notes/plain") {
		t.Error("a page whose read failed is for sharing")
	}
	if _, kept := cn.NoshareCache["main/notes/plain"]; kept {
		t.Error("a failed read is kept")
	}
	if cn.IsNoshare("main/notes/plain") {
		t.Error("readable: still hidden")
	}
}

// An answer judged by the noshare tags of settings that were replaced
// while the page was read is not kept: the next
// ask judges by the new tags.
func TestSharingModeKeepsNoAnswerOfOldSettings(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/a": "---\ntags: private\n---\n# A\n"})
	reads := metaStampSwapReads{Pages: cn.PageStore(), during: func() {
		s := *cn.Settings()
		s.NoshareTags = map[string]bool{"private": true}
		cn.Current.Store(&s)
	}}
	if cn.noshareIn(cn.Settings(), reads, "main/notes/a") {
		t.Fatal("hidden by the old settings' tags")
	}
	if !cn.IsNoshare("main/notes/a") {
		t.Error("the old settings' answer kept past their change")
	}
}

// A folder's summary is kept only on the entry it was worked out for:
// an entry of another stamp cached meanwhile (another request's) stays
// without it.
func TestAFolderKeepsNoSummaryOnAnotherEntry(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\nFirst.\n"})
	e := cn.PageMetaEntryOf("main/a")
	other := storage.MakeStamp(1, 2, 3)
	cn.MetaCache["main/a"] = pagefiles.PageMetaEntry{At: other, Title: "Other"}
	if got := cn.folderSummary(context.Background(), "main/a", e); got != "First." {
		t.Errorf("summary %q", got)
	}
	if c := cn.MetaCache["main/a"]; c.Summarized || c.At != other {
		t.Errorf("the other entry holds %q (summarized %v)", c.Summary, c.Summarized)
	}
}

// An entry is kept with the stamp of the text read, not the older one
// its caller listed: the page changed between the two.
func TestPageMetaKeepsTheStampOfTheTextRead(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	ctx := context.Background()
	listed, err := cn.PageStore().Stat(ctx, "main/a")
	if err != nil {
		t.Fatal(err)
	}
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# Again\n"))
	now, err := cn.PageStore().Stat(ctx, "main/a")
	if err != nil {
		t.Fatal(err)
	}
	if e := cn.MetaAt(ctx, "main/a", listed.At); e.Title != "Again" || e.At != now.At || cn.MetaCache["main/a"].At != now.At {
		t.Errorf("entry %q at %v, kept at %v; the text read is at %v", e.Title, e.At, cn.MetaCache["main/a"].At, now.At)
	}
}

// A page the request listed whose stamp can't be read by the time its
// folder lists it (its file made a folder) is left out, no blank row.
func TestAFolderLeavesOutAPageItCantStamp(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/notes/x": "# X\n", "main/notes/y": "# Y\n"})
	rq := &shared.Req{}
	rq.PageFiles(cn.Shared)
	metaStampNoFile(t, cn, "main/notes/x")
	l, _ := cn.ListFolder(rq, "main/notes", pagefiles.FolderAsk{})
	if got := pastContentSlugsOf(l); !slices.Equal(got, []string{"main/notes/y"}) {
		t.Errorf("listed %v", got)
	}
}

// An entry put in the meta cache while its fill reads every page (asked
// meanwhile) is kept as it was, and every other page has its entry.
func TestFillPageMetaKeepsAskedEntry(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "an entry put meanwhile from the listing's context's Err, asked between pages by git's walk alone")
	cn := testPages(t, map[string]string{"main/a": "# A\n", "main/b": "# B\n", "main/c": "# C\n"})
	ctx := &fillPageMetaAsking{Context: context.Background(), cn: cn, slug: "main/a"}
	cn.fillPageMeta(ctx)
	if !ctx.asked {
		t.Fatal("the walk never asked its context's Err: the test asks nothing")
	}
	if e := cn.MetaCache["main/a"]; e.Title != "Asked" {
		t.Errorf("the entry asked meanwhile replaced by the fill's: %+v", e)
	}
	for slug, title := range map[string]string{"main/b": "B", "main/c": "C"} {
		if e := cn.MetaCache[slug]; e.Title != title {
			t.Errorf("%s: entry %+v", slug, e)
		}
	}
}

// The first fill of the meta cache that read pages starts FreeOS, once
// for the Content's life: not a later fill, nor a fill of a wiki without
// pages (its cache is empty on every request).
func TestFillPageMetaFreesOnce(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"pages": 1, "none": 0} {
		pages := map[string]string{"main/a": "# A\n", "main/b": "# B\n", "main/c": "# C\n"}
		if want == 0 {
			pages = map[string]string{}
		}
		cn := testPages(t, pages)
		freed := 0
		cn.freeOS = func() { freed++ }
		for range 3 {
			cn.MetaMu.Lock()
			clear(cn.MetaCache)
			cn.MetaMu.Unlock()
			cn.fillPageMeta(context.Background())
		}
		if got := len(cn.MetaCache); got != len(pages) {
			t.Fatalf("%s: %d entries of %d pages", name, got, len(pages))
		}
		if freed != want {
			t.Errorf("%s: freeOS started %d times, want %d", name, freed, want)
		}
	}
}

// A fill whose listing failed as a whole after it handed out pages keeps
// the cache's map as it was and starts no FreeOS, nor counts as the one
// that did: the next good fill starts it.
func TestFillPageMetaFailedFreesNothing(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a listing failed after its pages by its context's Err, asked between pages by git's walk alone")
	cn := testPages(t, map[string]string{"main/a": "# A\n", "main/b": "# B\n", "main/c": "# C\n"})
	freed := 0
	cn.freeOS = func() { freed++ }
	count := &metaStampEnding{Context: context.Background(), left: 1 << 30}
	if err := cn.PageStore().Texts(count, storage.Whole(), func(storage.PageInfo, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	before := fmt.Sprintf("%p", cn.MetaCache)
	cn.fillPageMeta(&metaStampEnding{context.Background(), 1<<30 - count.left - 1})
	if now := fmt.Sprintf("%p", cn.MetaCache); now != before || len(cn.MetaCache) != 0 || freed != 0 || cn.metaFreed {
		t.Fatalf("a failed fill: map swapped %v, %d entries, freeOS %d times, guard set %v",
			now != before, len(cn.MetaCache), freed, cn.metaFreed)
	}
	if cn.fillPageMeta(context.Background()); len(cn.MetaCache) != 3 || freed != 1 {
		t.Errorf("the good fill after it: %d entries, freeOS %d times", len(cn.MetaCache), freed)
	}
}
