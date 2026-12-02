package main

import (
	"fmt"
	"go/ast"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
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
	pages := maps.Clone(semanticPages)
	pages["plan"] = "# Plan\n\nBremsen, see [[task:a1b2c3d4]].\n"
	wk := wikitest.New(t, pages)
	withGroups(t, wk, nil, "alice", "bob")
	wk.Cfg.Public = wiki.PublicView
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	x := testIndex(t, wk)
	x.Sync()
	wk.Semantic = x
	found := func(who string) (pages, sections []string) {
		for _, r := range web(wk).doSearch(&wiki.Req{User: wiki.AsUser(who)}, "car repair", false, 10, false) {
			pages = append(pages, r["slug"].(string))
		}
		for _, d := range wk.Retrieve(&wiki.Req{User: wiki.AsUser(who)}, "car repair", 8, "", false) {
			sections = append(sections, d.Slug)
		}
		return pages, sections
	}
	if p, s := found("alice"); !slices.Equal(p, []string{"golf", "plan"}) || !slices.Equal(s, []string{"golf", "plan"}) {
		t.Fatalf("with its reference, who sees tasks finds the page by meaning: pages %v, sections %v", p, s)
	}
	if p, s := found(wiki.Visitor); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
		t.Errorf("with its reference, a visitor: pages %v, sections %v", p, s)
	}
	putPage(t, wk, "plan", "# Plan\n\nSee the list.\n") // saved without it, not embedded again
	if len(x.SearchWhere("car repair", func(slug string, tasks bool) bool { return slug == "plan" && tasks }, 1)) == 0 {
		t.Fatal("the test should have the page's vectors be those of its text with the reference")
	}
	for _, who := range []string{wiki.Visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
			t.Errorf("%s, vectors of the text with the reference: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
	x.Sync()
	for _, who := range []string{wiki.Visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
			t.Errorf("%s, embedded again: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
}

// restartSearch: search's caches as a start finds them, empty, but for the
// index files in .zone/index.
func restartSearch(wk *wiki.Wiki) {
	wk.SearchDocCache = wiki.PageCache[*wiki.SearchDoc]{}
	wk.ChunkDocCache = wiki.PageCache[[]*wiki.SearchDoc]{}
	wk.SearchIndexCache = wiki.IndexCache{File: "pages.idx"}
	wk.ChunkIndexCache = wiki.IndexCache{File: "sections.idx"}
	wk.DocTexts = wiki.TextCache{}
}

// sharedDocs: the shared place's pages (those that say no task's title).
var sharedDocs = wiki.DocPlace{Place: wiki.Everyone()}

// sharedIn: the shared place's pages in c with their index, as the cache has
// them among its places (none yet: an empty one).
func sharedIn(c *wiki.IndexCache) *wiki.PlaceDocs {
	if p := c.Places[sharedDocs]; p != nil {
		return p
	}
	return &wiki.PlaceDocs{}
}

// docsOf: the docs an index is over, in order.
func docsOf(x *wiki.DocIndex) []*wiki.SearchDoc {
	var docs []*wiki.SearchDoc
	for _, d := range x.All() {
		docs = append(docs, d)
	}
	return docs
}

// Search names the shared place where a place's docs differ by what the
// place is, and nowhere else: no index, key or file is everyone's but by
// the mechanism every place's are (PlaceOfDoc, IndexCache.View, PlacePath).
// The list only gets shorter.
func TestSearchKeepsNoIndexForEveryoneApart(t *testing.T) {
	today := map[string]int{
		"internal/wiki/searchindex.go IndexCache.PlacePath": 1, // its files are in the index folder itself, a group's in a folder there
	}
	// The semantic index is a package (go/internal/semantic), which can't
	// name the shared place; semantic.go is what the wiki hands it.
	searchFiles := []string{"internal/wiki/retrieval.go", "retrievalweb.go", "internal/wiki/searchdocs.go", "internal/wiki/searchindex.go", "internal/wiki/searchrank.go", "internal/wiki/semantic.go"}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "Everyone", "sharedDocs") || s.of(n, "Place", "Shared")
	})
	for where := range found {
		if file, _, _ := strings.Cut(where, " "); !slices.Contains(searchFiles, file) {
			delete(found, where)
		}
	}
	holdTo(t, []string{"IndexCache.PlacePath (searchindex.go)"}, found, today, "the shared place (Everyone(), Place.Shared, sharedDocs) in search's code",
		"The shared place's docs are one place's among the others: ask the doc's place (PlaceOfDoc) and the place who sees it (Place.Sees), "+
			"and keep its index as every place's is kept, not in a field, key or file of its own.")
}

// A doc is what it is whoever searches: its text, its tokens and its key
// are made once for every reader of its place (taskRefsAsTitles says only
// tasks every reader sees), and kept for all of them. So nothing in
// searchdocs.go names who asks or asks what someone may see; which docs an
// asker's search reads is the index's to say (searchindex.go: SeenBy), and
// what of the results they see is retrieval.go's (DocHider).
func TestADocIsWhatItIsWhoeverSearches(t *testing.T) {
	s := readSource(t)
	if s.files["internal/wiki/searchdocs.go"] == nil {
		t.Fatal("internal/wiki/searchdocs.go isn't there: the test would pass reading nothing")
	}
	ast.Inspect(s.files["internal/wiki/searchdocs.go"], func(n ast.Node) bool {
		if n != nil && (s.named(n, "Asker", "AsUser", "CanSee", "CanSeeTask", "seesTasksAt", "HiddenPage", "HiddenDoc", "DocVisible") ||
			s.of(n, "Req", "User", "Who") || s.of(n, "Place", "member", "Sees", "Own", "Theirs", "Writes")) {
			t.Errorf("%s: searchdocs.go names who asks. A doc is the same for every reader of its place: "+
				"which docs an asker's search reads goes in searchindex.go (DocPlace.SeenBy), what of the results they see in retrieval.go.",
				s.fset.Position(n.Pos()))
		}
		return true
	})
}

// scored: what an index finds for a query, each doc with its score to the
// last digit: what two indexes that rank alike print alike.
func scored(wk *wiki.Wiki, x *wiki.DocIndex, q string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d docs:", x.Count())
	for _, h := range x.Ix.Search(q, 500) {
		d := x.Doc(h.Doc)
		at := wk.ResultTarget(d)
		if d.Section {
			at += fmt.Sprintf(" §%d", d.Nth)
		}
		fmt.Fprintf(&b, " %s=%s", at, strconv.FormatFloat(h.Score, 'g', -1, 64))
	}
	return b.String()
}

// writePageNow: a page's file written, at another mtime each time.
func writePageNow(t *testing.T, wk *wiki.Wiki, slug, content string) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Duration(wk.PageReads.Add(1)) * time.Second)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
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
	wk := wikitest.New(t, map[string]string{
		"z":                        "# Zed\n\nzebrina quokkas\n",
		"a":                        "# Ay\n\nalpha beta\n",
		"b":                        "# Bee\n\nalpha gamma\n",
		"d":                        "# Dee\n\ntags: [fruit]\n\nomega delta, see [[z]].\n\n## Part\n\nlorem sectionword omega\n",
		"2026-11-30_10-00-00_note": "# Note\n\nlorem ipsum omega\n",
	})
	withGroups(t, wk, nil, "alice:dev", "bob")
	wk.Cfg.Public = wiki.PublicView
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	guest, alice := wiki.AsUser(wiki.Visitor), wiki.AsUser("alice") // a request each time: one lists the pages once
	queries := []string{"zebrinx", "beta gamma", "alpha", "alpha beta", "quokka", "zebrinxa", "plan", "elk", `"alpha beta"`, "-beta alpha",
		"quokkax", "secret", "alphaq", "groupthing", "devword", "devwrd", "omega delta", "sectionword", "sectionwrd", "lorem",
		"code block", "unresolved", "ffff0000", "#fruit", "is:task", "is:page alpha", "in:dev alpha", "bet", "gamm", "zzz"}
	targets := func(docs []*wiki.SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.ResultTarget(d))
		}
		return out
	}
	// All that a search answers, through both doors, for every query: the
	// browser's results, those no page links to and the notes among them,
	// search_wiki's sections, and what each of the asker's indexes finds,
	// with its scores.
	sections := func(user wiki.Asker, q string) []string {
		return targets(wk.Retrieve(&wiki.Req{User: user}, q, 10, "", false))
	}
	answers := func(user wiki.Asker) string {
		var b strings.Builder
		for _, q := range queries {
			fmt.Fprintf(&b, "%q: %v\n  %v\n  unlinked %v\n  notes %v\n  pages %s\n  sections %s\n", q, sections(user, q),
				web(wk).doSearch(&wiki.Req{User: user}, q, false, 50, false), web(wk).doSearch(&wiki.Req{User: user}, q, true, 50, false), web(wk).doSearch(&wiki.Req{User: user}, q, false, wiki.NotesFilterLimit, true),
				scored(wk, wk.SearchIndex(&wiki.Req{User: user}), q), scored(wk, wk.ChunkIndex(&wiki.Req{User: user}), q))
		}
		return b.String()
	}
	slugs := func(user wiki.Asker, q string) []string {
		var out []string
		for _, r := range web(wk).doSearch(&wiki.Req{User: user}, q, false, 10, false) {
			if r["type"] != "task" {
				out = append(out, r["slug"].(string))
			}
		}
		return out
	}
	// Each index rq searches is over exactly the docs it should be, and
	// finds what an index built over those alone finds, score for score.
	asIfAlone := func(who string, user wiki.Asker, mine func(*wiki.SearchDoc) bool) {
		t.Helper()
		for name, index := range map[string]func(*wiki.Req) *wiki.DocIndex{"pages": wk.SearchIndex, "sections": wk.ChunkIndex} {
			var want []*wiki.SearchDoc
			for _, d := range docsOf(index(nil)) {
				if mine(d) {
					want = append(want, d)
				}
			}
			got := index(&wiki.Req{User: user})
			if !slices.Equal(docsOf(got), want) {
				t.Errorf("%s, %s: the index is over %v, want %v", who, name, targets(docsOf(got)), targets(want))
			}
			fresh := wk.NewDocIndex(want)
			for _, q := range queries {
				if a, b := scored(wk, got, q), scored(wk, fresh, q); a != b {
					t.Errorf("%s, %s, %q: %v, an index of those docs alone finds %v", who, name, q, a, b)
				}
			}
		}
	}
	// What a visitor is shown: the pages they may open that refer to no
	// task. What alice sees: all that is hers to see.
	shown := func(d *wiki.SearchDoc) bool { return !d.IsTask() && !d.TaskRefs && wk.CanSee(guest, d.Slug) }
	all := func(d *wiki.SearchDoc) bool { return wk.DocVisible(alice, d) }

	// Without tasks: the typo finds the page, and the two pages tie in the
	// order they come.
	if got := sections(guest, "zebrinx"); !slices.Equal(got, []string{"z"}) {
		t.Fatalf("zebrinx without tasks: %v", got)
	}
	if got := slugs(guest, "zebrinx"); !slices.Equal(got, []string{"z"}) {
		t.Fatalf("zebrinx without tasks, in the browser: %v", got)
	}
	if got := slugs(guest, "beta gamma"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("beta gamma without tasks: %v", got)
	}
	if got := web(wk).doSearch(&wiki.Req{User: guest}, "omega", true, 50, false); len(got) != 2 {
		t.Fatalf("omega, where no page links to: %v, want d and the note", got)
	}
	if got := web(wk).doSearch(&wiki.Req{User: guest}, "omega", false, wiki.NotesFilterLimit, true); len(got) != 1 {
		t.Fatalf("omega among the notes: %v", got)
	}
	alone := answers(guest)

	// Shared tasks with a word that starts as the typo does, and with one
	// of the two words; a private one and a group's: nothing changes for the
	// visitor.
	task := newTestTask(t, wk, "alice", "Zebrinxa plan", false)
	sharedTasks := []*wiki.Task{task}
	for i := range 3 {
		sharedTasks = append(sharedTasks, newTestTask(t, wk, "alice", fmt.Sprintf("Beta %d", i), false))
	}
	own := newTestTask(t, wk, "alice", "Quokkax secret", true)
	devList, err := wk.CreateListOp(alice, "devwork", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "alice", "Alphaq groupthing", false, "list", devList)
	if got := answers(guest); got != alone {
		t.Errorf("with tasks a visitor finds\n%s\nwithout them\n%s", got, alone)
	}
	asIfAlone("a visitor, with tasks", guest, shown)
	// For who sees the tasks they count, as they did.
	if got := sections(alice, "zebrinx"); !slices.Equal(got, []string{"task:" + task.ID}) {
		t.Errorf("alice's zebrinx: %v, want the task by its prefix and no typo's match", got)
	}
	if got := slugs(alice, "beta gamma"); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("alice's beta gamma: %v, want b first (the tasks say beta too)", got)
	}
	asIfAlone("alice, with tasks", alice, all)

	// Pages that refer to a task are indexed with its title: nothing of
	// them for the visitor, not their own words either (alpha), wherever
	// the reference is: in the text, in one section only, in a code block,
	// to no task at all. Nor of a private page or a group's.
	ref := func(t *wiki.Task) string { return "[[task:" + t.ID[:8] + "]]" }
	withRef := "# Elk\n\nalpha alpha, see " + ref(task) + ".\n\n## More\n\nalpha gamma.\n"
	write := func(slug, content string) { t.Helper(); writePageNow(t, wk, slug, content) }
	write("e", withRef)
	write("s", "# Ess\n\nalpha intro\n\n## Part\n\nsectionword "+ref(task)+" beta\n")
	write("c", "# Cee\n\nalpha\n\n```\ncode block "+ref(task)+"\n```\n")
	write("u", "# You\n\nalpha unresolved [[task:ffff0000]] gamma\n")
	write("private/alice/p", "# Pee\n\nalpha "+ref(own)+" secret\n")
	for i := range 12 {
		write(fmt.Sprintf("groups/dev/g%d", i), fmt.Sprintf("# Gee %d\n\ndevword alpha beta %d\n", i, i))
	}
	write("groups/dev/r", "# Arr\n\ndevword "+ref(task)+" gamma\n")
	if got := answers(guest); got != alone {
		t.Errorf("with pages that refer to a task a visitor finds\n%s\nwithout them\n%s", got, alone)
	}
	asIfAlone("a visitor, with pages that refer to a task", guest, shown)
	asIfAlone("alice, with pages that refer to a task", alice, all)
	for q, page := range map[string]string{"zebrinxa": "e", "sectionword": "s#part", "code block": "c", "unresolved": "u", "quokkax": "private/alice/p", "devword plan": "groups/dev/r"} {
		if got := sections(alice, q); !slices.Contains(got, page) {
			t.Errorf("alice's %q: %v, want %s among them", q, got, page)
		}
	}
	aliceFinds := answers(alice)

	// The reference goes: the page is a visitor's from the next search on,
	// with all its words; and comes back: nothing of it again.
	write("e", "# Elk\n\nalpha alpha, see nothing.\n\n## More\n\nalpha gamma.\n")
	if got := slugs(guest, "elk"); !slices.Equal(got, []string{"e"}) {
		t.Errorf("the page without its reference: a visitor's elk finds %v", got)
	}
	if got := answers(guest); got == alone {
		t.Error("the page without its reference changes nothing for a visitor")
	}
	asIfAlone("a visitor, the reference gone", guest, shown)
	asIfAlone("alice, the reference gone", alice, all)
	write("e", withRef)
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
		ix, err := textsearch.OpenIndex(wk.StatePath("index", name))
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
	earlier := func() map[string][]*wiki.SearchDoc {
		t.Helper()
		notShown := map[string][]*wiki.SearchDoc{}
		for name, every := range map[string][]*wiki.SearchDoc{"pages.idx": docsOf(wk.SearchIndex(nil)), "sections.idx": docsOf(wk.ChunkIndex(nil))} {
			var docs []*wiki.SearchDoc
			for _, d := range every {
				if d.IsTask() && d.Task.Owner.Shared() || !d.IsTask() && wk.CanSee(guest, d.Slug) {
					docs = append(docs, d)
				}
			}
			err := textsearch.WriteIndex(wk.StatePath("index", name), len(docs), func(i int) textsearch.IndexDoc {
				d := *docs[i]
				if d.Section {
					d.TaskRefs = false
				}
				return textsearch.IndexDoc{Tokens: docs[i].IndexTokens(wk), Key: d.Key, Text: textsearch.Squash(docs[i].Text(wk)), Meta: wiki.DocMeta(&d)}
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
	without := func(when string, notShown map[string][]*wiki.SearchDoc) {
		t.Helper()
		for name, docs := range notShown {
			keys := keysOf(name)
			for _, d := range docs {
				if keys[d.Key] {
					t.Errorf("%s: %s still has %s after a visitor's search", when, name, wk.ResultTarget(d))
				}
			}
			if len(keys) == 0 {
				t.Errorf("%s: %s has no docs", when, name)
			}
		}
	}
	notShown := earlier()
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		if err := os.Remove(wk.StatePath("index", name)); err != nil {
			t.Fatal(err)
		}
	}
	restartSearch(wk)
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
	restartSearch(wk)
	before := wk.PageReads.Load()
	if got := answers(guest); got != alone {
		t.Errorf("after the next start a visitor finds\n%s\nwant\n%s", got, alone)
	}
	if got := answers(alice); got != aliceFinds {
		t.Errorf("after the next start alice finds\n%s\nbefore it\n%s", got, aliceFinds)
	}
	for _, c := range []*wiki.IndexCache{&wk.SearchIndexCache, &wk.ChunkIndexCache} {
		for at, p := range c.Places {
			if !at.Shared() {
				continue // a user's own is in memory, and the group's files were not written anew: the page added since is a change beside them
			}
			if p.Moved || p.Base == nil || p.Base.Ix.Keys() == nil || len(p.Dead)+len(p.Delta) != 0 {
				t.Errorf("the next start, %s (tasks %v): moved %v, %d dead, %d new", c.File, at.Tasks, p.Moved, len(p.Dead), len(p.Delta))
			}
		}
	}
	t.Logf("the next start read %d pages for the docs and the results", wk.PageReads.Load()-before)

	// The earlier Zonewiki once more, and back: it wrote its files with the
	// tasks again, new ones too, and left the tasks' files as they were.
	// The pages' files are written anew as before, and the tasks' files,
	// behind by those tasks, take them as changes.
	for i := range 5 {
		sharedTasks = append(sharedTasks, newTestTask(t, wk, "alice", fmt.Sprintf("Lorem zebrinxq %d", i), false))
	}
	aliceFinds = answers(alice)
	notShown = earlier()
	restartSearch(wk)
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
		if err := os.Remove(wk.StatePath("index", name)); err != nil {
			t.Fatal(err)
		}
	}
	for i, st := range sharedTasks {
		data := wiki.JSONObj{}
		data.Set("title", fmt.Sprintf("Zebrinxa plan beta %d", i))
		if _, err := wk.UpdateTask(alice, st.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	write("e", "# Elk\n\nalpha, look at "+ref(task)+".\n\n## More\n\nalpha gamma, more.\n") // each section another
	for _, slug := range []string{"s", "c", "u"} {
		if err := os.Remove(filepath.Join(wk.Cfg.Data, slug+".md")); err != nil {
			t.Fatal(err)
		}
	}
	restartSearch(wk)
	if got := answers(guest); got != alone {
		t.Errorf("after a start with the earlier files, their tasks changed, a visitor finds\n%s\nwant\n%s", got, alone)
	}
	asIfAlone("a visitor, the earlier files' tasks changed", guest, shown)
	asIfAlone("alice, the earlier files' tasks changed", alice, all)
	for _, c := range []*wiki.IndexCache{&wk.SearchIndexCache, &wk.ChunkIndexCache} {
		if p := sharedIn(c); p.Moved || len(p.Dead) < len(sharedTasks)+4 || len(p.Delta) != 0 || len(keysOf(c.File)) != len(p.Base.Own) {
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
	wk := wikitest.New(t, map[string]string{
		"z": "# Zed\n\nzebrina quokkas\n",
		"a": "# Ay\n\nalpha beta\n",
		"e": "# Elk\n\nplain words\n",
	})
	withUsers(t, wk, "alice")
	wk.Cfg.Public = wiki.PublicEdit
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	task := newTestTask(t, wk, "alice", "Zebrinxa plan", false)
	guest := func() *wiki.Req { return &wiki.Req{User: wiki.AsUser(wiki.Visitor)} } // a request each time: one lists the pages once
	alice := func() *wiki.Req { return &wiki.Req{User: wiki.AsUser("alice")} }
	plain, withRef := "# Elk\n\nplain words again\n", "# Elk\n\nplain words, see [[task:"+task.ID[:8]+"]]\n\n## [[task:"+task.ID[:8]+"]]\n\nmore\n"
	targets := func(docs []*wiki.SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.ResultTarget(d))
		}
		return out
	}
	indexes := []struct {
		name  string
		cache *wiki.IndexCache
		docs  func(*wiki.Req) []*wiki.SearchDoc // as SearchIndex and ChunkIndex list them, before they ask the cache
		index func(*wiki.Req) *wiki.DocIndex
	}{
		{"pages", &wk.SearchIndexCache, wk.SearchDocs, wk.SearchIndex},
		{"sections", &wk.ChunkIndexCache, wk.ChunkDocs, wk.ChunkIndex},
	}
	finds := func(docs []*wiki.SearchDoc, slug string) bool {
		return slices.ContainsFunc(docs, func(d *wiki.SearchDoc) bool { return d.Slug == slug })
	}
	// nothing: x, a visitor's, holds nothing of the task: no word of its
	// title, none that starts as the typo does (it would stop the typo's
	// match), and the page's docs in it give no text.
	nothing := func(when string, x *wiki.DocIndex) {
		t.Helper()
		for _, q := range []string{"plan", "more", "plan more"} {
			if got := x.Search(q, 10); len(got) != 0 {
				t.Errorf("%s: a visitor's index finds %v for %q", when, targets(got), q)
			}
		}
		if got := targets(x.Search("zebrinx", 10)); !slices.Equal(got, []string{"z"}) {
			t.Errorf("%s: a visitor's zebrinx finds %v, want z by the typo", when, got)
		}
		for _, d := range docsOf(x) {
			if body, ok := d.Body(wk); d.Slug == "e" && (ok || body != "" || d.Heading(wk) != "" || strings.Contains(strings.Join(d.IndexTokens(wk), " "), "plan") || d.HasPhrase(wk, "plan")) {
				t.Errorf("%s: the page's doc gives its text now: %q %q %v", when, body, d.Heading(wk), d.IndexTokens(wk))
			}
		}
	}
	for _, ix := range indexes {
		for _, step := range []string{"a change to the index", "the index built", "the file's time the same"} {
			when := ix.name + ", " + step
			writePageNow(t, wk, "e", "# Elk\n\nplain words\n")
			ix.index(guest()) // the index as it was before the save
			switch step {
			case "the index built": // no index yet: the docs' tokens go into its file
				for _, name := range []string{"", "tasks-"} {
					os.Remove(wk.StatePath("index", name+ix.cache.File))
				}
				restartSearch(wk)
			}
			writePageNow(t, wk, "e", plain)
			docs := ix.docs(guest()) // the search lists the pages…
			writePageNow(t, wk, "e", withRef)
			if step == "the file's time the same" { // two saves within one tick of the file system's clock
				for _, d := range docs {
					if d.Slug == "e" {
						if err := os.Chtimes(filepath.Join(wk.Cfg.Data, "e.md"), d.Mtime, d.Mtime); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			nothing(when, ix.cache.Get(wk, guest(), docs)) // …and reads them for their tokens after the save
			// Someone signed in doesn't find the page by its new words in
			// that search either.
			if got := ix.cache.Get(wk, alice(), docs).Search("plan", 10); finds(got, "e") {
				t.Errorf("%s: the search that listed the page before the save finds it by the task's title", when)
			}
			// A third save takes the reference out again, so the page is
			// one a visitor's results show: the doc of the first still gives
			// nothing of the second, whose text was read for it.
			if step == "a change to the index" {
				writePageNow(t, wk, "e", plain)
				nothing(when+", saved once more", ix.cache.Get(wk, guest(), docs))
				writePageNow(t, wk, "e", withRef)
			}
			// The next search has the page where it belongs, whatever the
			// file's time says: nothing of it for a visitor, all of it for
			// who sees the task.
			nothing(when+", the next search", ix.index(guest()))
			if got := ix.index(alice()).Search("plan", 10); !finds(got, "e") {
				t.Errorf("%s: the next search of someone signed in finds %v for the task's title, want the page too", when, targets(got))
			}
			restartSearch(wk)
			nothing(when+", after a start", ix.index(guest()))
		}
	}
	// Through both doors, with the page as it is at the end.
	for _, q := range []string{"plan", "more", "elk", "plain"} {
		if got := web(wk).doSearch(guest(), q, false, 10, false); len(got) != 0 {
			t.Errorf("a visitor's search for %q: %v", q, got)
		}
		if got := wk.Retrieve(guest(), q, 10, "", false); len(got) != 0 {
			t.Errorf("a visitor's sections for %q: %v", q, targets(got))
		}
	}
}

// A page's sections say its tasks' titles in place of its [[task:…]], as its
// own doc does, so they are made anew with it when a task changes: a section
// is found by the title its task has now, and by none it had, whether the
// task changed while Zonewiki ran or while it was down. The page is read
// once for its doc and its sections, not once for each.
func TestAPagesSectionsFollowItsTasks(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"a": "# Ay\n\nalpha beta\n"})
	withUsers(t, wk, "alice")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	alice := func() *wiki.Req { return &wiki.Req{User: wiki.AsUser("alice")} } // a request each time: one lists the pages once
	task := newTestTask(t, wk, "alice", "Mow the quokkalawn", false)
	writePageNow(t, wk, "plan", "# Plan\n\nIntro.\n\n## Garden\n\nFirst [[task:"+task.ID[:8]+"]].\n\n## Other\n\nNothing.\n")
	sections := func(q string) []string {
		var out []string
		for _, d := range wk.Retrieve(alice(), q, 10, "", false) {
			out = append(out, wk.ResultTarget(d))
		}
		return out
	}
	opens := func(q string) string { // what the page's result opens, in the browser
		for _, r := range web(wk).doSearch(alice(), q, false, 10, false) {
			if r["slug"] == "plan" {
				return r["href"].(string)
			}
		}
		return "no result"
	}
	found := func(when, now string, before ...string) {
		t.Helper()
		if got := sections(now); !slices.Contains(got, "plan#garden") {
			t.Errorf("%s: %q finds %v, want the section that says it", when, now, got)
		}
		if got := opens(now); !strings.HasSuffix(got, "#garden") {
			t.Errorf("%s: the result for %q opens %s, want the section that says it", when, now, got)
		}
		for _, q := range before {
			if got := sections(q); slices.Contains(got, "plan#garden") || slices.Contains(got, "plan") {
				t.Errorf("%s: %q, a title from before, finds %v", when, q, got)
			}
			if got := opens(q); got != "no result" {
				t.Errorf("%s: %q, a title from before, has the result %s", when, q, got)
			}
		}
	}
	rename := func(title string) {
		t.Helper()
		data := wiki.JSONObj{}
		data.Set("title", title)
		if _, err := wk.UpdateTask(wiki.AsUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	// listed: how many pages the next search reads to list its docs, for
	// both of its indexes.
	listed := func() int64 {
		before := wk.PageReads.Load()
		wk.SearchDocs(alice())
		wk.ChunkDocs(alice())
		return wk.PageReads.Load() - before
	}
	found("at first", "quokkalawn")

	rename("Trim the zebrahedge")
	if n := listed(); n != 1 {
		t.Errorf("after a task changed, the next search read %d pages for its docs, want the one page that refers to a task, once", n)
	}
	found("the task renamed", "zebrahedge", "quokkalawn")
	// The sections first (search_wiki asks for no page docs).
	rename("Rake the okapipath")
	before := wk.PageReads.Load()
	wk.ChunkDocs(alice())
	wk.SearchDocs(alice())
	if n := wk.PageReads.Load() - before; n != 1 {
		t.Errorf("after a task changed, the sections listed first, the search read %d pages for its docs, want 1", n)
	}
	found("renamed again", "okapipath", "zebrahedge", "quokkalawn")

	// Renamed while Zonewiki was down: a start takes the page's sections
	// from the index file no more than its doc.
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		os.Remove(wk.StatePath("index", name)) // built again: the page's docs are in the files
	}
	restartSearch(wk)
	found("the files built", "okapipath")
	rename("Sweep the tapirterrace")
	restartSearch(wk)
	if n := listed(); n != 1 {
		t.Errorf("a start after a task changed read %d pages for its docs, want the one page that refers to a task, once", n)
	}
	found("renamed while down", "tapirterrace", "okapipath")

	// The task deleted: the section says nothing of it.
	if err := wk.DeleteTask(wiki.AsUser("alice"), task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := sections("tapirterrace"); len(got) != 0 {
		t.Errorf("the task deleted: its title finds %v", got)
	}
	if got := sections("first"); !slices.Contains(got, "plan#garden") {
		t.Errorf("the task deleted: the section's own word finds %v", got)
	}
}
