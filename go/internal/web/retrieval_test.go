package web

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Search and retrieval (retrieval.go, searchdocs.go, searchindex.go,
// searchrank.go): what the API tests can't reach.

// A page's vectors may be of an earlier text than the page's now (the
// semantic index follows the pages on its own): those of a text that says
// tasks' titles rank no doc that doesn't say them (vectorsFor). A page saved
// without its [[task:…]] and not embedded again yet is found by meaning by
// no one, a public wiki's visitor least of all, until its vectors are those
// of what it says now.
func TestVectorsThatSayATasksTitleRankNoDocWithoutOne(t *testing.T) {
	t.Parallel()
	pages := maps.Clone(wikitest.SemanticPages)
	pages["main/plan"] = "# Plan\n\nBremsen, see [[task:a1b2c3d4]].\n"
	wk := wikitest.New(t, pages)
	wikitest.WithGroups(t, wk, nil, "alice", "bob")
	wk.Store.Cfg.Public = store.PublicView
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	x := wikitest.SemanticIndex(t, wk)
	x.Sync()
	wk.Search.Semantic = x
	found := func(who string) (pages, sections []string) {
		for _, r := range web(wk).doSearch(&shared.Req{User: access.AsUser(who)}, "car repair", false, 10, false) {
			pages = append(pages, r["slug"].(string))
		}
		for _, d := range wk.Search.Retrieve(&shared.Req{User: access.AsUser(who)}, "car repair", 8, "", false) {
			sections = append(sections, d.Slug)
		}
		return pages, sections
	}
	if p, s := found("alice"); !slices.Equal(p, []string{"main/golf", "main/plan"}) || !slices.Equal(s, []string{"main/golf", "main/plan"}) {
		t.Fatalf("with its reference, who sees tasks finds the page by meaning: pages %v, sections %v", p, s)
	}
	if p, s := found(store.Visitor); !slices.Equal(p, []string{"main/golf"}) || !slices.Equal(s, []string{"main/golf"}) {
		t.Errorf("with its reference, a visitor: pages %v, sections %v", p, s)
	}
	putPage(t, wk, "main/plan", "# Plan\n\nSee the list.\n") // saved without it, not embedded again
	if len(x.SearchWhere("car repair", func(slug string, tasks bool) bool { return slug == "main/plan" && tasks }, 1)) == 0 {
		t.Fatal("the test should have the page's vectors be those of its text with the reference")
	}
	for _, who := range []string{store.Visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"main/golf"}) || !slices.Equal(s, []string{"main/golf"}) {
			t.Errorf("%s, vectors of the text with the reference: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
	x.Sync()
	for _, who := range []string{store.Visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"main/golf"}) || !slices.Equal(s, []string{"main/golf"}) {
			t.Errorf("%s, embedded again: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
}

// scored: what an index finds for a query, each doc with its score to the
// last digit: what two indexes that rank alike print alike.
func scored(wk *wiki.Wiki, x *search.DocIndex, q string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d docs:", x.Count())
	for _, h := range x.Ix.Search(q, 500) {
		d := x.Doc(h.Doc)
		at := wk.Search.ResultTarget(d)
		if d.Section {
			at += fmt.Sprintf(" §%d", d.Nth)
		}
		fmt.Fprintf(&b, " %s=%s", at, strconv.FormatFloat(h.Score, 'g', -1, 64))
	}
	return b.String()
}

// A public wiki's visitor sees no task, and their search reads nothing of
// one (docs/spec/security.md, Public wikis): not a shared task, nor a page
// that says a task's title in place of its [[task:…]]. What they find, in
// which order, with which score, by which prefix or typo, is what a wiki
// holding only what they are shown would give, whatever the tasks say: with
// the tasks in one index with the pages, a word of a task's title stopped a
// visitor's typo from matching and moved their ranking, so a visitor could
// ask, word by word, what the tasks hold. A page moves between the two when
// it gets or loses its reference, at once; and index files that have the
// tasks with the pages (an earlier Zonewiki's) are written anew before a
// visitor's search reads them, or, where nothing tells that they are such,
// searched without what they hold of a task. Who is signed in finds what
// they found.
func TestAVisitorsSearchReadsNothingOfATask(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/z":                        "# Zed\n\nzebrina quokkas\n",
		"main/a":                        "# Ay\n\nalpha beta\n",
		"main/b":                        "# Bee\n\nalpha gamma\n",
		"main/d":                        "# Dee\n\ntags: [fruit]\n\nomega delta, see [[z]].\n\n## Part\n\nlorem sectionword omega\n",
		"main/2026-11-30_10-00-00_note": "# Note\n\nlorem ipsum omega\n",
	})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Store.Cfg.Public = store.PublicView
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	guest, alice := access.AsUser(store.Visitor), access.AsUser("alice")
	queries := []string{"zebrinx", "beta gamma", "alpha", "alpha beta", "quokka", "zebrinxa", "plan", "elk", `"alpha beta"`, "-beta alpha",
		"quokkax", "secret", "alphaq", "groupthing", "devword", "devwrd", "omega delta", "sectionword", "sectionwrd", "lorem",
		"code block", "unresolved", "ffff0000", "#fruit", "is:task", "is:page alpha", "in:dev alpha", "bet", "gamm", "zzz"}
	targets := func(docs []*search.SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.Search.ResultTarget(d))
		}
		return out
	}
	// All that a search answers, through both doors, for every query: the
	// browser's results, those no page links to and the notes among them,
	// search_wiki's sections, and what each of the asker's indexes finds,
	// with its scores.
	sections := func(user asker.Asker, q string) []string {
		return targets(wk.Search.Retrieve(&shared.Req{User: user}, q, 10, "", false))
	}
	answers := func(user asker.Asker) string {
		var b strings.Builder
		rq := &shared.Req{User: user} // of the indexes alone: each search below is a request of its own, as a browser's is
		for _, q := range queries {
			fmt.Fprintf(&b, "%q: %v\n  %v\n  unlinked %v\n  notes %v\n  pages %s\n  sections %s\n", q, sections(user, q),
				web(wk).doSearch(&shared.Req{User: user}, q, false, 50, false), web(wk).doSearch(&shared.Req{User: user}, q, true, 50, false), web(wk).doSearch(&shared.Req{User: user}, q, false, search.NotesFilterLimit, true),
				scored(wk, wk.Search.SearchIndex(rq), q), scored(wk, wk.Search.ChunkIndex(rq), q))
		}
		return b.String()
	}
	slugs := func(user asker.Asker, q string) []string {
		var out []string
		for _, r := range web(wk).doSearch(&shared.Req{User: user}, q, false, 10, false) {
			if r["type"] != "task" {
				out = append(out, r["slug"].(string))
			}
		}
		return out
	}
	// Each index rq searches is over exactly the docs it should be, and
	// finds what an index built over those alone finds, score for score.
	asIfAlone := func(who string, user asker.Asker, mine func(*search.SearchDoc) bool) {
		t.Helper()
		for name, index := range map[string]func(*shared.Req) *search.DocIndex{"pages": wk.Search.SearchIndex, "sections": wk.Search.ChunkIndex} {
			var want []*search.SearchDoc
			for _, d := range wikitest.DocsOf(index(nil)) {
				if mine(d) {
					want = append(want, d)
				}
			}
			got := index(&shared.Req{User: user})
			if !slices.Equal(wikitest.DocsOf(got), want) {
				t.Errorf("%s, %s: the index is over %v, want %v", who, name, targets(wikitest.DocsOf(got)), targets(want))
			}
			fresh := wk.Search.NewDocIndex(want)
			for _, q := range queries {
				if a, b := scored(wk, got, q), scored(wk, fresh, q); a != b {
					t.Errorf("%s, %s, %q: %v, an index of those docs alone finds %v", who, name, q, a, b)
				}
			}
		}
	}
	// What a visitor is shown: the pages they may open that refer to no
	// task. What alice sees: all that is hers to see.
	shown := func(d *search.SearchDoc) bool { return !d.IsTask() && !d.TaskRefs && wk.Access.CanSee(guest, d.Slug) }
	all := func(d *search.SearchDoc) bool { return wk.Search.DocVisible(alice, d) }

	// Without tasks: the typo finds the page, and the two pages tie in the
	// order they come.
	if got := sections(guest, "zebrinx"); !slices.Equal(got, []string{"main/z"}) {
		t.Fatalf("zebrinx without tasks: %v", got)
	}
	if got := slugs(guest, "zebrinx"); !slices.Equal(got, []string{"main/z"}) {
		t.Fatalf("zebrinx without tasks, in the browser: %v", got)
	}
	if got := slugs(guest, "beta gamma"); !slices.Equal(got, []string{"main/a", "main/b"}) {
		t.Fatalf("beta gamma without tasks: %v", got)
	}
	if got := web(wk).doSearch(&shared.Req{User: guest}, "omega", true, 50, false); len(got) != 2 {
		t.Fatalf("omega, where no page links to: %v, want d and the dated page", got)
	}
	if got := web(wk).doSearch(&shared.Req{User: guest}, "omega", false, search.NotesFilterLimit, true); len(got) != 0 {
		t.Fatalf("omega among the notes: %v, want none: a visitor has no notes, a top-level dated page is none", got)
	}
	alone := answers(guest)

	// Shared tasks with a word that starts as the typo does, and with one
	// of the two words; a private one and a group's: nothing changes for the
	// visitor.
	var task, own *access.Task
	var sharedTasks []*access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Zebrinxa plan", false)
		sharedTasks = []*access.Task{task}
		for i := range 3 {
			sharedTasks = append(sharedTasks, wikitest.NewTask(ph, t, wk, "alice", fmt.Sprintf("Beta %d", i), false))
		}
		own = wikitest.NewTask(ph, t, wk, "alice", "Quokkax secret", true)
		devList, err := wk.Tasks.CreateListOp(ph, alice, "devwork", false, false, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		wikitest.NewTask(ph, t, wk, "alice", "Alphaq groupthing", false, "list", devList)
	})
	if got := answers(guest); got != alone {
		t.Errorf("with tasks a visitor finds\n%s\nwithout them\n%s", got, alone)
	}
	asIfAlone("a visitor, with tasks", guest, shown)
	// For who sees the tasks they count, as they did.
	if got := sections(alice, "zebrinx"); !slices.Equal(got, []string{"task:" + task.ID}) {
		t.Errorf("alice's zebrinx: %v, want the task by its prefix and no typo's match", got)
	}
	if got := slugs(alice, "beta gamma"); !slices.Equal(got, []string{"main/b", "main/a"}) {
		t.Errorf("alice's beta gamma: %v, want b first (the tasks say beta too)", got)
	}
	asIfAlone("alice, with tasks", alice, all)

	// Pages that refer to a task are indexed with its title: nothing of
	// them for the visitor, not their own words either (alpha), wherever
	// the reference is: in the text, in one section only, in a code block,
	// to no task at all. Nor of a private page or a group's.
	ref := func(t *access.Task) string { return "[[task:" + t.ID[:8] + "]]" }
	withRef := "# Elk\n\nalpha alpha, see " + ref(task) + ".\n\n## More\n\nalpha gamma.\n"
	write := func(slug, content string) { t.Helper(); suitePageNow(t, wk, slug, content) }
	write("main/e", withRef)
	write("main/s", "# Ess\n\nalpha intro\n\n## Part\n\nsectionword "+ref(task)+" beta\n")
	write("main/c", "# Cee\n\nalpha\n\n```\ncode block "+ref(task)+"\n```\n")
	write("main/u", "# You\n\nalpha unresolved [[task:ffff0000]] gamma\n")
	write(layouttest.Own("alice", "p"), "# Pee\n\nalpha "+ref(own)+" secret\n")
	for i := range 12 {
		write(layouttest.Space("dev", fmt.Sprintf("g%d", i)), fmt.Sprintf("# Gee %d\n\ndevword alpha beta %d\n", i, i))
	}
	write(layouttest.Space("dev", "r"), "# Arr\n\ndevword "+ref(task)+" gamma\n")
	if got := answers(guest); got != alone {
		t.Errorf("with pages that refer to a task a visitor finds\n%s\nwithout them\n%s", got, alone)
	}
	asIfAlone("a visitor, with pages that refer to a task", guest, shown)
	asIfAlone("alice, with pages that refer to a task", alice, all)
	for q, page := range map[string]string{"zebrinxa": "main/e", "sectionword": "main/s#part", "code block": "main/c", "unresolved": "main/u", "quokkax": layouttest.Own("alice", "p"), "devword plan": layouttest.Space("dev", "r")} {
		if got := sections(alice, q); !slices.Contains(got, page) {
			t.Errorf("alice's %q: %v, want %s among them", q, got, page)
		}
	}
	aliceFinds := answers(alice)

	// The reference goes: the page is a visitor's from the next search on,
	// with all its words; and comes back: nothing of it again.
	write("main/e", "# Elk\n\nalpha alpha, see nothing.\n\n## More\n\nalpha gamma.\n")
	if got := slugs(guest, "elk"); !slices.Equal(got, []string{"main/e"}) {
		t.Errorf("the page without its reference: a visitor's elk finds %v", got)
	}
	if got := answers(guest); got == alone {
		t.Error("the page without its reference changes nothing for a visitor")
	}
	asIfAlone("a visitor, the reference gone", guest, shown)
	asIfAlone("alice, the reference gone", alice, all)
	write("main/e", withRef)
	if got := answers(guest); got != alone {
		t.Errorf("the reference back, a visitor finds\n%s\nwithout the page\n%s", got, alone)
	}
	asIfAlone("a visitor, the reference back", guest, shown)

	// A start finds index files that have the shared tasks with the pages,
	// as an earlier Zonewiki wrote them (its sections' metas didn't say which
	// pages refer to tasks): they are written anew before the visitor's
	// search reads them, without a task or such a page.
	keysOf := func(name string) map[textsearch.DocKey]bool {
		t.Helper()
		ix, err := textsearch.OpenIndex(wk.Store.StatePath("index", name))
		if err != nil {
			t.Fatal(err)
		}
		keys := map[textsearch.DocKey]bool{}
		for _, k := range ix.Keys() {
			keys[k] = true
		}
		return keys
	}
	// earlier: the shared place's files as that Zonewiki had them, of the docs
	// as they are now; and the docs in them that are no visitor's.
	earlier := func() map[string][]*search.SearchDoc {
		t.Helper()
		notShown := map[string][]*search.SearchDoc{}
		for name, every := range map[string][]*search.SearchDoc{"pages.idx": wikitest.DocsOf(wk.Search.SearchIndex(nil)), "sections.idx": wikitest.DocsOf(wk.Search.ChunkIndex(nil))} {
			var docs []*search.SearchDoc
			for _, d := range every {
				if d.IsTask() && d.Task().Owner.Shared() || !d.IsTask() && wk.Access.CanSee(guest, d.Slug) {
					docs = append(docs, d)
				}
			}
			err := textsearch.WriteIndex(wk.Store.StatePath("index", name), len(docs), func(i int) textsearch.IndexDoc {
				d := *docs[i]
				if d.Section {
					d.TaskRefs = false
				}
				return textsearch.IndexDoc{Tokens: docs[i].IndexTokens(wk.Search), Key: d.Key, Text: textsearch.Squash(docs[i].Text(wk.Search)), Meta: search.DocMeta(&d)}
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range docs {
				if !shown(d) {
					notShown[name] = append(notShown[name], d)
				}
			}
			if keys := keysOf(name); len(notShown[name]) < 8 || !keys[notShown[name][0].Key] || len(keys) != len(docs) {
				t.Fatalf("%s as before: %d docs, %d of them not a visitor's", name, len(keys), len(notShown[name]))
			}
		}
		return notShown
	}
	without := func(when string, notShown map[string][]*search.SearchDoc) {
		t.Helper()
		for name, docs := range notShown {
			keys := keysOf(name)
			for _, d := range docs {
				if keys[d.Key] {
					t.Errorf("%s: %s still has %s after a visitor's search", when, name, wk.Search.ResultTarget(d))
				}
			}
			if len(keys) == 0 {
				t.Errorf("%s: %s has no docs", when, name)
			}
		}
	}
	notShown := earlier()
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		if err := os.Remove(wk.Store.StatePath("index", name)); err != nil {
			t.Fatal(err)
		}
	}
	wikitest.RestartSearch(wk)
	if got := answers(guest); got != alone {
		t.Errorf("after a start with the earlier files a visitor finds\n%s\nwant\n%s", got, alone)
	}
	without("a start with the earlier files", notShown)
	asIfAlone("a visitor, after a start with the earlier files", guest, shown)
	if got := answers(alice); got != aliceFinds {
		t.Errorf("after a start with the earlier files alice finds\n%s\nbefore it\n%s", got, aliceFinds)
	}
	asIfAlone("alice, after a start with the earlier files", alice, all)
	// The next start finds each file as its place's, and builds none.
	wikitest.RestartSearch(wk)
	before := wk.Search.PageReads.Load()
	if got := answers(guest); got != alone {
		t.Errorf("after the next start a visitor finds\n%s\nwant\n%s", got, alone)
	}
	if got := answers(alice); got != aliceFinds {
		t.Errorf("after the next start alice finds\n%s\nbefore it\n%s", got, aliceFinds)
	}
	for _, c := range []*search.IndexCache{&wk.Search.SearchIndexCache, &wk.Search.ChunkIndexCache} {
		for at, p := range c.Places {
			if !at.Shared() {
				continue // a user's own is in memory, and the group's files were not written anew: the page added since is a change beside them
			}
			if p.Moved || p.Base == nil || p.Base.Ix.Keys() == nil || len(p.Dead)+len(p.Delta) != 0 {
				t.Errorf("the next start, %s (tasks %v): moved %v, %d dead, %d new", c.File, at.Tasks, p.Moved, len(p.Dead), len(p.Delta))
			}
		}
	}
	t.Logf("the next start read %d pages for the docs and the results", wk.Search.PageReads.Load()-before)

	// The earlier Zonewiki once more, and back: it wrote its files with the
	// tasks again, new ones too, and left the tasks' files as they were.
	// The pages' files are written anew as before, and the tasks' files,
	// behind by those tasks, take them as changes.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for i := range 5 {
			sharedTasks = append(sharedTasks, wikitest.NewTask(ph, t, wk, "alice", fmt.Sprintf("Lorem zebrinxq %d", i), false))
		}
	})
	aliceFinds = answers(alice)
	notShown = earlier()
	wikitest.RestartSearch(wk)
	if got := answers(guest); got != alone {
		t.Errorf("back from the earlier Zonewiki a visitor finds\n%s\nwant\n%s", got, alone)
	}
	without("back from the earlier Zonewiki", notShown)
	asIfAlone("a visitor, back from the earlier Zonewiki", guest, shown)
	if got := answers(alice); got != aliceFinds {
		t.Errorf("back from the earlier Zonewiki alice finds\n%s\nbefore it\n%s", got, aliceFinds)
	}
	asIfAlone("alice, back from the earlier Zonewiki", alice, all)

	// The earlier files again, and while Zonewiki was down every doc in them
	// that is no visitor's changed: each task's title, each page that
	// refers to one. No doc now has a key of theirs, so nothing tells
	// that the files were written for the tasks too, and they stay as they
	// are: what they hold of the tasks is of docs that are gone, left out of
	// every search and of what it counts, as after any edit.
	earlier()
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		if err := os.Remove(wk.Store.StatePath("index", name)); err != nil {
			t.Fatal(err)
		}
	}
	for i, st := range sharedTasks {
		data := jsonobj.Obj{}
		data.Set("title", fmt.Sprintf("Zebrinxa plan beta %d", i))
		if _, err := wk.Tasks.UpdateTask(alice, st.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	write("main/e", "# Elk\n\nalpha, look at "+ref(task)+".\n\n## More\n\nalpha gamma, more.\n") // each section another
	for _, slug := range []string{"main/s", "main/c", "main/u"} {
		wikitest.ByHand(t, wk, slug+".md", nil)
	}
	wikitest.RestartSearch(wk)
	if got := answers(guest); got != alone {
		t.Errorf("after a start with the earlier files, their tasks changed, a visitor finds\n%s\nwant\n%s", got, alone)
	}
	asIfAlone("a visitor, the earlier files' tasks changed", guest, shown)
	asIfAlone("alice, the earlier files' tasks changed", alice, all)
	for _, c := range []*search.IndexCache{&wk.Search.SearchIndexCache, &wk.Search.ChunkIndexCache} {
		if p := wikitest.SharedIn(c); p.Moved || len(p.Dead) < len(sharedTasks)+4 || len(p.Delta) != 0 || len(keysOf(c.File)) != len(p.Base.Own) {
			t.Errorf("%s, the earlier file with its tasks changed: moved %v, %d docs gone from it, %d new, want it kept, with the %d tasks and the pages gone",
				c.File, p.Moved, len(p.Dead), len(p.Delta), len(sharedTasks))
		}
	}
}

// A page saved while a search runs: its doc was made from the file as the
// search listed it, and its text is read again later, for its tokens and for
// what a result shows. A save in between that puts a [[task:…]] into the
// page must give nothing of the page as it is now to the index the doc is
// in, the one a visitor searches: the text read has the task's title in the
// reference's place. On a wiki visitors edit, they make such saves
// themselves. The doc gives nothing then (SearchDoc.read), and the next
// search makes it anew, with the tasks' docs; someone signed in misses the
// page in that one search.
func TestAPageSavedDuringASearchGivesAVisitorNoTask(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/z": "# Zed\n\nzebrina quokkas\n",
		"main/a": "# Ay\n\nalpha beta\n",
		"main/e": "# Elk\n\nplain words\n",
	})
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Cfg.Public = store.PublicEdit
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Zebrinxa plan", false)
	})
	guest := func() *shared.Req { return &shared.Req{User: access.AsUser(store.Visitor)} } // a request each time: one lists the pages once
	alice := func() *shared.Req { return &shared.Req{User: access.AsUser("alice")} }
	plain, withRef := "# Elk\n\nplain words again\n", "# Elk\n\nplain words, see [[task:"+task.ID[:8]+"]]\n\n## [[task:"+task.ID[:8]+"]]\n\nmore\n"
	targets := func(docs []*search.SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.Search.ResultTarget(d))
		}
		return out
	}
	indexes := []struct {
		name  string
		cache *search.IndexCache
		docs  func(*shared.Req) []*search.SearchDoc // as SearchIndex and ChunkIndex list them, before they ask the cache
		index func(*shared.Req) *search.DocIndex
	}{
		{"pages", &wk.Search.SearchIndexCache, wk.Search.SearchDocs, wk.Search.SearchIndex},
		{"sections", &wk.Search.ChunkIndexCache, wk.Search.ChunkDocs, wk.Search.ChunkIndex},
	}
	finds := func(docs []*search.SearchDoc, slug string) bool {
		return slices.ContainsFunc(docs, func(d *search.SearchDoc) bool { return d.Slug == slug })
	}
	// nothing: x, a visitor's, holds nothing of the task: no word of its
	// title, none that starts as the typo does (it would stop the typo's
	// match), and the page's docs in it give no text.
	nothing := func(when string, x *search.DocIndex) {
		t.Helper()
		for _, q := range []string{"plan", "more", "plan more"} {
			if got := x.Search(q, 10); len(got) != 0 {
				t.Errorf("%s: a visitor's index finds %v for %q", when, targets(got), q)
			}
		}
		if got := targets(x.Search("zebrinx", 10)); !slices.Equal(got, []string{"main/z"}) {
			t.Errorf("%s: a visitor's zebrinx finds %v, want z by the typo", when, got)
		}
		for _, d := range wikitest.DocsOf(x) {
			if body, ok := d.Body(wk.Search); d.Slug == "main/e" && (ok || body != "" || d.Heading(wk.Search) != "" || strings.Contains(strings.Join(d.IndexTokens(wk.Search), " "), "plan") || d.HasPhrase(wk.Search, "plan")) {
				t.Errorf("%s: the page's doc gives its text now: %q %q %v", when, body, d.Heading(wk.Search), d.IndexTokens(wk.Search))
			}
		}
	}
	for _, ix := range indexes {
		for _, step := range []string{"a change to the index", "the index built", "the file's time the same"} {
			when := ix.name + ", " + step
			if step == "the file's time the same" && suiteOnSQLite {
				continue // a file's mtime: only a disk has it
			}
			suitePageNow(t, wk, "main/e", "# Elk\n\nplain words\n")
			ix.index(guest()) // the index as it was before the save
			switch step {
			case "the index built": // no index yet: the docs' tokens go into its file
				for _, name := range []string{"", "tasks-"} {
					os.Remove(wk.Store.StatePath("index", name+ix.cache.File))
				}
				wikitest.RestartSearch(wk)
			}
			suitePageNow(t, wk, "main/e", plain)
			docs := ix.docs(guest()) // the search lists the pages…
			suitePageNow(t, wk, "main/e", withRef)
			if step == "the file's time the same" { // two saves within one tick of the file system's clock
				for _, d := range docs {
					if d.Slug == "main/e" {
						if err := os.Chtimes(filepath.Join(wk.Store.Cfg.Data, "main/e.md"), d.Mtime, d.Mtime); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			nothing(when, ix.cache.Get(wk.Search, guest(), docs)) // …and reads them for their tokens after the save
			// Someone signed in doesn't find the page by its new words in
			// that search either.
			if got := ix.cache.Get(wk.Search, alice(), docs).Search("plan", 10); finds(got, "main/e") {
				t.Errorf("%s: the search that listed the page before the save finds it by the task's title", when)
			}
			// A third save takes the reference out again, so the page is
			// one a visitor's results show: the doc of the first still gives
			// nothing of the second, whose text was read for it.
			if step == "a change to the index" {
				suitePageNow(t, wk, "main/e", plain)
				nothing(when+", saved once more", ix.cache.Get(wk.Search, guest(), docs))
				suitePageNow(t, wk, "main/e", withRef)
			}
			// The next search has the page where it belongs, whatever the
			// file's time says: nothing of it for a visitor, all of it for
			// who sees the task.
			nothing(when+", the next search", ix.index(guest()))
			if got := ix.index(alice()).Search("plan", 10); !finds(got, "main/e") {
				t.Errorf("%s: the next search of someone signed in finds %v for the task's title, want the page too", when, targets(got))
			}
			wikitest.RestartSearch(wk)
			nothing(when+", after a start", ix.index(guest()))
		}
	}
	// Through both doors, with the page as it is at the end.
	for _, q := range []string{"plan", "more", "elk", "plain"} {
		if got := web(wk).doSearch(guest(), q, false, 10, false); len(got) != 0 {
			t.Errorf("a visitor's search for %q: %v", q, got)
		}
		if got := wk.Search.Retrieve(guest(), q, 10, "", false); len(got) != 0 {
			t.Errorf("a visitor's sections for %q: %v", q, targets(got))
		}
	}
}

// A task's result in the browser: what it is, and the tab, the list and the
// year of closed tasks its link opens. A page's has none of these.
func TestASearchsTaskResultOpensItsTask(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# Ay\n\nquokkalawn\n"})
	wikitest.WithUsers(t, wk, "alice")
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	alice := access.AsUser("alice")
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Mow the quokkalawn", true)
	})
	for _, done := range []bool{false, true} {
		tab, status := "open", "open"
		if done {
			tab, status = "closed", "done"
			data := jsonobj.Obj{}
			data.Set("completed", true)
			if _, err := wk.Tasks.UpdateTask(alice, task.ID, data, ""); err != nil {
				t.Fatal(err)
			}
		}
		ref := tasksyntax.ListRef(task.Owner, task.List)
		results := map[any]M{}
		for _, r := range web(wk).doSearch(&shared.Req{User: alice}, "quokkalawn", false, 10, false) {
			results[r["type"]] = r
		}
		r := results["task"]
		if want := tasksyntax.TaskHref(task.ID, tab, ref, ""); r["href"] != want || r["task_id"] != task.ID || r["status"] != status || r["list"] != ref || r["year"] != nil {
			t.Errorf("done %v: %v, want the link %s", done, r, want)
		}
		if p := results[nil]; p["href"] != "/page/main/a?hl=quokkalawn" || p["task_id"] != nil || p["list"] != nil {
			t.Errorf("the page's result: %v", p)
		}
	}
}

// A page's sections say its tasks' titles in place of its [[task:…]], as its
// own doc does, so they are made anew with it when a task changes: a section
// is found by the title its task has now, and by none it had, whether the
// task changed while Zonewiki ran or while it was down. The page is read
// once for its doc and its sections, not once for each.
func TestAPagesSectionsFollowItsTasks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# Ay\n\nalpha beta\n"})
	wikitest.WithUsers(t, wk, "alice")
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	alice := func() *shared.Req { return &shared.Req{User: access.AsUser("alice")} } // a request each time: one lists the pages once
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Mow the quokkalawn", false)
	})
	suitePageNow(t, wk, "main/plan", "# Plan\n\nIntro.\n\n## Garden\n\nFirst [[task:"+task.ID[:8]+"]].\n\n## Other\n\nNothing.\n")
	sections := func(q string) []string {
		var out []string
		for _, d := range wk.Search.Retrieve(alice(), q, 10, "", false) {
			out = append(out, wk.Search.ResultTarget(d))
		}
		return out
	}
	opens := func(q string) string { // what the page's result opens, in the browser
		for _, r := range web(wk).doSearch(alice(), q, false, 10, false) {
			if r["slug"] == "main/plan" {
				return r["href"].(string)
			}
		}
		return "no result"
	}
	found := func(when, now string, before ...string) {
		t.Helper()
		if got := sections(now); !slices.Contains(got, "main/plan#garden") {
			t.Errorf("%s: %q finds %v, want the section that says it", when, now, got)
		}
		if got := opens(now); !strings.HasSuffix(got, "#garden") {
			t.Errorf("%s: the result for %q opens %s, want the section that says it", when, now, got)
		} else if want := "/page/main/plan?hl=" + now + "#garden"; got != want {
			t.Errorf("%s: the result for %q opens %s, want %s, which marks the word", when, now, got, want)
		}
		for _, q := range before {
			if got := sections(q); slices.Contains(got, "main/plan#garden") || slices.Contains(got, "main/plan") {
				t.Errorf("%s: %q, a title from before, finds %v", when, q, got)
			}
			if got := opens(q); got != "no result" {
				t.Errorf("%s: %q, a title from before, has the result %s", when, q, got)
			}
		}
	}
	rename := func(title string) {
		t.Helper()
		data := jsonobj.Obj{}
		data.Set("title", title)
		if _, err := wk.Tasks.UpdateTask(access.AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	// listed: how many pages the next search reads to list its docs, for
	// both of its indexes.
	listed := func() int64 {
		before := wk.Search.PageReads.Load()
		wk.Search.SearchDocs(alice())
		wk.Search.ChunkDocs(alice())
		return wk.Search.PageReads.Load() - before
	}
	found("at first", "quokkalawn")

	rename("Trim the zebrahedge")
	if n := listed(); n != 1 {
		t.Errorf("after a task changed, the next search read %d pages for its docs, want the one page that refers to a task, once", n)
	}
	found("the task renamed", "zebrahedge", "quokkalawn")
	// The sections first (search_wiki asks for no page docs).
	rename("Rake the okapipath")
	before := wk.Search.PageReads.Load()
	wk.Search.ChunkDocs(alice())
	wk.Search.SearchDocs(alice())
	if n := wk.Search.PageReads.Load() - before; n != 1 {
		t.Errorf("after a task changed, the sections listed first, the search read %d pages for its docs, want 1", n)
	}
	found("renamed again", "okapipath", "zebrahedge", "quokkalawn")

	// Renamed while Zonewiki was down: a start takes the page's sections
	// from the index file no more than its doc.
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		os.Remove(wk.Store.StatePath("index", name)) // built again: the page's docs are in the files
	}
	wikitest.RestartSearch(wk)
	found("the files built", "okapipath")
	rename("Sweep the tapirterrace")
	wikitest.RestartSearch(wk)
	if n := listed(); n != 1 {
		t.Errorf("a start after a task changed read %d pages for its docs, want the one page that refers to a task, once", n)
	}
	found("renamed while down", "tapirterrace", "okapipath")

	// The task deleted: the section says nothing of it.
	if err := wk.Tasks.DeleteTask(access.AsUser("alice"), task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := sections("tapirterrace"); len(got) != 0 {
		t.Errorf("the task deleted: its title finds %v", got)
	}
	if got := sections("first"); !slices.Contains(got, "main/plan#garden") {
		t.Errorf("the task deleted: the section's own word finds %v", got)
	}
}

// Settings without users (every user removed) still filter a search by who
// asks, through both doors: in sharing mode no page that is not for
// sharing, and for a nameless asker no private task nor any page of alice's
// own folder.
func TestASearchHidesOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/plain": "# Plain\n\nquokkaplain\n", "main/secret/plan": "# Plan\n\nquokkashared\n"})
	wikitest.WithUsers(t, wk, "alice")
	wikitest.RestartSearch(wk)
	t.Cleanup(func() { wikitest.RestartSearch(wk) })
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "alice", "Quokkaprivate task", true)
	})
	suitePageNow(t, wk, layouttest.Own("alice", "diary"), "# Diary\n\nquokkadiary\n")
	wk.Store.Settings().Users = nil
	for _, rq := range []func() *shared.Req{
		func() *shared.Req { return &shared.Req{User: access.AsUser("")} },
		func() *shared.Req { return &shared.Req{User: access.AsUser(""), Sharing: true} },
	} {
		for _, q := range []string{"quokkaprivate", "quokkadiary", "quokkashared"} {
			if q == "quokkashared" && !rq().Sharing {
				continue
			}
			if got := web(wk).doSearch(rq(), q, false, 10, false); len(got) != 0 {
				t.Errorf("a nameless search for %q (sharing %v): %v", q, rq().Sharing, got)
			}
			if got := wk.Search.Retrieve(rq(), q, 10, "", false); len(got) != 0 {
				t.Errorf("a nameless search_wiki for %q (sharing %v): %d sections", q, rq().Sharing, len(got))
			}
		}
	}
	if got := wk.Search.Retrieve(nil, "quokkashared", 10, "", false); len(got) == 0 {
		t.Error("Zonewiki itself finds not the page: the test asks nothing")
	}
}
