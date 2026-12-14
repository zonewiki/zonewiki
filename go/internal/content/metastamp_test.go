package content

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/tasksyntax"
)

// metaStampNoFile: the page slug's file made a folder, which the store
// can't stamp (an error, not "not there") for root too.
func metaStampNoFile(t *testing.T, cn *Content, slug string) {
	t.Helper()
	storeOnDiskOnly(t, "a page's file made a folder, which the disk can't stamp")
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.PageStore().Stat(context.Background(), slug); err == nil || os.IsNotExist(err) {
		t.Fatalf("%s's stamp read as %v: the test asks nothing", slug, err)
	}
}

// A page's meta entry or noshare answer cached by its stamp is never
// served once the stamp can't be read: the meta entry is the slug's name
// alone (and goes from the cache), and sharing mode hides the page.
func TestCachesByStampServeNothingWithoutAStamp(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/a": "# Alpha\n\n[[b]]\n"})
	if e := cn.PageMetaEntryOf("notes/a"); e.Title != "Alpha" {
		t.Fatalf("title %q", e.Title)
	}
	if cn.IsNoshare("notes/a") {
		t.Fatal("notes/a is noshare")
	}
	metaStampNoFile(t, cn, "notes/a")
	if e := cn.PageMetaEntryOf("notes/a"); e.Title == "Alpha" || e.Targets["b"] {
		t.Errorf("the cached entry served without a stamp: %+v", e)
	}
	cn.metaMu.Lock()
	_, kept := cn.MetaCache["notes/a"]
	cn.metaMu.Unlock()
	if kept {
		t.Error("the entry of a page whose stamp can't be read stays cached")
	}
	if !cn.IsNoshare("notes/a") {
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
	cn := testContent(t, map[string]string{"notes/index": "# Notes\n"})
	dir := filepath.Join(cn.Cfg.Data, "lost+found")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"tagged": "---\ntags: noshare\n---\n# T\n", "plain": "# P\n"} {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		slug := "lost+found/" + name
		if _, named := access.SafeSlug(slug); !named {
			t.Fatalf("SafeSlug refuses %s: the test asks nothing", slug)
		}
		if !cn.IsNoshare(slug) {
			t.Errorf("%s, which the store won't read, is for sharing", slug)
		}
	}
}

// metaStampEnding: a context that ends after its Err was asked left
// times: a listing that hands out pages and then fails as a whole.
type metaStampEnding struct {
	context.Context
	left int
}

// Err: nil left times, then context.Canceled.
func (c *metaStampEnding) Err() error {
	if c.left--; c.left < 0 {
		return context.Canceled
	}
	return nil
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
	cn := testContent(t, map[string]string{"a": "# A\n\n[[b]]\n", "b": "# B\n"})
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
	for _, slug := range []string{"a", "b"} {
		pi, err := cn.PageStore().Stat(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		if e, ok := cn.MetaCache[slug]; !ok || e.At != pi.At {
			t.Errorf("%s: kept %v, at %v, now %v", slug, ok, e.At, pi.At)
		}
	}
	if !cn.MetaCache["a"].Targets["b"] {
		t.Errorf("a's targets %v", cn.MetaCache["a"].Targets)
	}
	delete(cn.MetaCache, "b")
	if cn.fillPageMeta(ctx); len(cn.MetaCache) != 1 {
		t.Errorf("a filled cache filled again: %d entries", len(cn.MetaCache))
	}
}

// metaStampWiki: a wiki of n pages in folders of 100, each linking to
// the next, its meta cache filled.
func metaStampWiki(b *testing.B, n int) *Content {
	pages := map[string]string{}
	for i := range n {
		pages[fmt.Sprintf("f%d/p%d", i/100, i)] = fmt.Sprintf("# P%d\n\n[[p%d]]\n", i, i+1)
	}
	cn := testContent(b, pages)
	cn.AllBacklinkCounts(nil)
	return cn
}

// Every page's meta entry, warm, asked as a view asks it: by its file
// (PageMetaEntryOf: a Stat of the store a page) or by the stamp the
// request's listing gave (MetaAt: none). The saving design section 5
// names; measured by alternating runs on a quiet machine, never under
// load.
func BenchmarkPageMetaByStamp(b *testing.B) {
	for _, n := range []int{5000, 20000} {
		cn := metaStampWiki(b, n)
		stats, err := (*shared.Req)(nil).ListedStats(cn.Shared)
		if err != nil {
			b.Fatal(err)
		}
		ctx := context.Background()
		b.Run(fmt.Sprintf("stat/%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, p := range stats {
					cn.PageMetaEntryOf(p.Slug)
				}
			}
		})
		b.Run(fmt.Sprintf("listed/%d", n), func(b *testing.B) {
			for b.Loop() {
				for _, p := range stats {
					cn.MetaAt(ctx, p.Slug, p.At)
				}
			}
		})
	}
}

// A page asked once as for sharing, then given a noshare tag (a new
// stamp), is hidden in sharing mode: the cached answer holds only for
// its stamp.
func TestSharingModeHidesAPageTaggedSinceItWasAsked(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/a": "# A\n"})
	if cn.IsNoshare("notes/a") {
		t.Fatal("notes/a is noshare before its tag")
	}
	storeByHand(t, cn, "notes/a.md", storeText("---\ntags: noshare\n---\n# A\n"))
	if !cn.IsNoshare("notes/a") {
		t.Error("notes/a tagged noshare since it was asked: still for sharing")
	}
}

// metaStampUnread: the wiki's pages, but every Read fails (not "not
// there") after its Stat answered, as for a file without permission, for
// root too.
type metaStampUnread struct{ storage.Pages }

// Read: an error, never the text.
func (metaStampUnread) Read(context.Context, string) (string, storage.Stamp, error) {
	return "", storage.Stamp{}, errors.New("permission denied")
}

// A page that can be stamped but not read is not known to be for
// sharing: hidden, and nothing is kept, so it shows again once it reads.
func TestSharingModeHidesAPageItStampsButCantRead(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/plain": "# Plain\n"})
	if !cn.noshareIn(metaStampUnread{cn.PageStore()}, "notes/plain") {
		t.Error("a page whose read failed is for sharing")
	}
	if _, kept := cn.NoshareCache["notes/plain"]; kept {
		t.Error("a failed read is kept")
	}
	if cn.IsNoshare("notes/plain") {
		t.Error("readable: still hidden")
	}
}

// An answer judged by the noshare tags of settings that were replaced
// while the page was read (and the caches cleared) is not kept: the next
// ask judges by the new tags.
func TestSharingModeKeepsNoAnswerOfOldSettings(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/a": "---\ntags: private\n---\n# A\n"})
	reads := metaStampSwapReads{Pages: cn.PageStore(), during: func() {
		s := *cn.Settings()
		s.NoshareTags = map[string]bool{"private": true}
		cn.Current.Store(&s)
		cn.ForgetSettingsCaches()
	}}
	if cn.noshareIn(reads, "notes/a") {
		t.Fatal("hidden by the old settings' tags")
	}
	if !cn.IsNoshare("notes/a") {
		t.Error("the old settings' answer kept past their change")
	}
}

// metaStampSwapReads: the wiki's pages, during running in each Read
// before the text is handed back.
type metaStampSwapReads struct {
	storage.Pages
	during func()
}

// Read: the page's text, after during.
func (r metaStampSwapReads) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	r.during()
	return r.Pages.Read(ctx, slug)
}

// A folder's summary is kept only on the entry it was worked out for:
// an entry of another stamp cached meanwhile (another request's) stays
// without it.
func TestAFolderKeepsNoSummaryOnAnotherEntry(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n\nFirst.\n"})
	e := cn.PageMetaEntryOf("a")
	other := storage.MakeStamp(1, 2, 3)
	cn.MetaCache["a"] = pagefiles.PageMetaEntry{At: other, Title: "Other"}
	if got := cn.folderSummary(context.Background(), "a", e); got != "First." {
		t.Errorf("summary %q", got)
	}
	if c := cn.MetaCache["a"]; c.Summarized || c.At != other {
		t.Errorf("the other entry holds %q (summarized %v)", c.Summary, c.Summarized)
	}
}

// An entry is kept with the stamp of the text read, not the older one
// its caller listed: the page changed between the two.
func TestPageMetaKeepsTheStampOfTheTextRead(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n"})
	ctx := context.Background()
	listed, err := cn.PageStore().Stat(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	storeByHand(t, cn, "a.md", storeText("# Again\n"))
	now, err := cn.PageStore().Stat(ctx, "a")
	if err != nil {
		t.Fatal(err)
	}
	if e := cn.MetaAt(ctx, "a", listed.At); e.Title != "Again" || e.At != now.At || cn.MetaCache["a"].At != now.At {
		t.Errorf("entry %q at %v, kept at %v; the text read is at %v", e.Title, e.At, cn.MetaCache["a"].At, now.At)
	}
}

// A page the request listed whose stamp can't be read by the time its
// folder lists it (its file made a folder) is left out, no blank row.
func TestAFolderLeavesOutAPageItCantStamp(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/x": "# X\n", "notes/y": "# Y\n"})
	rq := &shared.Req{}
	rq.PageFiles(cn.Shared)
	metaStampNoFile(t, cn, "notes/x")
	l, _ := cn.ListFolder(rq, "notes", pagefiles.FolderAsk{})
	if got := pastContentSlugsOf(l); !slices.Equal(got, []string{"notes/y"}) {
		t.Errorf("listed %v", got)
	}
}

// fillPageMetaAsking: a context whose first Err (git's walk asks it
// between pages) puts an entry for slug in the meta cache, as a page asked
// for while the fill reads every page.
type fillPageMetaAsking struct {
	context.Context
	cn    *Content
	slug  string
	asked bool
}

// Err: nil; the first time, the entry put first.
func (c *fillPageMetaAsking) Err() error {
	if !c.asked {
		c.asked = true
		c.cn.metaMu.Lock()
		c.cn.MetaCache[c.slug] = pagefiles.PageMetaEntry{Title: "Asked"}
		c.cn.metaMu.Unlock()
	}
	return nil
}

// An entry put in the meta cache while its fill reads every page (asked
// meanwhile) is kept as it was, and every other page has its entry.
func TestFillPageMetaKeepsAskedEntry(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "an entry put meanwhile from the listing's context's Err, asked between pages by git's walk alone")
	cn := testContent(t, map[string]string{"a": "# A\n", "b": "# B\n", "c": "# C\n"})
	ctx := &fillPageMetaAsking{Context: context.Background(), cn: cn, slug: "a"}
	cn.fillPageMeta(ctx)
	if !ctx.asked {
		t.Fatal("the walk never asked its context's Err: the test asks nothing")
	}
	if e := cn.MetaCache["a"]; e.Title != "Asked" {
		t.Errorf("the entry asked meanwhile replaced by the fill's: %+v", e)
	}
	for slug, title := range map[string]string{"b": "B", "c": "C"} {
		if e := cn.MetaCache[slug]; e.Title != title {
			t.Errorf("%s: entry %+v", slug, e)
		}
	}
}

// The first fill of the meta cache that read pages starts freeOS, once
// for the Content's life: not a later fill, nor a fill of a wiki without
// pages (its cache is empty on every request).
func TestFillPageMetaFreesOnce(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]int{"pages": 1, "none": 0} {
		pages := map[string]string{"a": "# A\n", "b": "# B\n", "c": "# C\n"}
		if want == 0 {
			pages = map[string]string{}
		}
		cn := testContent(t, pages)
		freed := 0
		cn.freeOS = func() { freed++ }
		for range 3 {
			cn.metaMu.Lock()
			clear(cn.MetaCache)
			cn.metaMu.Unlock()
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
// the cache's map as it was and starts no freeOS, nor counts as the one
// that did: the next good fill starts it.
func TestFillPageMetaFailedFreesNothing(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a listing failed after its pages by its context's Err, asked between pages by git's walk alone")
	cn := testContent(t, map[string]string{"a": "# A\n", "b": "# B\n", "c": "# C\n"})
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

// metaEntryTexts: pages with both kinds of the tasks' embeds, in prose, in
// a fenced block, in inline code, a list named with a mark or by nothing,
// for the meta entry's two readers (C7b: the entry read through the kinds).
var metaEntryTexts = map[string]string{
	"both":    "# Both\n\n[[tasks: list=jam]] and [[task:a1b2c3d4]]\n",
	"fenced":  "# Fenced\n\n```\n[[task:a1b2c3d4]]\n[[tasks: list=jam]]\n```\n",
	"inline":  "# Inline\n\n`[[task:a1b2c3d4]]` and `[[tasks: list=jam]]`, [[tasks: list=#Jam view=Soon]]\n",
	"lists":   "# Lists\n\n[[tasks: list=jam]] [[tasks: mine=1]] [[tasks: list=#]] [[TASKS: list=pantry]]\n",
	"tilde":   "# Tilde\n\n~~~\n[[tasks: list=jam]]\n~~~\n[[task:A1B2C3D4-]]\n",
	"nothing": "# Nothing\n\n[[task:abc]] [[tasks]] [Tasks](/tasks?list=jam)\n",
}

// metaEntryWas: what the meta entry said of text before C7b: the lists its
// [[tasks: …]] outside code name, cleaned (EmbedsLists of
// PageTasksEmbeds), and whether it holds a [[task:…]], code included.
func metaEntryWas(text string) (lists []string, taskRefs bool) {
	for _, p := range pagefiles.PageTasksEmbeds(text) {
		if name := tasksyntax.CleanList(p.Get("list")); name != "" {
			lists = append(lists, name)
		}
	}
	return lists, tasksyntax.TaskRefRE.MatchString(text)
}

// The meta entry, read through the kinds (Refs with code masked, ForReaders
// on the text as it is), says of every page what it said before: the
// lists ListPages reads, and the flag VisitorSkips reads, a [[task:…]] in
// a code block counted.
func TestTheMetaEntrySaysWhatItSaidOfTheEmbeds(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	for name, text := range metaEntryTexts {
		e := cn.pageMetaOf(name, storage.Stamp{}, text)
		var lists []string
		for _, r := range e.Refs {
			if l := tasksyntax.CleanList(r.Name); r.Kind == "tasks" && l != "" {
				lists = append(lists, l)
			}
		}
		wantLists, wantFlag := metaEntryWas(text)
		if !slices.Equal(lists, wantLists) || e.ForReaders != wantFlag {
			t.Errorf("%s: lists %q, ForReaders %v; before: %q, %v", name, lists, e.ForReaders, wantLists, wantFlag)
		}
	}
}

// ListPages reads a page's lists from its meta entry's refs: a page that
// shows the list in prose, by its name or with a mark, is listed; one
// whose embed of it stands only in code is not, as before.
func TestListPagesReadsTheListsOfTheEntrysRefs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ref := mustList(t, cn, "alice", "jam", false)
	var files []string
	for name, text := range metaEntryTexts {
		files = append(files, name+".md", text)
	}
	moveWriteFiles(t, cn, "Pages", files...)
	var got []string
	for _, p := range cn.ListPages(&shared.Req{User: access.AsUser("alice")}, ref) {
		got = append(got, p.Slug)
	}
	if want := []string{"both", "inline", "lists"}; !slices.Equal(got, want) {
		t.Errorf("the pages of %s: %q, want %q", ref, got, want)
	}
}

// A [[task:…]] is not a list's embed even when its id's start is a list's
// name: ListPages takes only the refs of the tasks kind.
func TestListPagesTakesOnlyTheListKindOfTheRefs(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	ref := mustList(t, cn, "alice", "cafe", false)
	moveWriteFiles(t, cn, "Pages", "one.md", "see [[task:cafe]]\n", "two.md", "[[tasks: list=cafe]]\n")
	var got []string
	for _, p := range cn.ListPages(&shared.Req{User: access.AsUser("alice")}, ref) {
		got = append(got, p.Slug)
	}
	if want := []string{"two"}; !slices.Equal(got, want) {
		t.Errorf("the pages of %s: %q, want %q", ref, got, want)
	}
}
