package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"maps"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// Search and retrieval (retrieval.go, searchdocs.go, searchindex.go,
// searchrank.go): what the API tests can't reach.

// A page whose file vanishes or can't be read between listing and reading is
// left out of the search, not a failed search.
func TestUnreadablePagesAreSkipped(t *testing.T) {
	wk := testWiki(t, map[string]string{"fine": "# Fine\n\nzzqword here\n"})
	// A socket by a page's name can't be read (a link is no page at all:
	// iterPages skips it).
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(wk.cfg.Data, "unread.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if err := os.Symlink(filepath.Join(wk.cfg.Data, "nowhere.md"), filepath.Join(wk.cfg.Data, "gone.md")); err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, d := range wk.pageSearchDocs(nil) {
		slugs = append(slugs, d.Slug)
	}
	if len(slugs) != 1 || slugs[0] != "fine" {
		t.Errorf("pages searched: %q", slugs)
	}
}

func TestChunkSections(t *testing.T) {
	wk := newWiki()
	text := "Intro [link](http://x) text\n\n# Top\n\nOne\n\n```\n# not a heading\n```\n\n## Sub ##\n\nTwo\n\n#### Deep\n\nThree\n\n## Empty\n"
	got := wk.chunkSections(text, maxChunkChars)
	want := []chunkSection{
		{"", "Intro [link] text", 0, ""},
		{"Top", "One\n\n```\n# not a heading\n```", 1, "Top"},
		{"Sub", "Two", 2, "Top › Sub"},
		{"Deep", "Three", 4, "Top › Sub › Deep"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if a := sectionAnchorOf("Deep", 4); a != "" {
		t.Errorf("an h4 has no anchor: %q", a)
	}
}

func TestSplitLong(t *testing.T) {
	long := ""
	for i := 0; i < 30; i++ {
		long += "wörd "
	}
	eight := "wörd wörd wörd wörd wörd wörd wörd wörd"
	got := splitLong("short\n\n  \n"+long, 40) // Python's: embed._split_long
	want := []string{"short", eight, eight, eight, "wörd wörd wörd wörd wörd wörd"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %q, want %q", i, got[i], want[i])
		}
	}
}

// Adding users changes which documents are private without a document
// changing: the cache must not keep the split it made before.
func TestIndexCacheFollowsTheUsers(t *testing.T) {
	wk := testWiki(t, nil)
	docs := []*SearchDoc{
		{Slug: "plans", Tokens: fixedTokens("plans", "quokkaflute")},
		{Slug: "private/alice/diary", Tokens: fixedTokens("diary", "secretword")},
	}
	var c indexCache
	bob := &Req{user: asUser("bob")}
	if got := c.get(wk, bob, docs); got.count() != 2 {
		t.Fatalf("without users everything is shared: %d docs", got.count())
	}
	withUsers(t, wk, "alice", "bob")
	if got := c.get(wk, bob, docs); got.count() != 1 || docsOf(got)[0].Slug != "plans" || got.ix.Search("secretword", 5) != nil {
		t.Errorf("after users were added bob's index holds %d docs, and finds secretword: %v", got.count(), got.ix.Search("secretword", 5))
	}
	if got := c.get(wk, &Req{user: asUser("alice")}, docs); got.count() != 2 || len(got.ix.Search("secretword", 5)) != 1 {
		t.Errorf("alice's own page is missing from her index")
	}
	wk.settings().Users = nil
	if got := c.get(wk, bob, docs); got.count() != 2 {
		t.Errorf("after the users were removed everything is shared again: %d docs", got.count())
	}
}

// Edits, deletions and new pages and tasks, round after round: every
// viewer's index answers as one built afresh over what they may see, in the
// same order, whether the cache kept its base and corrected it or built it
// again. With the base in a file, Zonewiki starts again now and then, and finds
// it there.
func TestIndexCacheStaysAsIfBuiltAfresh(t *testing.T) {
	for _, file := range []string{"", "test.idx"} {
		t.Run("file "+file, func(t *testing.T) { indexCacheStaysAsIfBuiltAfresh(t, file) })
	}
}

func indexCacheStaysAsIfBuiltAfresh(t *testing.T, file string) {
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"all": {"dev"}}, "alice:dev", "bob", "carol:dev")
	r := rand.New(rand.NewSource(5))
	words := strings.Fields("apple apples applet banana bananas cherry cherries date fig grape grapes kiwi lemon lime mango melon nectar orange papaya peach pear plum quince raisin")
	tokens := func() []string {
		out := make([]string, 3+r.Intn(25))
		for i := range out {
			out[i] = words[r.Intn(len(words))]
		}
		return out
	}
	serial := 0
	newDoc := func() *SearchDoc {
		serial++
		switch r.Intn(8) {
		case 6: // a group's page, a group's that includes it, a group's nobody is in, no one's
			folder := []string{"groups/dev", "groups/all", "groups/empty", "private/nobody"}[r.Intn(4)]
			return &SearchDoc{Slug: fmt.Sprintf("%s/g%d", folder, serial), Tokens: fixedTokens(tokens()...)}
		case 0:
			return &SearchDoc{Slug: fmt.Sprintf("private/alice/a%d", serial), Tokens: fixedTokens(tokens()...)}
		case 1:
			return &SearchDoc{Slug: fmt.Sprintf("private/bob/b%d", serial), Tokens: fixedTokens(tokens()...)}
		case 2:
			owner := []Owner{"", "alice", "bob"}[r.Intn(3)]
			return &SearchDoc{Slug: taskfiles.DirName, Task: &Task{ID: fmt.Sprintf("t%d", serial), Owner: owner}, Tokens: fixedTokens(tokens()...)}
		}
		return &SearchDoc{Slug: fmt.Sprintf("p%d", serial), Tokens: fixedTokens(tokens()...)}
	}
	label := func(d *SearchDoc) string { return d.Slug + "/" + d.taskID() }
	keyed := func(d *SearchDoc) *SearchDoc { d.key = testKey(wk, d); return d }
	edited := func(d *SearchDoc) *SearchDoc { // the doc as a changed file would give it: new
		return keyed(&SearchDoc{Slug: d.Slug, Task: d.Task, Tokens: fixedTokens(tokens()...)})
	}
	var docs []*SearchDoc
	for i := 0; i < 240; i++ {
		docs = append(docs, newDoc())
		if i > 0 && r.Intn(6) == 0 { // the same words: equal scores, the order decides
			docs[i].Tokens = docs[i-1].Tokens
		}
		keyed(docs[i])
	}
	// Shared tasks enough for their index to be built again when all of
	// them change at once, with words of their own choosing.
	taskTokens := func() func() []string {
		serial++
		return fixedTokens(words[serial%len(words)], words[serial*7%len(words)], words[serial*11%len(words)], "apple")
	}
	for i := 0; i < 30; i++ {
		serial++
		docs = append(docs, keyed(&SearchDoc{Slug: taskfiles.DirName, Task: &Task{ID: fmt.Sprintf("t%d", serial)}, Tokens: taskTokens()}))
	}
	queries := []string{"apple", "banana cherry", "grap", "aple", "bananna", "pech", "zzzz", "kiwi lemon lime", "nectar orange papaya"}
	viewers := map[string]*Req{"alice": {user: asUser("alice")}, "bob": {user: asUser("bob")}, "carol": {user: asUser("carol")}, "leaf": nil}
	c := &indexCache{file: file}
	rebuilds, corrected, starts := 0, 0, 0
	placesCorrected, placesFromFiles := 0, 0
	var lastBase *docIndex
	tasksRebuilds, tasksCorrected, tasksFromFiles := 0, 0, 0
	var lastTasksBase *docIndex
	for round := 0; round < 60; round++ {
		if file != "" && round%7 == 3 { // Zonewiki starts again
			c, lastBase = &indexCache{file: file}, nil
			starts++
			lastTasksBase = nil
		}
		if round > 0 {
			for k := r.Intn(8); k >= 0; k-- { // a few edits, deletions, additions
				switch i := r.Intn(len(docs)); r.Intn(3) {
				case 0:
					docs[i] = edited(docs[i])
				case 1:
					docs = slices.Delete(docs, i, i+1)
				default:
					docs = slices.Insert(docs, i, keyed(newDoc()))
				}
			}
			if round%20 == 0 { // many at once: more than the base is kept for
				for i := range docs[:len(docs)/3] {
					docs[i] = edited(docs[i])
				}
			}
			if round%20 == 10 { // and every shared task at once
				for i, d := range docs {
					if d.isTask() && d.Task.Owner.Shared() {
						docs[i] = keyed(&SearchDoc{Slug: d.Slug, Task: d.Task, Tokens: taskTokens()})
					}
				}
			}
		}
		for name, rq := range viewers {
			got := c.get(wk, rq, docs)
			var visible []*SearchDoc
			for _, d := range docs {
				if rq == nil || wk.docVisible(rq.user, d) {
					visible = append(visible, d)
				}
			}
			want := wk.newDocIndex(visible)
			for _, q := range queries {
				for _, limit := range []int{4, 1000} {
					a, b := got.search(q, limit), want.search(q, limit)
					if len(a) != len(b) {
						t.Fatalf("round %d %s %q top %d: %d hits, want %d", round, name, q, limit, len(a), len(b))
					}
					for i := range a {
						if a[i] != b[i] {
							t.Fatalf("round %d %s %q top %d, hit %d: %s, want %s", round, name, q, limit, i, label(a[i]), label(b[i]))
						}
					}
				}
			}
			if !slices.Equal(docsOf(got), visible) {
				t.Fatalf("round %d %s: the docs differ from what the viewer may see", round, name)
			}
			if got.count() != len(visible) {
				t.Fatalf("round %d %s: counts %d docs, has %d", round, name, got.count(), len(visible))
			}
			for id, d := range got.all() {
				if got.doc(id) != d {
					t.Fatalf("round %d %s: %s has another's number in the index", round, name, label(d))
				}
			}
		}
		if sharedIn(c).base != lastBase && lastBase != nil {
			rebuilds++
		} else if len(sharedIn(c).dead)+len(sharedIn(c).delta) > 0 {
			corrected++
		}
		lastBase = sharedIn(c).base
		// The shared place's tasks have an index of their own beside its
		// pages', kept in every way too.
		if tasks := c.places[sharedTaskDocs]; tasks != nil && tasks.base != nil {
			if tasks.base != lastTasksBase && lastTasksBase != nil {
				tasksRebuilds++
			} else if len(tasks.dead)+len(tasks.delta) > 0 {
				tasksCorrected++
			}
			if tasks.base.ix.Keys() != nil {
				tasksFromFiles++
			}
			lastTasksBase = tasks.base
		}
		for at, p := range c.places {
			if at == sharedDocs {
				continue // counted above; these are the places beside it
			}
			if p.base != nil && len(p.dead)+len(p.delta) > 0 {
				placesCorrected++
			}
			if p.base != nil && p.base.ix.Keys() != nil {
				placesFromFiles++
			}
		}
	}
	if rebuilds < 3 || corrected < 10 || placesCorrected < 20 || file != "" && (starts < 5 || placesFromFiles < 20) {
		t.Errorf("the test should use every way: %d rebuilds, %d rounds with a corrected base, %d starts; places' indexes: %d times corrected, %d times from a file",
			rebuilds, corrected, starts, placesCorrected, placesFromFiles)
	}
	if tasksRebuilds < 2 || tasksCorrected < 10 || file != "" && tasksFromFiles < 20 {
		t.Errorf("the test should use every way for the shared place's tasks too: %d rebuilds, %d rounds with a corrected base, %d rounds with the base from a file",
			tasksRebuilds, tasksCorrected, tasksFromFiles)
	}
}

// testKey: a test doc's key, from what it is and its tokens.
func testKey(wk *Wiki, d *SearchDoc) textsearch.DocKey {
	return docKey("test", d.Slug, d.taskID(), strings.Join(d.tokens(wk), " "))
}

// A start finds the base in its file and doesn't build it: no doc's tokens
// are asked for, only those of a doc that changed meanwhile. A damaged file
// is built again.
func TestStartFindsTheIndexFile(t *testing.T) {
	wk := testWiki(t, nil)
	asked := 0
	doc := func(slug string, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
		d.key = docKey("test", slug, strings.Join(words, " "))
		return d
	}
	var docs []*SearchDoc
	for i := range 100 {
		docs = append(docs, doc(fmt.Sprintf("p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
	}
	search := func(c *indexCache) []*SearchDoc { return c.get(wk, nil, docs).search("apple w3", 1000) }
	want := search(&indexCache{file: "pages.idx"})
	if asked != len(docs) {
		t.Fatalf("the first build asked for %d docs' tokens", asked)
	}
	path := wk.statePath("index", "pages.idx")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	asked = 0
	if got := search(&indexCache{file: "pages.idx"}); !slices.Equal(got, want) || asked != 0 {
		t.Errorf("a start: %d docs' tokens asked for, the same hits: %v", asked, slices.Equal(got, want))
	}

	// Docs in another order than the file's, nothing else changed (a task
	// moved in its list): the file is used still, and equal scores go by the
	// order now.
	inOrder := slices.Clone(docs)
	p3 := docs[3] // has "w3": tied with p10, p17 …
	docs = append(slices.Delete(docs, 3, 4), p3)
	asked = 0
	rc := &indexCache{file: "pages.idx"}
	got := search(rc)
	if !sharedIn(rc).reordered || asked != 0 {
		t.Errorf("a start, the docs reordered: reordered %v, %d docs' tokens asked for", sharedIn(rc).reordered, asked)
	}
	if fresh := wk.newDocIndex(docs).search("apple w3", 1000); !slices.Equal(got, fresh) || slices.Equal(got, want) {
		t.Errorf("reordered: not as if built afresh")
	}
	docs = inOrder

	docs[5] = doc("p5", "apple", "w3", "w3") // changed while Zonewiki was down
	asked = 0
	c := &indexCache{file: "pages.idx"}
	got = search(c)
	if asked != 1 || len(sharedIn(c).dead) != 1 || len(sharedIn(c).delta) != 1 {
		t.Errorf("a start after an edit: %d docs' tokens asked for, %d dead, %d new", asked, len(sharedIn(c).dead), len(sharedIn(c).delta))
	}
	if fresh := wk.newDocIndex(docs).search("apple w3", 1000); !slices.Equal(got, fresh) {
		t.Errorf("after an edit: not as if built afresh")
	}

	b, _ := os.ReadFile(path)
	b[len(b)-1] ^= 1
	if err := os.WriteFile(path, b, 0o666); err != nil {
		t.Fatal(err)
	}
	asked = 0
	if got := search(&indexCache{file: "pages.idx"}); !slices.Equal(got, wk.newDocIndex(docs).search("apple w3", 1000)) || asked != 2*len(docs) {
		t.Errorf("a damaged file: %d docs' tokens asked for (built, and the check against a fresh one)", asked)
	}
}

// Users with nothing private of their own are searched with one and the same
// index, also while it has changes: how many users there are costs nothing.
func TestUsersWithNothingPrivateShareAnIndex(t *testing.T) {
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice", "bob", "carol")
	docs := []*SearchDoc{
		{Slug: "p1", Tokens: fixedTokens("apple")}, {Slug: "p2", Tokens: fixedTokens("pear")},
		{Slug: "private/alice/a", Tokens: fixedTokens("fig")},
	}
	var c indexCache
	c.get(wk, &Req{user: asUser("bob")}, docs)
	docs[1] = &SearchDoc{Slug: "p2", Tokens: fixedTokens("pear", "plum")} // an edit: the base now has changes
	bob, carol, alice := c.get(wk, &Req{user: asUser("bob")}, docs), c.get(wk, &Req{user: asUser("carol")}, docs), c.get(wk, &Req{user: asUser("alice")}, docs)
	if len(sharedIn(&c).dead)+len(sharedIn(&c).delta) == 0 {
		t.Fatal("the base should have changes")
	}
	if !slices.Equal(docsOf(bob), docsOf(carol)) || len(c.places) != 2 {
		t.Errorf("bob and carol have nothing private: the same docs, and one place beside the shared one (%d)", len(c.places))
	}
	if alice.count() != 3 || bob.count() != 2 {
		t.Errorf("alice has a private page: her index has %d docs, bob's %d", alice.count(), bob.count())
	}
}

// fixedTokens: a doc's tokens, as the doc asks for them.
func fixedTokens(w ...string) func() []string { return func() []string { return w } }

// A -word goes by the index, so it has to see what the tokens would have: the
// title and the slug, and a page edited since the index was built.
func TestExcludedWordsComeFromTheIndex(t *testing.T) {
	wk := testWiki(t, nil)
	docs := []*SearchDoc{
		{Slug: "a", Tokens: fixedTokens("apple", "spam")},
		{Slug: "b", Tokens: fixedTokens("apple")},
		{Slug: "c", Tokens: fixedTokens("apple", "spam")},
	}
	var c indexCache
	c.get(wk, nil, docs)
	docs[1] = &SearchDoc{Slug: "b", Tokens: fixedTokens("apple", "spam")} // an edit: now it holds it
	docs[2] = &SearchDoc{Slug: "c", Tokens: fixedTokens("apple")}         // and this one doesn't
	x := c.get(wk, nil, docs)
	var got []string
	for _, d := range wk.bm25(x, textsearch.ParseQuery("apple -spam"), 10, nil) {
		got = append(got, d.Slug)
	}
	if !slices.Equal(got, []string{"c"}) {
		t.Errorf("found %v, want only c", got)
	}
}

// Page and section docs keep no text: they read it from their file again,
// their tokens too, and a page gone since gives none.
func TestDocsReadTheirTextAgain(t *testing.T) {
	page := "# Gärten  ÜBER\n\nIntro with a [link](http://example.com/zzqtarget).\n\n## Roses\n\nRed zzqrose here.\n\n## Tulips\n\nYellow   Straße zzqtulip.\n"
	wk := testWiki(t, map[string]string{"garden": page})
	docs := wk.pageSearchDocs(nil)
	if len(docs) != 1 {
		t.Fatalf("%d docs", len(docs))
	}
	d := docs[0]
	body, ok := d.body(wk)
	if !ok || body != wk.searchText("garden", page) || strings.Contains(body, "zzqtarget") {
		t.Errorf("the page's text: %v %q", ok, body)
	}
	if !slices.Contains(d.tokens(wk), "zzqrose") || !d.hasPhrase(wk, "red zzqrose here") {
		t.Errorf("tokens %v", d.tokens(wk))
	}
	var tulips *SearchDoc
	for _, chunks := range perPage(wk, &wk.chunkDocCache, (*Req)(nil).pageStats(wk), wk.pageChunks, "", nil) {
		for _, c := range chunks {
			if c.heading(wk) == "Tulips" {
				tulips = c
			}
		}
	}
	if tulips == nil {
		t.Fatal("no Tulips section")
	}
	if body, ok := tulips.body(wk); !ok || body != "Yellow   Straße zzqtulip." || !strings.HasSuffix(tulips.text(wk), "Tulips\nYellow   Straße zzqtulip.") {
		t.Errorf("the section's text: %v %q / %q", ok, body, tulips.text(wk))
	}
	if toks := tulips.tokens(wk); !slices.Contains(toks, "zzqtulip") || slices.Contains(toks, "zzqrose") {
		t.Errorf("the section's tokens: %v", toks)
	}
	// What goes into the index file: the same tokens, the text squashed.
	for _, doc := range []*SearchDoc{d, tulips} {
		toks, squashed, same := doc.indexed(wk)
		if !slices.Equal(toks, doc.tokens(wk)) || squashed != textsearch.Squash(doc.text(wk)) || !same {
			t.Errorf("%s %q: indexed %q (same file %v), want %q", doc.Slug, doc.heading(wk), squashed, same, textsearch.Squash(doc.text(wk)))
		}
	}

	// The file changed since the docs were made: what is read is no longer
	// what their keys say (build stores them under no key).
	wk.docTexts = textCache{}
	later := d.Mtime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(wk.cfg.Data, "garden.md"), later, later); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*SearchDoc{d, tulips} {
		if _, _, same := doc.indexed(wk); same {
			t.Errorf("%s %q: a changed file read as the same", doc.Slug, doc.heading(wk))
		}
	}

	wk.docTexts = textCache{} // as after the cache started over
	if err := os.Remove(filepath.Join(wk.cfg.Data, "garden.md")); err != nil {
		t.Fatal(err)
	}
	if body, ok := d.body(wk); ok || body != "" {
		t.Errorf("a page gone: %v %q", ok, body)
	}
	if _, ok := tulips.body(wk); ok {
		t.Error("a page gone: its section still has text")
	}
}

// Phrases (phraseFirst, a quoted query's filters) checked in the index file
// (TextHas) find what the docs' own texts find in an index built in memory,
// also for a page changed since (not in the file) and after a start.
func TestPhrasesInTheFileAsInMemory(t *testing.T) {
	wk := testWiki(t, map[string]string{
		"alpha": "# Alpha\n\nThe quick brown fox jumps.\n",
		"beta":  "# Beta\n\nA quick fox, brown and lazy.\n",
		"gamma": "# Gamma\n\nbrown quick fox\n\n## Fox notes\n\nThe   QUICK Brown fox again.\n",
		"delta": "# Delta\n\nNothing about foxes here, quick or brown.\n",
	})
	queries := []string{`"quick brown fox"`, `fox "brown and lazy"`, `fox -"quick brown"`, `quick brown`, `"the quick" fox`, `-"fox" quick`}
	same := func(label string, c *indexCache) {
		t.Helper()
		docs := wk.pageSearchDocs(nil)
		got, want := c.get(wk, nil, docs), wk.newDocIndex(docs)
		if got.ix.Keys() == nil {
			t.Fatalf("%s: the index isn't from a file", label)
		}
		for _, raw := range queries {
			q := textsearch.ParseQuery(raw)
			a, b := wk.rankedDocs(q, got, nil, 100), wk.rankedDocs(q, want, nil, 100)
			if !slices.Equal(a, b) {
				t.Errorf("%s %s: %d hits, want %d", label, raw, len(a), len(b))
			}
		}
	}
	c := &indexCache{file: "pages.idx"}
	same("built", c)

	path := filepath.Join(wk.cfg.Data, "delta.md")
	if err := os.WriteFile(path, []byte("# Delta\n\nNow the quick brown fox, and brown and lazy too.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	same("a page changed", c)
	same("a start", &indexCache{file: "pages.idx"})
}

// A section doc keeps only what its page's sections share and which one it
// is: its heading, path, anchor and semantic key come from its page split
// again, and are what the split gives, a long section's parts too.
func TestSectionDocsReadWhatTheyShow(t *testing.T) {
	long := strings.Repeat("Many words in a long section. ", maxChunkChars/20)
	page := "# Garden\n\nIntro.\n\n## Roses\n\nRed.\n\n### Pruning\n\nIn March.\n\n#### Tools\n\nShears.\n\n## Long\n\n" + long + "\n"
	wk := testWiki(t, map[string]string{"garden": page})
	title, body := wk.semanticText(page, "garden")
	want := wk.chunkSections(body, maxChunkChars)
	var docs []*SearchDoc
	for _, d := range wk.chunkIndex(nil).all() {
		if d.Slug == "garden" {
			docs = append(docs, d)
		}
	}
	if len(docs) != len(want) || len(want) < 6 {
		t.Fatalf("%d section docs, the split has %d", len(docs), len(want))
	}
	for i, s := range want {
		d := docs[i]
		if d.heading(wk) != s.Heading || d.path(wk) != s.Path || d.anchor(wk) != sectionAnchorOf(s.Heading, s.Level) ||
			d.semKey(wk) != chunkKey(title, chunkText(s.Path, s.Body)) {
			t.Errorf("section %d: %q %q %q, want %+v", i, d.heading(wk), d.path(wk), d.anchor(wk), s)
		}
	}
	if d := wk.pageSearchDocs(nil)[0]; d.heading(wk) != "" || d.anchor(wk) != "" || d.path(wk) != "" {
		t.Errorf("a page doc has a section's: %q %q %q", d.heading(wk), d.anchor(wk), d.path(wk))
	}
}

// What every page and section costs while it is indexed: a doc of a few
// words (8 bytes each), not its text, headings or keys. A field added to
// SearchDoc is one more for each of hundreds of thousands of sections.
func TestSearchDocStaysSmall(t *testing.T) {
	if n := unsafe.Sizeof(SearchDoc{}); n > 144 {
		t.Errorf("a SearchDoc is %d bytes", n)
	}
}

// search_wiki (retrieve) fuses keywords with meaning: a section found only
// by meaning is matched to its doc by its key, worked out only for the
// pages hit.
func TestRetrieveFindsSectionsByMeaning(t *testing.T) {
	wk := testWiki(t, semanticPages)
	x := testIndex(wk, newRecorder(), nil)
	x.sync(wk)
	wk.semantic = x
	var got []string
	for _, d := range wk.retrieve(&Req{}, "car repair", 8, "", false) {
		got = append(got, wk.resultTarget(d))
	}
	if len(got) == 0 || got[0] != "golf#werkstatt" {
		t.Errorf("car repair: %v, want golf#werkstatt first", got)
	}
}

// A page's vectors may be of an earlier text than the page's now (the
// semantic index follows the pages on its own): those of a text that says
// tasks' titles rank no doc that doesn't say them (vectorsFor). A page saved
// without its [[task:…]] and not embedded again yet is found by meaning by
// no one, a public wiki's visitor least of all, until its vectors are those
// of what it says now.
func TestVectorsThatSayATasksTitleRankNoDocWithoutOne(t *testing.T) {
	pages := maps.Clone(semanticPages)
	pages["plan"] = "# Plan\n\nBremsen, see [[task:a1b2c3d4]].\n"
	wk := testWiki(t, pages)
	withGroups(t, wk, nil, "alice", "bob")
	wk.cfg.Public = publicView
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	x := testIndex(wk, newRecorder(), nil)
	x.sync(wk)
	wk.semantic = x
	found := func(who string) (pages, sections []string) {
		for _, r := range web(wk).doSearch(&Req{user: asUser(who)}, "car repair", false, 10, false) {
			pages = append(pages, r["slug"].(string))
		}
		for _, d := range wk.retrieve(&Req{user: asUser(who)}, "car repair", 8, "", false) {
			sections = append(sections, d.Slug)
		}
		return pages, sections
	}
	if p, s := found("alice"); !slices.Equal(p, []string{"golf", "plan"}) || !slices.Equal(s, []string{"golf", "plan"}) {
		t.Fatalf("with its reference, who sees tasks finds the page by meaning: pages %v, sections %v", p, s)
	}
	if p, s := found(visitor); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
		t.Errorf("with its reference, a visitor: pages %v, sections %v", p, s)
	}
	putPage(t, wk, "plan", "# Plan\n\nSee the list.\n") // saved without it, not embedded again
	if !x.pages["plan"].TaskRefs {
		t.Fatal("the test should have the page's vectors be those of its text with the reference")
	}
	for _, who := range []string{visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
			t.Errorf("%s, vectors of the text with the reference: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
	x.sync(wk)
	for _, who := range []string{visitor, "alice"} {
		if p, s := found(who); !slices.Equal(p, []string{"golf"}) || !slices.Equal(s, []string{"golf"}) {
			t.Errorf("%s, embedded again: pages %v, sections %v, want golf alone", who, p, s)
		}
	}
}

// restartSearch: search's caches as a start finds them, empty, but for the
// index files in .zone/index.
func restartSearch(wk *Wiki) {
	wk.searchDocCache = pageCache[*SearchDoc]{}
	wk.chunkDocCache = pageCache[[]*SearchDoc]{}
	wk.searchIndexCache = indexCache{file: "pages.idx"}
	wk.chunkIndexCache = indexCache{file: "sections.idx"}
	wk.docTexts = textCache{}
}

// A start makes the docs from the index files' metas, not from the pages:
// its first search reads no page that hasn't changed since (a page with
// [[task:…]] is read, its doc depends on the tasks), and answers as an index
// built anew. A page changed while Zonewiki was down is read, and only it.
func TestStartReadsNoPages(t *testing.T) {
	pages := map[string]string{
		"tasky": "# Tasky\n\nSee [[task:a1b2c3]] about apples.\n",
	}
	for i := range 30 {
		pages[fmt.Sprintf("notes/p%02d", i)] = fmt.Sprintf("# Page %d\n\ntags: [fruit]\n\nApples %d.\n\n## Pears\n\nPears and apples, %d.\n\n### Über\n\nPlums.\n", i, i%5, i%3)
	}
	wk := testWiki(t, pages)
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	targets := func(docs []*SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.resultTarget(d))
		}
		return out
	}
	queries := []string{"apples", "pears plums", "uber", "apples 3", "tasky"}
	same := func(label string) {
		t.Helper()
		pages, chunks := wk.searchIndex(nil), wk.chunkIndex(nil)
		for _, q := range queries {
			for _, x := range []*docIndex{pages, chunks} {
				fresh := wk.newDocIndex(docsOf(x))
				if a, b := targets(x.search(q, 100)), targets(fresh.search(q, 100)); !slices.Equal(a, b) {
					t.Errorf("%s %q: %v, want %v", label, q, a, b)
				}
			}
		}
	}
	same("built")
	for _, f := range []string{"pages.idx", "sections.idx"} {
		if _, err := os.Stat(wk.statePath("index", f)); err != nil {
			t.Fatal(err)
		}
	}

	restartSearch(wk)
	before := wk.pageReads.Load()
	pagesIx, chunksIx := wk.searchIndex(nil), wk.chunkIndex(nil)
	if n := wk.pageReads.Load() - before; n != 1 {
		t.Errorf("a start read %d pages, want 1 (the one with [[task:…]])", n)
	}
	if pagesIx.count() != len(pages) || chunksIx.count() < 3*30 {
		t.Fatalf("%d page docs, %d section docs", pagesIx.count(), chunksIx.count())
	}
	for _, d := range chunksIx.all() {
		if d.Slug == "notes/p07" && d.heading(wk) == "Über" {
			if body, ok := d.body(wk); !ok || body != "Plums." || d.anchor(wk) != "#über" || d.path(wk) != "Page 7 › Pears › Über" && d.path(wk) != "Pears › Über" {
				t.Errorf("a section from the file: %q %v %q %q", body, ok, d.anchor(wk), d.path(wk))
			}
		}
	}
	same("a start")

	path := filepath.Join(wk.cfg.Data, "notes", "p03.md")
	if err := os.WriteFile(path, []byte("# Page 3\n\nNow about quinces.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	restartSearch(wk)
	before = wk.pageReads.Load()
	wk.searchIndex(nil)
	wk.chunkIndex(nil)
	// tasky; p03 for its page doc and its sections; p03's tokens for each
	// index's changes.
	if n := wk.pageReads.Load() - before; n > 5 {
		t.Errorf("a start after an edit read %d pages", n)
	}
	queries = append(queries, "quinces")
	same("a start after an edit")
}

// A link among the groups' index folders is no group's folder: a start
// removes it, and writes and removes nothing where it points (each file
// there is the same file after, not one written anew with the same bytes),
// whether its name is a group's or no one's.
func TestALinkAmongTheGroupsIndexFoldersIsRemoved(t *testing.T) {
	wk := testWiki(t, map[string]string{"a": "# Ay\n\nalpha\n", "groups/dev/d": "# Dee\n\nalpha\n"})
	withGroups(t, wk, nil, "alice:dev", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	wk.searchIndex(nil)
	wk.chunkIndex(nil)
	real := wk.statePath("index", "groups", "dev")
	if _, err := os.Stat(filepath.Join(real, "pages.idx")); err != nil {
		t.Fatalf("the group's index file: %v", err)
	}
	// Elsewhere: a folder with files named as index files are, one a real
	// index (the group's own, copied) and all of them not Zonewiki's to touch.
	outside := t.TempDir()
	files := []string{"pages.idx", "sections.idx", "tasks-pages.idx", "tasks-sections.idx"}
	want, was := map[string][]byte{}, map[string]os.FileInfo{}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(real, f))
		if err != nil {
			b = []byte("not an index: " + f)
		}
		want[f] = b
		if err := os.WriteFile(filepath.Join(outside, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
		was[f], _ = os.Stat(filepath.Join(outside, f))
	}
	untouched := func(when string) {
		t.Helper()
		for _, f := range files {
			if b, err := os.ReadFile(filepath.Join(outside, f)); err != nil || !bytes.Equal(b, want[f]) {
				t.Errorf("%s: %s where the link pointed is gone or changed (%v)", when, f, err)
			} else if fi, _ := os.Stat(filepath.Join(outside, f)); !os.SameFile(fi, was[f]) {
				t.Errorf("%s: %s where the link pointed is another file now, written anew", when, f)
			}
		}
	}
	// The group's own folder replaced by a link, and one for no group.
	if err := os.RemoveAll(real); err != nil {
		t.Fatal(err)
	}
	links := []string{real, wk.statePath("index", "groups", "nobody")}
	for _, l := range links {
		if err := os.Symlink(outside, l); err != nil {
			t.Skip("no symlinks here:", err)
		}
	}

	// Where the index files are only read (eval), a start removes nothing,
	// the link neither, and nothing is written where it points.
	wk.writeIndexFiles = false
	restartSearch(wk)
	if got := len(wk.searchIndex(&Req{user: asUser("alice")}).search("alpha", 10)); got != 2 {
		t.Errorf("reading only, a member finds %d pages for alpha, want 2", got)
	}
	wk.chunkIndex(&Req{user: asUser("alice")})
	wk.writeIndexFiles = true
	untouched("after a start that only reads")
	for _, l := range links {
		if fi, err := os.Lstat(l); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("a start that only reads removed or replaced the link %s (%v)", filepath.Base(l), err)
		}
	}

	restartSearch(wk)
	for _, who := range []string{"bob", "alice"} {
		rq := &Req{user: asUser(who)}
		wk.pageSearchDocs(rq)
		wk.chunkDocs(rq)
		wk.searchIndex(rq)
		wk.chunkIndex(rq)
	}
	wk.searchIndex(nil)
	wk.chunkIndex(nil)
	untouched("after a start and its searches")
	if fi, err := os.Lstat(links[1]); err == nil {
		t.Errorf("the link for no group is still there (%v)", fi.Mode())
	}
	if fi, err := os.Lstat(real); err != nil || !fi.IsDir() {
		t.Errorf("the group's index folder is a folder again, made by its search: %v", err)
	}
	if got := len(wk.searchIndex(&Req{user: asUser("alice")}).search("alpha", 10)); got != 2 {
		t.Errorf("a member finds %d pages for alpha, want 2", got)
	}
}

// A link that takes a group's index folder's place while Zonewiki runs is
// followed neither: the group's index is built again, and its pages are
// then gone (when its files would be removed), with nothing written or
// removed where the link points, and a member finds the group's pages from
// memory.
func TestALinkPutAmongTheGroupsIndexFoldersLaterIsNotFollowed(t *testing.T) {
	wk := testWiki(t, map[string]string{"a": "# Ay\n\nalpha\n", "groups/dev/d": "# Dee\n\nalpha\n"})
	withGroups(t, wk, nil, "alice:dev", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	alice := &Req{user: asUser("alice")}
	wk.searchIndex(alice)
	wk.chunkIndex(alice)
	real := wk.statePath("index", "groups", "dev")
	outside := t.TempDir()
	files := []string{"pages.idx", "sections.idx", "tasks-pages.idx", "tasks-sections.idx"}
	want, was := map[string][]byte{}, map[string]os.FileInfo{}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(real, f))
		if err != nil {
			b = []byte("not an index: " + f)
		}
		want[f] = b
		if err := os.WriteFile(filepath.Join(outside, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
		was[f], _ = os.Stat(filepath.Join(outside, f))
	}
	untouched := func(when string) {
		t.Helper()
		entries, _ := os.ReadDir(outside)
		if len(entries) != len(files) {
			t.Errorf("%s: %d files where the link points, want %d", when, len(entries), len(files))
		}
		for _, f := range files {
			fi, err := os.Stat(filepath.Join(outside, f))
			if b, _ := os.ReadFile(filepath.Join(outside, f)); err != nil || !bytes.Equal(b, want[f]) || !os.SameFile(fi, was[f]) {
				t.Errorf("%s: %s where the link points is gone, changed or written anew (%v)", when, f, err)
			}
		}
	}
	if err := os.RemoveAll(real); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, real); err != nil {
		t.Skip("no symlinks here:", err)
	}
	for _, c := range []*indexCache{&wk.searchIndexCache, &wk.chunkIndexCache} {
		for _, tasks := range []bool{false, true} {
			if path := c.placePath(wk, docPlace{place: wk.ownerPlace(taskmodel.GroupOwner("dev")), tasks: tasks}); path != "" {
				t.Errorf("a group whose index folder is a link has its index at %q, want in memory", path)
			}
		}
	}
	// A place that was told its file before the link came opens none.
	if (&docSet{path: filepath.Join(real, "pages.idx")}).load(wk) {
		t.Error("an index was loaded from where the link points")
	}

	// More pages than an index takes as changes: it is built again.
	n := maxChanges(0) + 8
	for i := range n {
		writePageNow(t, wk, fmt.Sprintf("groups/dev/n%d", i), fmt.Sprintf("# N %d\n\nalpha %d\n\n## More\n\nbeta %d\n", i, i, i))
	}
	alice = &Req{user: asUser("alice")}
	if got := len(wk.searchIndex(alice).search("alpha", 1000)); got != n+2 {
		t.Errorf("a member finds %d pages for alpha, want %d", got, n+2)
	}
	if got := len(wk.chunkIndex(alice).search("beta", 1000)); got != n {
		t.Errorf("a member finds %d sections for beta, want %d", got, n)
	}
	untouched("after the group's indexes were built again")

	// The group's pages gone: its index files would be removed.
	if err := os.RemoveAll(filepath.Join(wk.cfg.Data, "groups", "dev")); err != nil {
		t.Fatal(err)
	}
	alice = &Req{user: asUser("alice")}
	if got := len(wk.searchIndex(alice).search("alpha", 1000)); got != 1 {
		t.Errorf("with the group's pages gone a member finds %d pages for alpha, want 1", got)
	}
	wk.chunkIndex(alice)
	untouched("after the group's pages were gone")
}

// A start finds the index files of a group no one is in any more too: its
// folder's pages are still its place's docs and their files are still there
// (sweep keeps them), so the first listing after a start reads none of
// those pages, nor does the first search.
func TestStartReadsNoPagesOfAGroupWithoutMembers(t *testing.T) {
	pages := map[string]string{"a": "# Ay\n\nalpha\n"}
	for i := range 10 {
		pages[fmt.Sprintf("groups/ops/n%d", i)] = fmt.Sprintf("# N %d\n\nalpha %d\n\n## More\n\nbeta %d\n", i, i, i)
		pages[fmt.Sprintf("groups/dev/d%d", i)] = fmt.Sprintf("# D %d\n\nalpha %d\n", i, i)
	}
	wk := testWiki(t, pages)
	withGroups(t, wk, nil, "alice:dev,ops", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	wk.searchIndex(nil)
	wk.chunkIndex(nil)
	withGroups(t, wk, nil, "alice:dev", "bob") // the last member of ops is removed
	wk.searchIndex(nil)
	wk.chunkIndex(nil)
	for _, f := range []string{"pages.idx", "sections.idx"} {
		if _, err := os.Stat(wk.statePath("index", "groups", "ops", f)); err != nil {
			t.Fatalf("the group's index file is kept while its folder has pages: %v", err)
		}
	}

	restartSearch(wk)
	before := wk.pageReads.Load()
	docs, chunks := wk.pageSearchDocs(&Req{user: asUser("bob")}), wk.chunkDocs(&Req{user: asUser("bob")})
	if n := wk.pageReads.Load() - before; n != 0 {
		t.Errorf("the first listing after a start read %d pages, want none", n)
	}
	if len(docs) != len(pages) || len(chunks) < len(pages)+10 {
		t.Errorf("the listing has %d page docs and %d section docs of %d pages", len(docs), len(chunks), len(pages))
	}
	pagesIx, chunksIx := wk.searchIndex(nil), wk.chunkIndex(nil)
	if n := wk.pageReads.Load() - before; n != 0 {
		t.Errorf("the first search after a start read %d pages, want none", n)
	}
	if pagesIx.count() != len(pages) || len(pagesIx.search("alpha 7", 100)) != len(pages) || len(chunksIx.search("beta", 100)) != 10 {
		t.Errorf("a start: %d page docs, %d found for alpha, %d sections for beta", pagesIx.count(), len(pagesIx.search("alpha 7", 100)), len(chunksIx.search("beta", 100)))
	}
}

// A doc's meta in the index file makes the doc again; one that isn't a
// doc's (a task's, cut short, another version) makes none.
func TestDocMeta(t *testing.T) {
	wk := testWiki(t, nil)
	mtime := time.Date(2026, 11, 8, 15, 4, 5, 123456789, time.UTC)
	key := textsearch.DocKey{1, 2, 3}
	for _, d := range []*SearchDoc{
		{Slug: "notes/über", Title: "Über alles", Mtime: mtime, Tags: []string{"a", "b c"}, TaskRefs: true, file: &pageFile{}},
		{Slug: "x", Title: "", Mtime: mtime, Section: true, nth: 300, file: &pageFile{}},
	} {
		got, ok := wk.docFromMeta(docMeta(d), key)
		if !ok || got.Slug != d.Slug || got.Title != d.Title || !got.Mtime.Equal(d.Mtime) || !slices.Equal(got.Tags, d.Tags) ||
			got.Section != d.Section || got.TaskRefs != d.TaskRefs || got.nth != d.nth || got.key != key ||
			got.file == nil || got.file.path != filepath.Join(wk.cfg.Data, filepath.FromSlash(d.Slug)+".md") {
			t.Errorf("%q: %+v", d.Slug, got)
		}
		m := docMeta(d)
		for cut := range len(m) {
			if _, ok := wk.docFromMeta(m[:cut], key); ok {
				t.Errorf("%q cut at %d: a doc", d.Slug, cut)
			}
		}
	}
	if docMeta(&SearchDoc{Task: &Task{ID: "t"}}) != nil {
		t.Error("a task has a meta")
	}
	if _, ok := wk.docFromMeta([]byte{metaVersion + 1, 0, 0, 0, 0}, key); ok {
		t.Error("another version's meta made a doc")
	}
}

// A rebuild with its base in a file merges from it: only the docs changed
// since are asked for their tokens, and it answers as one built anew.
func TestRebuildReadsOnlyChanges(t *testing.T) {
	wk := testWiki(t, nil)
	asked := 0
	doc := func(slug string, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
		d.key = docKey("test", slug, strings.Join(words, " "))
		return d
	}
	var docs []*SearchDoc
	for i := range 100 {
		docs = append(docs, doc(fmt.Sprintf("p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
	}
	c := &indexCache{file: "pages.idx"}
	c.get(wk, nil, docs)
	first := sharedIn(c).base
	for i := 0; i < 40; i++ { // past maxChanges: built again
		docs[i*2] = doc(fmt.Sprintf("p%d", i*2), "apple", "pear", fmt.Sprintf("w%d", i%5))
	}
	asked = 0
	got := c.get(wk, nil, docs).search("apple pear w3", 1000)
	if sharedIn(c).base == first {
		t.Fatal("not built again")
	}
	if asked != 40 {
		t.Errorf("the rebuild asked %d docs for their tokens, want the 40 changed", asked)
	}
	if fresh := wk.newDocIndex(docs).search("apple pear w3", 1000); !slices.Equal(got, fresh) {
		t.Error("not as if built afresh")
	}
}

// A change in a group's folder is a change to the group's index, as one to
// a shared page is to the shared one: the next member's search asks only the
// changed page for its tokens, and finds what an index built anew would.
// Past maxChanges the group's index is built again, and no one else's.
func TestAnEditInAGroupReadsOnlyThatPage(t *testing.T) {
	for _, file := range []string{"", "pages.idx"} {
		wk := testWiki(t, nil)
		withGroups(t, wk, nil, "alice:dev", "bob")
		asked := 0
		doc := func(slug string, words ...string) *SearchDoc {
			d := &SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
			d.key = docKey("test", slug, strings.Join(words, " "))
			return d
		}
		var docs []*SearchDoc
		for i := range 100 {
			docs = append(docs, doc(fmt.Sprintf("p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
			docs = append(docs, doc(fmt.Sprintf("groups/dev/g%d", i), "apple", "pear", fmt.Sprintf("w%d", i%5)))
		}
		alice := &Req{user: asUser("alice")}
		c := &indexCache{file: file}
		c.get(wk, alice, docs)
		dev := c.places[docPlace{place: place{ofGroup, "dev"}}]
		shared, group := sharedIn(c).base, dev.base
		if asked != len(docs) || group == nil {
			t.Fatalf("%q: the first search asked %d docs for their tokens, want each of the %d once", file, asked, len(docs))
		}
		fresh := func() []*SearchDoc { return wk.newDocIndex(docs).search("apple pear w3 plum", 1000) }

		asked = 0
		docs[7] = doc("groups/dev/g3", "apple", "plum", "w3")
		docs = slices.Delete(docs, 21, 22) // groups/dev/g10 is deleted
		docs = slices.Insert(docs, 40, doc("groups/dev/new", "plum", "plum"))
		got := c.get(wk, alice, docs).search("apple pear w3 plum", 1000)
		if asked != 2 || dev.base != group || len(dev.dead) != 2 || len(dev.delta) != 2 || sharedIn(c).base != shared || len(sharedIn(c).dead)+len(sharedIn(c).delta) != 0 {
			t.Errorf("%q: after three changes in the group: %d docs' tokens asked for (want the 2 new), the group's index made anew: %v, %d dead and %d new in it, %d changes to the shared one",
				file, asked, dev.base != group, len(dev.dead), len(dev.delta), len(sharedIn(c).dead)+len(sharedIn(c).delta))
		}
		asked = 0
		if want := fresh(); !slices.Equal(got, want) {
			t.Errorf("%q: after changes in the group: not as if built afresh", file)
		}
		// Who is not in the group searches the shared index as it was.
		asked = 0
		if bob := c.get(wk, &Req{user: asUser("bob")}, docs); bob != sharedIn(c).base || asked != 0 {
			t.Errorf("%q: bob's index is not the shared one, or docs were asked for it (%d)", file, asked)
		}

		edits := 0
		for i, d := range docs { // past maxChanges: the group's is built again
			if edits < 40 && strings.HasPrefix(d.Slug, "groups/dev/g") && d.Slug != "groups/dev/g3" {
				docs[i] = doc(d.Slug, "apple", "quince", fmt.Sprintf("w%d", i%3))
				edits++
			}
		}
		asked = 0
		got = c.get(wk, alice, docs).search("apple pear w3 plum", 1000)
		if dev.base == group || sharedIn(c).base != shared || len(dev.dead)+len(dev.delta) != 0 {
			t.Errorf("%q: past maxChanges: the group's index built again: %v, the shared one: %v", file, dev.base != group, sharedIn(c).base != shared)
		}
		// With its base in a file the rebuild merges from it: only the docs
		// changed since the file was written are asked for (the 2 before
		// were in the delta, not in the file).
		if file != "" && asked != 42 {
			t.Errorf("the rebuild asked %d docs for their tokens, want the 42 changed since the file was written", asked)
		}
		asked = 0
		if want := fresh(); !slices.Equal(got, want) {
			t.Errorf("%q: after the rebuild: not as if built afresh", file)
		}
	}
}

// A group's index is a file of its own in the group's folder under
// .zone/index/groups/ (its pages', and its lists' tasks'), made when a
// member first searches: the shared file has nothing of the group, a start
// finds the group's there and asks no doc for its tokens, what is one
// user's own is in no file, and a group's files go when its docs do.
func TestAGroupsIndexIsAFileOfItsOwn(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev", "bob", "carol:dev")
	asked := 0
	doc := func(slug string, task *Task, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: slug, Task: task, Tokens: func() []string { asked++; return words }}
		d.key = docKey("test", slug, d.taskID(), strings.Join(words, " "))
		return d
	}
	var docs []*SearchDoc
	for i := range 20 {
		docs = append(docs, doc(fmt.Sprintf("p%d", i), nil, "apple", fmt.Sprintf("w%d", i%7)))
		docs = append(docs, doc(fmt.Sprintf("groups/dev/g%d", i), nil, "apple", "ocelotharp", fmt.Sprintf("w%d", i%5)))
	}
	docs = append(docs, doc("private/alice/diary", nil, "apple", "annasword"))
	docs = append(docs, doc(taskfiles.DirName, &Task{ID: "t1", Owner: taskmodel.GroupOwner("dev")}, "apple", "devtask"))
	docs = append(docs, doc(taskfiles.DirName, &Task{ID: "t2", Owner: "alice"}, "apple", "ownt"))
	alice, bob, carol := &Req{user: asUser("alice")}, &Req{user: asUser("bob")}, &Req{user: asUser("carol")}
	sharedFile, pagesFile, tasksFile := wk.statePath("index", "pages.idx"), wk.statePath("index", "groups", "dev", "pages.idx"), wk.statePath("index", "groups", "dev", "tasks-pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }

	// Who is not in the group makes no file of it.
	c := &indexCache{file: "pages.idx"}
	c.get(wk, bob, docs)
	if !exists(sharedFile) || exists(pagesFile) || exists(tasksFile) {
		t.Fatalf("after bob's search: the shared file %v, the group's %v and %v", exists(sharedFile), exists(pagesFile), exists(tasksFile))
	}
	want := c.get(wk, alice, docs).search("apple ocelotharp devtask w3", 1000)
	if !exists(pagesFile) || !exists(tasksFile) {
		t.Fatalf("after alice's search: the group's files %v and %v", exists(pagesFile), exists(tasksFile))
	}
	// Each file has its place's docs and no other's; what is alice's own is
	// in none of them.
	keysOf := func(path string) map[textsearch.DocKey]bool {
		ix, err := textsearch.OpenIndex(path)
		if err != nil {
			t.Fatal(err)
		}
		keys := map[textsearch.DocKey]bool{}
		for _, k := range ix.Keys() {
			keys[k] = true
		}
		return keys
	}
	files := map[string]map[textsearch.DocKey]bool{sharedFile: keysOf(sharedFile), pagesFile: keysOf(pagesFile), tasksFile: keysOf(tasksFile)}
	for _, d := range docs {
		in := ""
		switch p := wk.placeOfDoc(d); {
		case p.shared():
			in = sharedFile
		case p.kind == ofGroup && p.tasks:
			in = tasksFile
		case p.kind == ofGroup:
			in = pagesFile
		}
		for path, keys := range files {
			if keys[d.key] != (path == in) {
				t.Errorf("%s %s in %s: %v", d.Slug, d.taskID(), path, keys[d.key])
			}
		}
	}
	entries, _ := os.ReadDir(wk.statePath("index", "groups"))
	if len(entries) != 1 {
		t.Errorf("%d folders in index/groups, want the one of dev", len(entries))
	}
	if info, err := os.Stat(pagesFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the group's file is readable by more than Zonewiki's user: %v", info.Mode().Perm())
	}

	// A start: the group's files are found, no doc of the shared ones or
	// the group's is asked for its tokens (alice's own two are), and a
	// member finds the same, another member with her.
	asked = 0
	c = &indexCache{file: "pages.idx"}
	if got := c.get(wk, alice, docs).search("apple ocelotharp devtask w3", 1000); !slices.Equal(got, want) || asked != 2 {
		t.Errorf("a start: %d docs' tokens asked for (want alice's own 2), the same hits: %v", asked, slices.Equal(got, want))
	}
	asked = 0
	if got := c.get(wk, carol, docs).search("ocelotharp", 1000); len(got) != 20 || asked != 0 {
		t.Errorf("carol after alice: %d of the group's 20 pages, %d docs' tokens asked for", len(got), asked)
	}
	if got := c.get(wk, bob, docs).search("ocelotharp ocelothar devtask", 1000); len(got) != 0 {
		t.Errorf("bob finds %d of the group's docs", len(got))
	}

	// A page edited while Zonewiki was down is the one change to the
	// group's index a start finds.
	docs[3] = doc("groups/dev/g1", nil, "apple", "ocelotharp", "plum")
	asked = 0
	c = &indexCache{file: "pages.idx"}
	got := c.get(wk, alice, docs).search("plum ocelotharp", 1000)
	if dev := c.places[docPlace{place: place{ofGroup, "dev"}}]; asked != 3 || len(dev.dead) != 1 || len(dev.delta) != 1 || got[0] != docs[3] {
		t.Errorf("a start after an edit in the group: %d docs' tokens asked for (want alice's own 2 and the page), %d dead, %d new", asked, len(dev.dead), len(dev.delta))
	}

	// The group's tasks are gone: their file goes, the pages' stays; then
	// the pages too, and the folder with them.
	noTasks := slices.DeleteFunc(slices.Clone(docs), func(d *SearchDoc) bool { return d.taskID() == "t1" })
	c.get(wk, alice, noTasks)
	if exists(tasksFile) || !exists(pagesFile) {
		t.Errorf("the group's tasks gone: their file is there %v, the pages' %v", exists(tasksFile), exists(pagesFile))
	}
	none := slices.DeleteFunc(slices.Clone(noTasks), func(d *SearchDoc) bool { return strings.HasPrefix(d.Slug, "groups/") })
	c.get(wk, alice, none)
	if exists(pagesFile) || exists(filepath.Dir(pagesFile)) {
		t.Errorf("the group's pages gone: their file is there %v, its folder %v", exists(pagesFile), exists(filepath.Dir(pagesFile)))
	}

	// Files left by a group that went while Zonewiki was down go at the
	// start's first search; another index's files there are left alone.
	c.get(wk, alice, docs)
	other := wk.statePath("index", "groups", "dev", "sections.idx")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	(&indexCache{file: "pages.idx"}).get(wk, bob, none)
	if exists(pagesFile) || exists(tasksFile) || !exists(other) {
		t.Errorf("a start without the group: its files are there %v %v, another index's %v", exists(pagesFile), exists(tasksFile), exists(other))
	}

	// A wiki only read (zonewiki eval) writes and removes none.
	(&indexCache{file: "pages.idx"}).get(wk, alice, docs)
	wk.writeIndexFiles = false
	(&indexCache{file: "pages.idx"}).get(wk, alice, none)
	if !exists(pagesFile) {
		t.Error("a wiki only read: the group's file was removed")
	}
}

// A group's pages are in no index but its members' (docs/spec/search.md,
// Who searches what): to anyone else the search is, to the last number, that of a
// wiki without the folder, so neither a ranking nor a typo's suggestion
// tells that a word is in there.
func TestAGroupsPagesAreInItsMembersIndexAlone(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev"}}, "alice:dev", "bob", "carol:dev")
	shared := []*SearchDoc{
		{Slug: "p1", Tokens: fixedTokens("apple", "pear", "roadmap")}, {Slug: "p2", Tokens: fixedTokens("pear", "pear", "plum")},
		{Slug: "p3", Tokens: fixedTokens("apple", "ocelotharq")},
	}
	groups := []*SearchDoc{
		{Slug: "groups/dev/a", Tokens: fixedTokens("ocelotharp", "apple", "apple", "apple")},
		{Slug: "groups/dev/b", Tokens: fixedTokens("ocelotharp", "pear", "pear", "pear", "pear", "pear", "pear")},
		{Slug: "groups/product/c", Tokens: fixedTokens("ocelotharp", "plum")},
		{Slug: "groups/nobody/d", Tokens: fixedTokens("ocelotharp")},
	}
	docs := slices.Concat(shared[:2], groups, shared[2:])
	var c indexCache
	bob, alice, carol := c.get(wk, &Req{user: asUser("bob")}, docs), c.get(wk, &Req{user: asUser("alice")}, docs), c.get(wk, &Req{user: asUser("carol")}, docs)
	if !slices.Equal(docsOf(bob), shared) {
		t.Fatalf("bob's index has %d docs, want the %d shared ones", bob.count(), len(shared))
	}
	if alice.count() != 6 || !slices.Equal(docsOf(alice), docsOf(carol)) {
		t.Errorf("alice's index has %d docs, carol's %d: the shared ones and their groups' three", alice.count(), carol.count())
	}
	// A group's pages are indexed once, for whoever is in it: two indexes
	// made (dev's and product's) beside the shared one, none for the folder
	// nobody is in.
	made := 0
	for _, l := range c.places {
		if l.base != nil {
			made++
		}
	}
	if dev := c.places[docPlace{place: place{ofGroup, "dev"}}]; made != 3 || len(c.places) != 4 || dev == nil || dev.base == nil {
		t.Errorf("%d indexes made of %d places, want the shared one's, dev's and product's of four", made, len(c.places))
	}
	without := wk.newDocIndex(shared)
	for _, q := range []string{"apple", "pear", "plum", "ocelotharp", "ocelothar", "ocelotharq", "apple pear", "roadmap"} {
		got, want := bob.search(q, 10), without.search(q, 10)
		if !slices.Equal(got, want) {
			t.Errorf("%q for bob: %d hits, in a wiki without the folder %d", q, len(got), len(want))
		}
	}
	// His typo of the group's word still finds his own page: the word is in no vocabulary of his.
	if hits := bob.search("ocelotharp", 10); len(hits) != 1 || hits[0].Slug != "p3" {
		t.Errorf("bob's search for the group's word: %d hits", len(hits))
	}
	if hits := alice.search("ocelotharp", 10); len(hits) != 3 {
		t.Errorf("alice's search for the group's word: %d hits, want her groups' three", len(hits))
	}
	// Zonewiki itself has every doc.
	if all := c.get(wk, nil, docs); all.count() != len(docs) {
		t.Errorf("Zonewiki's own index has %d docs", all.count())
	}
}

// A group's tasks are a place too, as its pages are: they are in its
// members' index alone, and a member who leaves the group no longer has
// them, though no task changed.
func TestAGroupsTasksAreInItsMembersIndexAlone(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:hiring", "bob", "carol:hiring")
	task := func(id string, owner Owner, words ...string) *SearchDoc {
		return &SearchDoc{Slug: "task:" + id, Task: &Task{ID: id, Owner: owner, List: "x"}, Tokens: fixedTokens(words...)}
	}
	shared := []*SearchDoc{
		{Slug: "p1", Tokens: fixedTokens("apple", "pear")}, task("t1", "", "pear", "plum"),
		{Slug: "p3", Tokens: fixedTokens("apple", "ocelotharq")},
	}
	theirs := []*SearchDoc{
		task("h1", "@hiring", "ocelotharp", "apple", "apple"), task("h2", "@hiring", "ocelotharp", "pear", "pear", "pear"),
	}
	docs := slices.Concat(shared[:2], theirs, shared[2:])
	var c indexCache
	bob, alice := c.get(wk, &Req{user: asUser("bob")}, docs), c.get(wk, &Req{user: asUser("alice")}, docs)
	if !slices.Equal(docsOf(bob), shared) {
		t.Fatalf("bob's index has %d docs, want the %d shared ones", bob.count(), len(shared))
	}
	if alice.count() != 5 || !slices.Equal(docsOf(alice), docsOf(c.get(wk, &Req{user: asUser("carol")}, docs))) {
		t.Errorf("alice's index has %d docs, want the shared ones and the group's two", alice.count())
	}
	without := wk.newDocIndex(shared)
	for _, q := range []string{"apple", "pear", "plum", "ocelotharp", "ocelothar", "ocelotharq", "apple pear"} {
		if got, want := bob.search(q, 10), without.search(q, 10); !slices.Equal(got, want) {
			t.Errorf("%q for bob: %d hits, in a wiki without the group's tasks %d", q, len(got), len(want))
		}
	}
	if hits := bob.search("ocelotharp", 10); len(hits) != 1 || hits[0].Slug != "p3" {
		t.Errorf("bob's search for the group's word: %d hits, want his own page by the typo", len(hits))
	}
	if hits := alice.search("ocelotharp", 10); len(hits) != 2 {
		t.Errorf("alice's search for the group's word: %d hits, want the group's two", len(hits))
	}
	// Carol leaves the group: her next search has none of its tasks.
	withGroups(t, wk, nil, "alice:hiring", "bob", "carol")
	if carol := c.get(wk, &Req{user: asUser("carol")}, docs); carol.count() != 3 {
		t.Errorf("carol out of the group: her index has %d docs", carol.count())
	}
}

// A search asks about each task owner once (docHider) and leaves out what
// hiddenDoc does, for each user: a group's tasks to who is none of it,
// another's private task and pages; and the next search sees a change of
// the group.
func TestASearchHidesWhatHiddenDocDoes(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:hiring", "bob", "carol:hiring")
	task := func(id string, owner Owner, list string) *SearchDoc {
		return &SearchDoc{Slug: "task:" + id, Task: &Task{ID: id, Owner: owner, List: list}}
	}
	docs := []*SearchDoc{
		task("t1", "", ""), task("t2", "", "team"), task("h1", "@hiring", "hiring"), task("t3", "", "team"),
		task("h2", "@hiring", "hiring"), task("a1", "alice", ""), task("b1", "bob", "mine"),
		{Slug: "p1"}, {Slug: "private/alice/notes"}, {Slug: "groups/hiring/plan"},
	}
	for _, rq := range []*Req{nil, {user: asUser("alice")}, {user: asUser("bob")}, {user: asUser("carol")}, {user: asUser(visitor)}} {
		hidden := wk.docHider(rq)
		for _, d := range docs {
			if got, want := hidden(d), wk.hiddenDoc(rq, d); got != want {
				t.Errorf("%v: %s hidden %v, hiddenDoc says %v", rq, d.Slug, got, want)
			}
		}
	}
	if hidden := wk.docHider(&Req{user: asUser("bob")}); !hidden(docs[2]) || hidden(docs[1]) {
		t.Errorf("bob sees the group's task, or not the team's")
	}
	withGroups(t, wk, nil, "alice:hiring", "bob", "carol")
	if hidden := wk.docHider(&Req{user: asUser("carol")}); !hidden(docs[2]) {
		t.Errorf("carol out of the group: her next search still has its task")
	}
}

// How long a member's index takes to put together when their group's folder
// is large (measured when group folders were built: 2,000 pages in a group of
// twenty); it says the time, and fails only where it is far off.
func TestAMembersIndexOfALargeGroup(t *testing.T) {
	if testing.Short() {
		t.Skip("a measurement")
	}
	wk := testWiki(t, nil)
	users := []string{"outsider"}
	for i := 0; i < 20; i++ {
		users = append(users, fmt.Sprintf("m%d:dev", i))
	}
	withGroups(t, wk, nil, users...)
	r := rand.New(rand.NewSource(7))
	text := func() []string {
		out := make([]string, 300)
		for i := range out {
			out[i] = fmt.Sprintf("w%d", r.Intn(5000))
		}
		return out
	}
	var docs []*SearchDoc
	for i := 0; i < 4000; i++ {
		slug := fmt.Sprintf("p%d", i)
		if i%2 == 0 {
			slug = "groups/dev/" + slug
		}
		docs = append(docs, &SearchDoc{Slug: slug, Tokens: fixedTokens(text()...)})
	}
	var c indexCache
	start := time.Now()
	c.get(wk, &Req{user: asUser("outsider")}, docs)
	base := time.Since(start)
	start = time.Now()
	first := c.get(wk, &Req{user: asUser("m0")}, docs)
	view := time.Since(start)
	start = time.Now()
	for i := 1; i < 20; i++ {
		c.get(wk, &Req{user: asUser(fmt.Sprintf("m%d", i))}, docs)
	}
	others := time.Since(start) / 19
	start = time.Now()
	hits := first.search("w17 w4242", 15)
	t.Logf("2,000 shared pages and 2,000 of a group, 300 words each: the shared index %v, a member's view %v, each further member's %v, a search in it %v (%d hits)",
		base, view, others, time.Since(start), len(hits))
	if first.count() != 4000 || view > 5*time.Second {
		t.Errorf("a member's view: %d docs in %v", first.count(), view)
	}
}

// sharedDocs: the shared place's pages (those that say no task's title).
var sharedDocs = docPlace{place: everyone()}

// sharedTaskDocs: the shared place's tasks, and its pages that say tasks'
// titles.
var sharedTaskDocs = docPlace{place: everyone(), tasks: true}

// sharedIn: the shared place's pages in c with their index, as the cache has
// them among its places (none yet: an empty one).
func sharedIn(c *indexCache) *placeDocs {
	if p := c.places[sharedDocs]; p != nil {
		return p
	}
	return &placeDocs{}
}

// docsOf: the docs an index is over, in order.
func docsOf(x *docIndex) []*SearchDoc {
	var docs []*SearchDoc
	for _, d := range x.all() {
		docs = append(docs, d)
	}
	return docs
}

// The shared place's index is one place's among the others: a search reads
// it because the shared place says its asker sees it, as it reads a group's
// because the group's place says so (docs/spec/search.md, Who searches
// what). The shared place takes everyone who asks, a visitor and a
// connection given less too, and for its tasks everyone but a visitor; a
// search for someone it didn't take reads nothing of it: no doc's tokens,
// no file, and to the last number the ranking of a wiki without the shared
// pages.
func TestTheSharedIndexIsChosenByItsPlace(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev", "bob", "carol:dev")
	asked := map[string]int{}
	doc := func(slug string, task *Task, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: slug, Task: task}
		d.Tokens = func() []string { asked[slug+"/"+d.taskID()]++; return words }
		d.key = docKey("test", slug, d.taskID(), strings.Join(words, " "))
		return d
	}
	// More of the group's than of everyone's: a member's view starts from
	// the group's index, and the shared one is a layer of it.
	var docs []*SearchDoc
	for i := range 3 {
		docs = append(docs, doc(fmt.Sprintf("p%d", i), nil, "apple", "sharedword", fmt.Sprintf("w%d", i)))
	}
	for i := range 6 {
		docs = append(docs, doc(fmt.Sprintf("groups/dev/g%d", i), nil, "apple", "ocelotharp", fmt.Sprintf("w%d", i%4)))
	}
	docs = append(docs, doc("private/alice/diary", nil, "apple", "annasword"))
	sharedTask := doc(taskfiles.DirName, &Task{ID: "t0"}, "apple", "sharedtask")
	docs = append(docs, sharedTask)
	docs = append(docs, doc(taskfiles.DirName, &Task{ID: "t1", Owner: taskmodel.GroupOwner("dev")}, "apple", "devtask"))
	queries := []string{"apple", "sharedword", "sharedwort", "sharedtask", "ocelotharp", "ocelothar", "annasword", "apple w1", "devtask w3"}
	sharedFile := wk.statePath("index", "pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	sharedTasksFile := wk.statePath("index", "tasks-pages.idx")
	same := func(who string, got *docIndex, visible []*SearchDoc) {
		t.Helper()
		if !slices.Equal(docsOf(got), visible) {
			t.Errorf("%s: the index is over %d docs, want the %d of the places that take them", who, got.count(), len(visible))
		}
		want := wk.newDocIndex(visible)
		for _, q := range queries {
			if a, b := got.search(q, 1000), want.search(q, 1000); !slices.Equal(a, b) {
				t.Errorf("%s, %q: %d hits, an index of what their places hold finds %d", who, q, len(a), len(b))
			}
		}
	}

	// Someone the shared place doesn't take, in the group: the group's docs
	// alone, and nothing of the shared place is made or read.
	c := &indexCache{file: "pages.idx"}
	member := asUser("carol")
	got := c.view(wk, docs, func(p docPlace) bool { return !p.shared() && p.sees(wk, member) })
	var groups []*SearchDoc
	for _, d := range docs {
		if p := wk.placeOfDoc(d); !p.shared() && p.sees(wk, member) {
			groups = append(groups, d)
		}
	}
	same("without the shared place", got, groups)
	if len(groups) != 7 || got.count() != 7 {
		t.Errorf("without the shared place: %d docs, want the group's 6 pages and its task", got.count())
	}
	if hits := got.search("sharedword sharedwort sharedtask", 1000); len(hits) != 0 {
		t.Errorf("without the shared place: %d hits for words only it has", len(hits))
	}
	for _, d := range docs {
		if wk.placeOfDoc(d).shared() && asked[d.Slug+"/"+d.taskID()] != 0 {
			t.Errorf("without the shared place: %s was asked for its tokens", d.Slug)
		}
	}
	if sharedIn(c).base != nil || exists(sharedFile) {
		t.Errorf("without the shared place: its index was made (%v), its file is there (%v)", sharedIn(c).base != nil, exists(sharedFile))
	}
	if c.places[sharedTaskDocs] == nil || c.places[sharedTaskDocs].base != nil || exists(sharedTasksFile) {
		t.Errorf("without the shared place: its tasks' index was made (%v), its file is there (%v)", c.places[sharedTaskDocs] == nil || c.places[sharedTaskDocs].base != nil, exists(sharedTasksFile))
	}

	// Everyone who asks is in the shared place: each one's index is
	// of the places that say they see them, the shared one among them.
	visitorRq := &Req{user: asUser(visitor)}
	askers := map[string]*Req{
		"alice":                      {user: asUser("alice")},
		"bob":                        {user: asUser("bob")},
		"a visitor":                  visitorRq,
		"alice's connection, less":   {user: asker{Name: "alice", NoPrivate: true}},
		"alice's connection, groups": {user: asker{Name: "alice", OnlyGroups: true}},
	}
	for who, rq := range askers {
		var visible []*SearchDoc
		shared := 0
		for _, d := range docs {
			if p := wk.placeOfDoc(d); p.seenBy(wk, rq.user) {
				visible = append(visible, d)
				if p.shared() {
					shared++
				}
			}
		}
		if want := map[bool]int{false: 4, true: 3}[rq == visitorRq]; shared != want {
			t.Errorf("%s: the shared place takes them for %d of its 4 docs, want %d", who, shared, want)
		}
		same(who, c.get(wk, rq, docs), visible)
	}
	if sharedIn(c).base == nil || !exists(sharedFile) {
		t.Errorf("the shared place's index was made (%v), its file is there (%v)", sharedIn(c).base != nil, exists(sharedFile))
	}
	if c.places[sharedTaskDocs].base == nil || !exists(sharedTasksFile) {
		t.Errorf("the shared place's tasks' index was made (%v), its file is there (%v)", c.places[sharedTaskDocs].base != nil, exists(sharedTasksFile))
	}
	// A visitor sees no task: the shared one is in no index they search,
	// and nothing of it was read for them (its file is the tasks' own).
	c = &indexCache{file: "pages.idx"}
	clear(asked)
	if slices.Contains(docsOf(c.get(wk, visitorRq, docs)), sharedTask) || !wk.hiddenDoc(visitorRq, sharedTask) ||
		asked[sharedTask.Slug+"/"+sharedTask.taskID()] != 0 || c.places[wk.placeOfDoc(sharedTask)].base != nil {
		t.Error("a visitor's search read the shared place's task")
	}
}

// Search names the shared place where a place's docs differ by what the
// place is, and nowhere else: no index, key or file is everyone's but by
// the mechanism every place's are (placeOfDoc, indexCache.view, placePath).
// The list only gets shorter.
func TestSearchKeepsNoIndexForEveryoneApart(t *testing.T) {
	today := map[string]int{
		"searchindex.go indexCache.placePath": 1, // its files are in the index folder itself, a group's in a folder there
	}
	searchFiles := []string{"retrieval.go", "retrievalweb.go", "searchdocs.go", "searchindex.go", "searchrank.go", "embed.go"}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "everyone", "sharedDocs") || s.of(n, "place", "shared")
	})
	for where := range found {
		if file, _, _ := strings.Cut(where, " "); !slices.Contains(searchFiles, file) {
			delete(found, where)
		}
	}
	holdTo(t, []string{"indexCache.placePath (searchindex.go)"}, found, today, "the shared place (everyone(), place.shared, sharedDocs) in search's code",
		"The shared place's docs are one place's among the others: ask the doc's place (placeOfDoc) and the place who sees it (place.sees), "+
			"and keep its index as every place's is kept, not in a field, key or file of its own.")
}

// A doc is what it is whoever searches: its text, its tokens and its key
// are made once for every reader of its place (taskRefsAsTitles says only
// tasks every reader sees), and kept for all of them. So nothing in
// searchdocs.go names who asks or asks what someone may see; which docs an
// asker's search reads is the index's to say (searchindex.go: seenBy), and
// what of the results they see is retrieval.go's (docHider).
func TestADocIsWhatItIsWhoeverSearches(t *testing.T) {
	s := readSource(t)
	ast.Inspect(s.files["searchdocs.go"], func(n ast.Node) bool {
		if n != nil && (s.named(n, "asker", "asUser", "canSee", "canSeeTask", "seesTasksAt", "hiddenPage", "hiddenDoc", "docVisible") ||
			s.of(n, "Req", "user", "who") || s.of(n, "place", "member", "sees", "own", "theirs", "writes")) {
			t.Errorf("%s: searchdocs.go names who asks. A doc is the same for every reader of its place: "+
				"which docs an asker's search reads goes in searchindex.go (docPlace.seenBy), what of the results they see in retrieval.go.",
				s.fset.Position(n.Pos()))
		}
		return true
	})
}

// Which indexes a search reads, for every kind of asker there is and every
// kind of place a doc can be in, written out: a place's pages for who sees
// the place, its tasks and its pages that say tasks' titles (a page with
// [[task:…]]) for who sees tasks there. So everyone who asks reads all of
// the shared place but a visitor, who reads its pages without a reference
// and nothing else; and a place that says a visitor is in it (a folder
// under the visitor's name, were there one) still gives its tasks to no
// visitor.
func TestEveryAskerReadsTheIndexesOfTheirPlaces(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, map[string][]string{"product": {"dev"}}, "alice:dev,ops", "bob", "carol:dev", "vera:dev", "dana")
	wk.settings().Users["vera"].Role, wk.settings().Users["dana"].Role = roleViewer, roleAdmin
	n := 0
	// Each doc with whose it is and what it is: "a page", "a page with a
	// reference", "a task".
	type kind struct{ whose, what string }
	kinds := map[*SearchDoc]kind{}
	var docs []*SearchDoc
	add := func(whose, what string, d *SearchDoc) {
		n++
		d.Tokens = fixedTokens("apple", fmt.Sprintf("w%d", n))
		kinds[d], docs = kind{whose, what}, append(docs, d)
	}
	pages := func(whose string, folder string) {
		add(whose, "a page", &SearchDoc{Slug: folder + "plain"})
		add(whose, "a page with a reference", &SearchDoc{Slug: folder + "refers", TaskRefs: true})
	}
	task := func(whose string, owner Owner) {
		add(whose, "a task", &SearchDoc{Slug: taskfiles.DirName, Task: &Task{ID: fmt.Sprintf("t%d", n), Owner: owner}})
	}
	pages("everyone's", "")
	pages("everyone's", "notes/")
	task("everyone's", taskmodel.SharedOwner)
	for _, user := range []string{"alice", "bob"} {
		pages(user+"'s", userFolder(user)+"/")
		task(user+"'s", taskmodel.UserOwner(user))
	}
	for _, group := range []string{"dev", "ops", "product"} {
		pages(group+"'s", groupFolder(group)+"/")
		task(group+"'s", taskmodel.GroupOwner(group))
	}
	// No one's: a group nobody is in, a user there isn't, the users' and the
	// groups' folders themselves.
	pages("no one's", groupFolder("nobody")+"/")
	task("no one's", taskmodel.GroupOwner("nobody"))
	pages("no one's", userFolder("ghost")+"/")
	task("no one's", taskmodel.UserOwner("ghost"))
	pages("no one's", usersFolder()+"/")
	pages("no one's", groupsFolder()+"/")
	// Under the visitor's name: its folder is no user's, and its tasks'
	// place is one that takes the visitor.
	pages("no one's", userFolder(visitor)+"/")
	task("the visitor's", taskmodel.UserOwner(visitor))
	pages("everyone's", taskFilesDir+"/t1/") // a task's files: no doc is there, and were one, it is as its path says

	// Whose docs each asker reads, all three kinds of them; a visitor's
	// are given apart.
	askers := map[string]struct {
		user  asker
		whose []string
	}{
		"a user in no group":                    {asUser("bob"), []string{"everyone's", "bob's"}},
		"a member of two groups":                {asUser("alice"), []string{"everyone's", "alice's", "dev's", "ops's", "product's"}}, // product is made of dev
		"a member of one":                       {asUser("carol"), []string{"everyone's", "dev's", "product's"}},
		"an admin in no group":                  {asUser("dana"), []string{"everyone's"}},
		"a viewer":                              {asUser("vera"), []string{"everyone's", "dev's", "product's"}},
		"no one":                                {asker{}, []string{"everyone's"}},
		"someone who is no user":                {asUser("mallory"), []string{"everyone's"}},
		"a connection without the private":      {asker{Name: "alice", NoPrivate: true}, []string{"everyone's", "dev's", "ops's", "product's"}},
		"a connection with one group":           {asUser("alice").WithGroups([]string{"dev"}), []string{"everyone's", "alice's", "dev's"}},
		"a connection with one group, no more":  {asker{Name: "alice", NoPrivate: true}.WithGroups([]string{"ops"}), []string{"everyone's", "ops's"}},
		"a connection with a group not theirs":  {asUser("carol").WithGroups([]string{"ops"}), []string{"everyone's"}},
		"a connection with no group":            {asUser("alice").WithGroups(nil), []string{"everyone's", "alice's"}},
		"a connection that only reads":          {asker{Name: "alice", ReadOnly: true}, []string{"everyone's", "alice's", "dev's", "ops's", "product's"}},
		"a viewer's connection, with one group": {asUser("vera").WithGroups([]string{"dev"}), []string{"everyone's", "dev's"}},
	}
	reads := func(who string, d *SearchDoc) bool {
		k := kinds[d]
		if who == "a visitor" {
			return k == kind{"everyone's", "a page"}
		}
		return slices.Contains(askers[who].whose, k.whose)
	}
	label := func(d *SearchDoc) string { return d.Slug + "/" + d.taskID() }
	read := 0
	for _, public := range []string{"", publicView, publicEdit} {
		wk.cfg.Public = public
		var c indexCache
		ask := func(who string, user asker) {
			var want []*SearchDoc
			for _, d := range docs {
				if reads(who, d) {
					want = append(want, d)
				}
			}
			got := docsOf(c.get(wk, &Req{user: user}, docs))
			read += len(got)
			if !slices.Equal(got, want) {
				var a, b []string
				for _, d := range got {
					a = append(a, label(d))
				}
				for _, d := range want {
					b = append(b, label(d))
				}
				t.Errorf("public %q, %s: the search reads %v, want %v", public, who, a, b)
			}
		}
		for who, a := range askers {
			ask(who, a.user)
		}
		ask("a visitor", asUser(visitor))
		if all := c.get(wk, nil, docs); !slices.Equal(docsOf(all), docs) {
			t.Errorf("public %q: Zonewiki itself reads %d of the %d docs", public, all.count(), len(docs))
		}
	}
	// The visitor's own name's tasks are a place's that takes the visitor,
	// and the cases above have a member's, a user's own and no one's read.
	visitors := docs[len(docs)-3]
	if at := wk.placeOfDoc(visitors); kinds[visitors].whose != "the visitor's" || !at.sees(wk, asUser(visitor)) || at.seenBy(wk, asUser(visitor)) || read < 3*(len(askers)+1)*3 {
		t.Errorf("the test should ask a place that takes a visitor for its tasks (it sees %v, reads %v), and read some docs (%d)", at.sees(wk, asUser(visitor)), at.seenBy(wk, asUser(visitor)), read)
	}
}

// A wiki whose shared place has no doc (every page and task is a user's or
// a group's) has no index of it, and no file: a search finds what an index
// over what its asker sees finds, whether the shared docs were never
// there, went, came back, or a start found their file or none.
func TestTheSharedPlaceWithoutDocsHasNoIndex(t *testing.T) {
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev", "bob")
	doc := func(slug string, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: slug, Tokens: fixedTokens(words...)}
		d.key = docKey("test", slug, strings.Join(words, " "))
		return d
	}
	none := []*SearchDoc{
		doc("groups/dev/a", "apple", "ocelotharp"), doc("groups/dev/b", "apple", "pear", "pear"), doc("private/alice/c", "apple", "fig"),
	}
	with := slices.Concat([]*SearchDoc{doc("p1", "apple", "sharedword"), doc("p2", "pear", "sharedword", "plum")}, none)
	alice, bob := &Req{user: asUser("alice")}, &Req{user: asUser("bob")}
	sharedFile := wk.statePath("index", "pages.idx")
	exists := func() bool { _, err := os.Stat(sharedFile); return err == nil }
	same := func(step string, c *indexCache, docs []*SearchDoc, file bool) {
		t.Helper()
		for who, rq := range map[string]*Req{"alice": alice, "bob": bob} {
			var visible []*SearchDoc
			for _, d := range docs {
				if wk.docVisible(rq.user, d) {
					visible = append(visible, d)
				}
			}
			got, want := c.get(wk, rq, docs), wk.newDocIndex(visible)
			if !slices.Equal(docsOf(got), visible) {
				t.Errorf("%s, %s: the index is over %d docs, want %d", step, who, got.count(), len(visible))
			}
			for _, q := range []string{"apple", "pear", "sharedword", "sharedwort", "ocelothar", "apple fig plum"} {
				if a, b := got.search(q, 1000), want.search(q, 1000); !slices.Equal(a, b) {
					t.Errorf("%s, %s, %q: %d hits, an index of what they see finds %d", step, who, q, len(a), len(b))
				}
			}
		}
		if exists() != file {
			t.Errorf("%s: the shared place's file is there: %v", step, exists())
		}
	}
	c := &indexCache{file: "pages.idx"}
	same("no shared docs", c, none, false)
	same("a start, still none", &indexCache{file: "pages.idx"}, none, false)
	c = &indexCache{file: "pages.idx"}
	same("a start, shared docs come", c, with, true)
	same("they go", c, none, false)
	same("and come back", c, with, true)
	// A file left from before (an earlier Zonewiki wrote one for no docs
	// too) is no index of anything now: a start with it finds the same.
	same("a start with their file, the docs gone", &indexCache{file: "pages.idx"}, none, true)
	same("a start with their file", &indexCache{file: "pages.idx"}, with, true)
	if err := os.Remove(sharedFile); err != nil {
		t.Fatal(err)
	}
	same("a start without it", &indexCache{file: "pages.idx"}, with, true)

	// The shared place's tasks have an index and a file of their own, and
	// neither where it has no task: the same of them, whatever its pages do.
	task := func(id string, words ...string) *SearchDoc {
		d := &SearchDoc{Slug: taskfiles.DirName, Task: &Task{ID: id}, Tokens: fixedTokens(words...)}
		d.key = docKey("test", d.Slug, id, strings.Join(words, " "))
		return d
	}
	tasks := slices.Concat([]*SearchDoc{task("t1", "apple", "sharedword"), task("t2", "pear", "sharedword", "plum")}, none)
	both := slices.Concat(with[:2], tasks)
	tasksFile := wk.statePath("index", "tasks-pages.idx")
	sameTasks := func(step string, c *indexCache, docs []*SearchDoc, pagesFile, file bool) {
		t.Helper()
		same(step, c, docs, pagesFile)
		if _, err := os.Stat(tasksFile); (err == nil) != file {
			t.Errorf("%s: the shared place's tasks' file is there: %v", step, err == nil)
		}
		if p := c.places[sharedTaskDocs]; (p != nil) != slices.ContainsFunc(docs, (*SearchDoc).isTask) {
			t.Errorf("%s: the shared place's tasks are a place of the cache's: %v", step, p != nil)
		}
	}
	c = &indexCache{file: "pages.idx"}
	sameTasks("shared pages, no shared task", c, with, true, false)
	sameTasks("the pages go", c, none, false, false)
	sameTasks("a start, still none", &indexCache{file: "pages.idx"}, none, false, false)
	c = &indexCache{file: "pages.idx"}
	sameTasks("a start, shared tasks come", c, tasks, false, true)
	sameTasks("they go", c, none, false, false)
	sameTasks("and come back", c, tasks, false, true)
	sameTasks("with pages", c, both, true, true)
	sameTasks("the tasks go, the pages stay", c, with, true, false)
	sameTasks("the tasks come back, the pages go", c, tasks, false, true)
	sameTasks("a start with their file, the tasks gone", &indexCache{file: "pages.idx"}, none, false, true)
	sameTasks("a start with their file", &indexCache{file: "pages.idx"}, tasks, false, true)
	if err := os.Remove(tasksFile); err != nil {
		t.Fatal(err)
	}
	sameTasks("a start without it", &indexCache{file: "pages.idx"}, tasks, false, true)
}

// scored: what an index finds for a query, each doc with its score to the
// last digit: what two indexes that rank alike print alike.
func scored(wk *Wiki, x *docIndex, q string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d docs:", x.count())
	for _, h := range x.ix.Search(q, 500) {
		d := x.doc(h.Doc)
		at := wk.resultTarget(d)
		if d.Section {
			at += fmt.Sprintf(" §%d", d.nth)
		}
		fmt.Fprintf(&b, " %s=%s", at, strconv.FormatFloat(h.Score, 'g', -1, 64))
	}
	return b.String()
}

// writePageNow: a page's file written, at another mtime each time.
func writePageNow(t *testing.T, wk *Wiki, slug, content string) {
	t.Helper()
	path := filepath.Join(wk.cfg.Data, filepath.FromSlash(slug)+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Duration(wk.pageReads.Add(1)) * time.Second)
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
	wk := testWiki(t, map[string]string{
		"z":                        "# Zed\n\nzebrina quokkas\n",
		"a":                        "# Ay\n\nalpha beta\n",
		"b":                        "# Bee\n\nalpha gamma\n",
		"d":                        "# Dee\n\ntags: [fruit]\n\nomega delta, see [[z]].\n\n## Part\n\nlorem sectionword omega\n",
		"2026-11-30_10-00-00_note": "# Note\n\nlorem ipsum omega\n",
	})
	withGroups(t, wk, nil, "alice:dev", "bob")
	wk.cfg.Public = publicView
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	guest, alice := asUser(visitor), asUser("alice") // a request each time: one lists the pages once
	queries := []string{"zebrinx", "beta gamma", "alpha", "alpha beta", "quokka", "zebrinxa", "plan", "elk", `"alpha beta"`, "-beta alpha",
		"quokkax", "secret", "alphaq", "groupthing", "devword", "devwrd", "omega delta", "sectionword", "sectionwrd", "lorem",
		"code block", "unresolved", "ffff0000", "#fruit", "is:task", "is:page alpha", "in:dev alpha", "bet", "gamm", "zzz"}
	targets := func(docs []*SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.resultTarget(d))
		}
		return out
	}
	// All that a search answers, through both doors, for every query: the
	// browser's results, those no page links to and the notes among them,
	// search_wiki's sections, and what each of the asker's indexes finds,
	// with its scores.
	sections := func(user asker, q string) []string {
		return targets(wk.retrieve(&Req{user: user}, q, 10, "", false))
	}
	answers := func(user asker) string {
		var b strings.Builder
		for _, q := range queries {
			fmt.Fprintf(&b, "%q: %v\n  %v\n  unlinked %v\n  notes %v\n  pages %s\n  sections %s\n", q, sections(user, q),
				web(wk).doSearch(&Req{user: user}, q, false, 50, false), web(wk).doSearch(&Req{user: user}, q, true, 50, false), web(wk).doSearch(&Req{user: user}, q, false, notesFilterLimit, true),
				scored(wk, wk.searchIndex(&Req{user: user}), q), scored(wk, wk.chunkIndex(&Req{user: user}), q))
		}
		return b.String()
	}
	slugs := func(user asker, q string) []string {
		var out []string
		for _, r := range web(wk).doSearch(&Req{user: user}, q, false, 10, false) {
			if r["type"] != "task" {
				out = append(out, r["slug"].(string))
			}
		}
		return out
	}
	// Each index rq searches is over exactly the docs it should be, and
	// finds what an index built over those alone finds, score for score.
	asIfAlone := func(who string, user asker, mine func(*SearchDoc) bool) {
		t.Helper()
		for name, index := range map[string]func(*Req) *docIndex{"pages": wk.searchIndex, "sections": wk.chunkIndex} {
			var want []*SearchDoc
			for _, d := range docsOf(index(nil)) {
				if mine(d) {
					want = append(want, d)
				}
			}
			got := index(&Req{user: user})
			if !slices.Equal(docsOf(got), want) {
				t.Errorf("%s, %s: the index is over %v, want %v", who, name, targets(docsOf(got)), targets(want))
			}
			fresh := wk.newDocIndex(want)
			for _, q := range queries {
				if a, b := scored(wk, got, q), scored(wk, fresh, q); a != b {
					t.Errorf("%s, %s, %q: %v, an index of those docs alone finds %v", who, name, q, a, b)
				}
			}
		}
	}
	// What a visitor is shown: the pages they may open that refer to no
	// task. What alice sees: all that is hers to see.
	shown := func(d *SearchDoc) bool { return !d.isTask() && !d.TaskRefs && wk.canSee(guest, d.Slug) }
	all := func(d *SearchDoc) bool { return wk.docVisible(alice, d) }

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
	if got := web(wk).doSearch(&Req{user: guest}, "omega", true, 50, false); len(got) != 2 {
		t.Fatalf("omega, where no page links to: %v, want d and the note", got)
	}
	if got := web(wk).doSearch(&Req{user: guest}, "omega", false, notesFilterLimit, true); len(got) != 1 {
		t.Fatalf("omega among the notes: %v", got)
	}
	alone := answers(guest)

	// Shared tasks with a word that starts as the typo does, and with one
	// of the two words; a private one and a group's: nothing changes for the
	// visitor.
	task := newTestTask(t, wk, "alice", "Zebrinxa plan", false)
	sharedTasks := []*Task{task}
	for i := range 3 {
		sharedTasks = append(sharedTasks, newTestTask(t, wk, "alice", fmt.Sprintf("Beta %d", i), false))
	}
	own := newTestTask(t, wk, "alice", "Quokkax secret", true)
	devList, err := wk.createListOp(alice, "devwork", false, false, "dev", "")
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
	ref := func(t *Task) string { return "[[task:" + t.ID[:8] + "]]" }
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
		ix, err := textsearch.OpenIndex(wk.statePath("index", name))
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
	earlier := func() map[string][]*SearchDoc {
		t.Helper()
		notShown := map[string][]*SearchDoc{}
		for name, every := range map[string][]*SearchDoc{"pages.idx": docsOf(wk.searchIndex(nil)), "sections.idx": docsOf(wk.chunkIndex(nil))} {
			var docs []*SearchDoc
			for _, d := range every {
				if d.isTask() && d.Task.Owner.Shared() || !d.isTask() && wk.canSee(guest, d.Slug) {
					docs = append(docs, d)
				}
			}
			err := textsearch.WriteIndex(wk.statePath("index", name), len(docs), func(i int) textsearch.IndexDoc {
				d := *docs[i]
				if d.Section {
					d.TaskRefs = false
				}
				return textsearch.IndexDoc{Tokens: docs[i].tokens(wk), Key: d.key, Text: textsearch.Squash(docs[i].text(wk)), Meta: docMeta(&d)}
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range docs {
				if !shown(d) {
					notShown[name] = append(notShown[name], d)
				}
			}
			if keys := keysOf(name); len(notShown[name]) < 8 || !keys[notShown[name][0].key] || len(keys) != len(docs) {
				t.Fatalf("%s as before: %d docs, %d of them not a visitor's", name, len(keys), len(notShown[name]))
			}
		}
		return notShown
	}
	without := func(when string, notShown map[string][]*SearchDoc) {
		t.Helper()
		for name, docs := range notShown {
			keys := keysOf(name)
			for _, d := range docs {
				if keys[d.key] {
					t.Errorf("%s: %s still has %s after a visitor's search", when, name, wk.resultTarget(d))
				}
			}
			if len(keys) == 0 {
				t.Errorf("%s: %s has no docs", when, name)
			}
		}
	}
	notShown := earlier()
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		if err := os.Remove(wk.statePath("index", name)); err != nil {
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
	before := wk.pageReads.Load()
	if got := answers(guest); got != alone {
		t.Errorf("after the next start a visitor finds\n%s\nwant\n%s", got, alone)
	}
	if got := answers(alice); got != aliceFinds {
		t.Errorf("after the next start alice finds\n%s\nbefore it\n%s", got, aliceFinds)
	}
	for _, c := range []*indexCache{&wk.searchIndexCache, &wk.chunkIndexCache} {
		for at, p := range c.places {
			if !at.shared() {
				continue // a user's own is in memory, and the group's files were not written anew: the page added since is a change beside them
			}
			if p.moved || p.base == nil || p.base.ix.Keys() == nil || len(p.dead)+len(p.delta) != 0 {
				t.Errorf("the next start, %s (tasks %v): moved %v, %d dead, %d new", c.file, at.tasks, p.moved, len(p.dead), len(p.delta))
			}
		}
	}
	t.Logf("the next start read %d pages for the docs and the results", wk.pageReads.Load()-before)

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
		if err := os.Remove(wk.statePath("index", name)); err != nil {
			t.Fatal(err)
		}
	}
	for i, st := range sharedTasks {
		data := jsonObj{}
		data.Set("title", fmt.Sprintf("Zebrinxa plan beta %d", i))
		if _, err := wk.updateTask(alice, st.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	write("e", "# Elk\n\nalpha, look at "+ref(task)+".\n\n## More\n\nalpha gamma, more.\n") // each section another
	for _, slug := range []string{"s", "c", "u"} {
		if err := os.Remove(filepath.Join(wk.cfg.Data, slug+".md")); err != nil {
			t.Fatal(err)
		}
	}
	restartSearch(wk)
	if got := answers(guest); got != alone {
		t.Errorf("after a start with the earlier files, their tasks changed, a visitor finds\n%s\nwant\n%s", got, alone)
	}
	asIfAlone("a visitor, the earlier files' tasks changed", guest, shown)
	asIfAlone("alice, the earlier files' tasks changed", alice, all)
	for _, c := range []*indexCache{&wk.searchIndexCache, &wk.chunkIndexCache} {
		if p := sharedIn(c); p.moved || len(p.dead) < len(sharedTasks)+4 || len(p.delta) != 0 || len(keysOf(c.file)) != len(p.base.own) {
			t.Errorf("%s, the earlier file with its tasks changed: moved %v, %d docs gone from it, %d new, want it kept, with the %d tasks and the pages gone",
				c.file, p.moved, len(p.dead), len(p.delta), len(sharedTasks))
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
	wk := testWiki(t, map[string]string{
		"z": "# Zed\n\nzebrina quokkas\n",
		"a": "# Ay\n\nalpha beta\n",
		"e": "# Elk\n\nplain words\n",
	})
	withUsers(t, wk, "alice")
	wk.cfg.Public = publicEdit
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	task := newTestTask(t, wk, "alice", "Zebrinxa plan", false)
	guest := func() *Req { return &Req{user: asUser(visitor)} } // a request each time: one lists the pages once
	alice := func() *Req { return &Req{user: asUser("alice")} }
	plain, withRef := "# Elk\n\nplain words again\n", "# Elk\n\nplain words, see [[task:"+task.ID[:8]+"]]\n\n## [[task:"+task.ID[:8]+"]]\n\nmore\n"
	targets := func(docs []*SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.resultTarget(d))
		}
		return out
	}
	indexes := []struct {
		name  string
		cache *indexCache
		docs  func(*Req) []*SearchDoc // as searchIndex and chunkIndex list them, before they ask the cache
		index func(*Req) *docIndex
	}{
		{"pages", &wk.searchIndexCache, wk.searchDocs, wk.searchIndex},
		{"sections", &wk.chunkIndexCache, wk.chunkDocs, wk.chunkIndex},
	}
	finds := func(docs []*SearchDoc, slug string) bool {
		return slices.ContainsFunc(docs, func(d *SearchDoc) bool { return d.Slug == slug })
	}
	// nothing: x, a visitor's, holds nothing of the task: no word of its
	// title, none that starts as the typo does (it would stop the typo's
	// match), and the page's docs in it give no text.
	nothing := func(when string, x *docIndex) {
		t.Helper()
		for _, q := range []string{"plan", "more", "plan more"} {
			if got := x.search(q, 10); len(got) != 0 {
				t.Errorf("%s: a visitor's index finds %v for %q", when, targets(got), q)
			}
		}
		if got := targets(x.search("zebrinx", 10)); !slices.Equal(got, []string{"z"}) {
			t.Errorf("%s: a visitor's zebrinx finds %v, want z by the typo", when, got)
		}
		for _, d := range docsOf(x) {
			if body, ok := d.body(wk); d.Slug == "e" && (ok || body != "" || d.heading(wk) != "" || strings.Contains(strings.Join(d.tokens(wk), " "), "plan") || d.hasPhrase(wk, "plan")) {
				t.Errorf("%s: the page's doc gives its text now: %q %q %v", when, body, d.heading(wk), d.tokens(wk))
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
					os.Remove(wk.statePath("index", name+ix.cache.file))
				}
				restartSearch(wk)
			}
			writePageNow(t, wk, "e", plain)
			docs := ix.docs(guest()) // the search lists the pages…
			writePageNow(t, wk, "e", withRef)
			if step == "the file's time the same" { // two saves within one tick of the file system's clock
				for _, d := range docs {
					if d.Slug == "e" {
						if err := os.Chtimes(filepath.Join(wk.cfg.Data, "e.md"), d.Mtime, d.Mtime); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			nothing(when, ix.cache.get(wk, guest(), docs)) // …and reads them for their tokens after the save
			// Someone signed in doesn't find the page by its new words in
			// that search either.
			if got := ix.cache.get(wk, alice(), docs).search("plan", 10); finds(got, "e") {
				t.Errorf("%s: the search that listed the page before the save finds it by the task's title", when)
			}
			// A third save takes the reference out again, so the page is
			// one a visitor's results show: the doc of the first still gives
			// nothing of the second, whose text was read for it.
			if step == "a change to the index" {
				writePageNow(t, wk, "e", plain)
				nothing(when+", saved once more", ix.cache.get(wk, guest(), docs))
				writePageNow(t, wk, "e", withRef)
			}
			// The next search has the page where it belongs, whatever the
			// file's time says: nothing of it for a visitor, all of it for
			// who sees the task.
			nothing(when+", the next search", ix.index(guest()))
			if got := ix.index(alice()).search("plan", 10); !finds(got, "e") {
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
		if got := wk.retrieve(guest(), q, 10, "", false); len(got) != 0 {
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
	wk := testWiki(t, map[string]string{"a": "# Ay\n\nalpha beta\n"})
	withUsers(t, wk, "alice")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	alice := func() *Req { return &Req{user: asUser("alice")} } // a request each time: one lists the pages once
	task := newTestTask(t, wk, "alice", "Mow the quokkalawn", false)
	writePageNow(t, wk, "plan", "# Plan\n\nIntro.\n\n## Garden\n\nFirst [[task:"+task.ID[:8]+"]].\n\n## Other\n\nNothing.\n")
	sections := func(q string) []string {
		var out []string
		for _, d := range wk.retrieve(alice(), q, 10, "", false) {
			out = append(out, wk.resultTarget(d))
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
		data := jsonObj{}
		data.Set("title", title)
		if _, err := wk.updateTask(asUser("alice"), task.ID, data, ""); err != nil {
			t.Fatal(err)
		}
	}
	// listed: how many pages the next search reads to list its docs, for
	// both of its indexes.
	listed := func() int64 {
		before := wk.pageReads.Load()
		wk.searchDocs(alice())
		wk.chunkDocs(alice())
		return wk.pageReads.Load() - before
	}
	found("at first", "quokkalawn")

	rename("Trim the zebrahedge")
	if n := listed(); n != 1 {
		t.Errorf("after a task changed, the next search read %d pages for its docs, want the one page that refers to a task, once", n)
	}
	found("the task renamed", "zebrahedge", "quokkalawn")
	// The sections first (search_wiki asks for no page docs).
	rename("Rake the okapipath")
	before := wk.pageReads.Load()
	wk.chunkDocs(alice())
	wk.searchDocs(alice())
	if n := wk.pageReads.Load() - before; n != 1 {
		t.Errorf("after a task changed, the sections listed first, the search read %d pages for its docs, want 1", n)
	}
	found("renamed again", "okapipath", "zebrahedge", "quokkalawn")

	// Renamed while Zonewiki was down: a start takes the page's sections
	// from the index file no more than its doc.
	for _, name := range []string{"tasks-pages.idx", "tasks-sections.idx"} {
		os.Remove(wk.statePath("index", name)) // built again: the page's docs are in the files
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
	if err := wk.deleteTask(asUser("alice"), task.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := sections("tapirterrace"); len(got) != 0 {
		t.Errorf("the task deleted: its title finds %v", got)
	}
	if got := sections("first"); !slices.Contains(got, "plan#garden") {
		t.Errorf("the task deleted: the section's own word finds %v", got)
	}
}
