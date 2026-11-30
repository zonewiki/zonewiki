package main

import (
	"fmt"
	"go/ast"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// Search and retrieval (retrieval.go): what the API tests can't reach.

// A page whose file vanishes or can't be read between listing and reading is
// left out of the search, not a failed search.
func TestUnreadablePagesAreSkipped(t *testing.T) {
	testWiki(t, map[string]string{"fine": "# Fine\n\nzzqword here\n"})
	// A socket by a page's name can't be read (a link is no page at all:
	// iterPages skips it).
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(cfg.Data, "unread.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if err := os.Symlink(filepath.Join(cfg.Data, "nowhere.md"), filepath.Join(cfg.Data, "gone.md")); err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, d := range pageSearchDocs(nil) {
		slugs = append(slugs, d.Slug)
	}
	if len(slugs) != 1 || slugs[0] != "fine" {
		t.Errorf("pages searched: %q", slugs)
	}
}

func TestChunkSections(t *testing.T) {
	text := "Intro [link](http://x) text\n\n# Top\n\nOne\n\n```\n# not a heading\n```\n\n## Sub ##\n\nTwo\n\n#### Deep\n\nThree\n\n## Empty\n"
	got := chunkSections(text, maxChunkChars)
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
	testWiki(t, nil)
	docs := []*SearchDoc{
		{Slug: "plans", Tokens: fixedTokens("plans", "quokkaflute")},
		{Slug: "private/alice/diary", Tokens: fixedTokens("diary", "secretword")},
	}
	var c indexCache
	bob := &Req{user: asUser("bob")}
	if got := c.get(bob, docs); got.count() != 2 {
		t.Fatalf("without users everything is shared: %d docs", got.count())
	}
	withUsers(t, "alice", "bob")
	if got := c.get(bob, docs); got.count() != 1 || docsOf(got)[0].Slug != "plans" || got.ix.Search("secretword", 5) != nil {
		t.Errorf("after users were added bob's index holds %d docs, and finds secretword: %v", got.count(), got.ix.Search("secretword", 5))
	}
	if got := c.get(&Req{user: asUser("alice")}, docs); got.count() != 2 || len(got.ix.Search("secretword", 5)) != 1 {
		t.Errorf("alice's own page is missing from her index")
	}
	settings().Users = nil
	if got := c.get(bob, docs); got.count() != 2 {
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
	testWiki(t, nil)
	withGroups(t, map[string][]string{"all": {"dev"}}, "alice:dev", "bob", "carol:dev")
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
	keyed := func(d *SearchDoc) *SearchDoc { d.key = testKey(d); return d }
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
	queries := []string{"apple", "banana cherry", "grap", "aple", "bananna", "pech", "zzzz", "kiwi lemon lime", "nectar orange papaya"}
	viewers := map[string]*Req{"alice": {user: asUser("alice")}, "bob": {user: asUser("bob")}, "carol": {user: asUser("carol")}, "leaf": nil}
	c := &indexCache{file: file}
	rebuilds, corrected, starts := 0, 0, 0
	placesCorrected, placesFromFiles := 0, 0
	var lastBase *docIndex
	for round := 0; round < 60; round++ {
		if file != "" && round%7 == 3 { // Zonewiki starts again
			c, lastBase = &indexCache{file: file}, nil
			starts++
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
		}
		for name, rq := range viewers {
			got := c.get(rq, docs)
			var visible []*SearchDoc
			for _, d := range docs {
				if rq == nil || docVisible(rq.user, d) {
					visible = append(visible, d)
				}
			}
			want := newDocIndex(visible)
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
}

// testKey: a test doc's key, from what it is and its tokens.
func testKey(d *SearchDoc) textsearch.DocKey {
	return docKey("test", d.Slug, d.taskID(), strings.Join(d.tokens(), " "))
}

// A start finds the base in its file and doesn't build it: no doc's tokens
// are asked for, only those of a doc that changed meanwhile. A damaged file
// is built again.
func TestStartFindsTheIndexFile(t *testing.T) {
	testWiki(t, nil)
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
	search := func(c *indexCache) []*SearchDoc { return c.get(nil, docs).search("apple w3", 1000) }
	want := search(&indexCache{file: "pages.idx"})
	if asked != len(docs) {
		t.Fatalf("the first build asked for %d docs' tokens", asked)
	}
	path := statePath("index", "pages.idx")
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
	if fresh := newDocIndex(docs).search("apple w3", 1000); !slices.Equal(got, fresh) || slices.Equal(got, want) {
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
	if fresh := newDocIndex(docs).search("apple w3", 1000); !slices.Equal(got, fresh) {
		t.Errorf("after an edit: not as if built afresh")
	}

	b, _ := os.ReadFile(path)
	b[len(b)-1] ^= 1
	if err := os.WriteFile(path, b, 0o666); err != nil {
		t.Fatal(err)
	}
	asked = 0
	if got := search(&indexCache{file: "pages.idx"}); !slices.Equal(got, newDocIndex(docs).search("apple w3", 1000)) || asked != 2*len(docs) {
		t.Errorf("a damaged file: %d docs' tokens asked for (built, and the check against a fresh one)", asked)
	}
}

// Users with nothing private of their own are searched with one and the same
// index, also while it has changes: how many users there are costs nothing.
func TestUsersWithNothingPrivateShareAnIndex(t *testing.T) {
	testWiki(t, nil)
	withUsers(t, "alice", "bob", "carol")
	docs := []*SearchDoc{
		{Slug: "p1", Tokens: fixedTokens("apple")}, {Slug: "p2", Tokens: fixedTokens("pear")},
		{Slug: "private/alice/a", Tokens: fixedTokens("fig")},
	}
	var c indexCache
	c.get(&Req{user: asUser("bob")}, docs)
	docs[1] = &SearchDoc{Slug: "p2", Tokens: fixedTokens("pear", "plum")} // an edit: the base now has changes
	bob, carol, alice := c.get(&Req{user: asUser("bob")}, docs), c.get(&Req{user: asUser("carol")}, docs), c.get(&Req{user: asUser("alice")}, docs)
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
	testWiki(t, nil)
	docs := []*SearchDoc{
		{Slug: "a", Tokens: fixedTokens("apple", "spam")},
		{Slug: "b", Tokens: fixedTokens("apple")},
		{Slug: "c", Tokens: fixedTokens("apple", "spam")},
	}
	var c indexCache
	c.get(nil, docs)
	docs[1] = &SearchDoc{Slug: "b", Tokens: fixedTokens("apple", "spam")} // an edit: now it holds it
	docs[2] = &SearchDoc{Slug: "c", Tokens: fixedTokens("apple")}         // and this one doesn't
	x := c.get(nil, docs)
	var got []string
	for _, d := range bm25(x, textsearch.ParseQuery("apple -spam"), 10, nil) {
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
	testWiki(t, map[string]string{"garden": page})
	docs := pageSearchDocs(nil)
	if len(docs) != 1 {
		t.Fatalf("%d docs", len(docs))
	}
	d := docs[0]
	body, ok := d.body()
	if !ok || body != searchText("garden", page) || strings.Contains(body, "zzqtarget") {
		t.Errorf("the page's text: %v %q", ok, body)
	}
	if !slices.Contains(d.tokens(), "zzqrose") || !d.hasPhrase("red zzqrose here") {
		t.Errorf("tokens %v", d.tokens())
	}
	var tulips *SearchDoc
	for _, chunks := range perPage(&chunkDocCache, (*Req)(nil).pageStats(), pageChunks, "", nil) {
		for _, c := range chunks {
			if c.heading() == "Tulips" {
				tulips = c
			}
		}
	}
	if tulips == nil {
		t.Fatal("no Tulips section")
	}
	if body, ok := tulips.body(); !ok || body != "Yellow   Straße zzqtulip." || !strings.HasSuffix(tulips.text(), "Tulips\nYellow   Straße zzqtulip.") {
		t.Errorf("the section's text: %v %q / %q", ok, body, tulips.text())
	}
	if toks := tulips.tokens(); !slices.Contains(toks, "zzqtulip") || slices.Contains(toks, "zzqrose") {
		t.Errorf("the section's tokens: %v", toks)
	}
	// What goes into the index file: the same tokens, the text squashed.
	for _, doc := range []*SearchDoc{d, tulips} {
		toks, squashed, same := doc.indexed()
		if !slices.Equal(toks, doc.tokens()) || squashed != textsearch.Squash(doc.text()) || !same {
			t.Errorf("%s %q: indexed %q (same file %v), want %q", doc.Slug, doc.heading(), squashed, same, textsearch.Squash(doc.text()))
		}
	}

	// The file changed since the docs were made: what is read is no longer
	// what their keys say (build stores them under no key).
	docTexts = textCache{}
	later := d.Mtime.Add(time.Hour)
	if err := os.Chtimes(filepath.Join(cfg.Data, "garden.md"), later, later); err != nil {
		t.Fatal(err)
	}
	for _, doc := range []*SearchDoc{d, tulips} {
		if _, _, same := doc.indexed(); same {
			t.Errorf("%s %q: a changed file read as the same", doc.Slug, doc.heading())
		}
	}

	docTexts = textCache{} // as after the cache started over
	if err := os.Remove(filepath.Join(cfg.Data, "garden.md")); err != nil {
		t.Fatal(err)
	}
	if body, ok := d.body(); ok || body != "" {
		t.Errorf("a page gone: %v %q", ok, body)
	}
	if _, ok := tulips.body(); ok {
		t.Error("a page gone: its section still has text")
	}
}

// Phrases (phraseFirst, a quoted query's filters) checked in the index file
// (TextHas) find what the docs' own texts find in an index built in memory,
// also for a page changed since (not in the file) and after a start.
func TestPhrasesInTheFileAsInMemory(t *testing.T) {
	testWiki(t, map[string]string{
		"alpha": "# Alpha\n\nThe quick brown fox jumps.\n",
		"beta":  "# Beta\n\nA quick fox, brown and lazy.\n",
		"gamma": "# Gamma\n\nbrown quick fox\n\n## Fox notes\n\nThe   QUICK Brown fox again.\n",
		"delta": "# Delta\n\nNothing about foxes here, quick or brown.\n",
	})
	queries := []string{`"quick brown fox"`, `fox "brown and lazy"`, `fox -"quick brown"`, `quick brown`, `"the quick" fox`, `-"fox" quick`}
	same := func(label string, c *indexCache) {
		t.Helper()
		docs := pageSearchDocs(nil)
		got, want := c.get(nil, docs), newDocIndex(docs)
		if got.ix.Keys() == nil {
			t.Fatalf("%s: the index isn't from a file", label)
		}
		for _, raw := range queries {
			q := textsearch.ParseQuery(raw)
			a, b := rankedDocs(q, got, nil, 100), rankedDocs(q, want, nil, 100)
			if !slices.Equal(a, b) {
				t.Errorf("%s %s: %d hits, want %d", label, raw, len(a), len(b))
			}
		}
	}
	c := &indexCache{file: "pages.idx"}
	same("built", c)

	path := filepath.Join(cfg.Data, "delta.md")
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
	testWiki(t, map[string]string{"garden": page})
	title, body := semanticText(page, "garden")
	want := chunkSections(body, maxChunkChars)
	var docs []*SearchDoc
	for _, d := range chunkIndex(nil).all() {
		if d.Slug == "garden" {
			docs = append(docs, d)
		}
	}
	if len(docs) != len(want) || len(want) < 6 {
		t.Fatalf("%d section docs, the split has %d", len(docs), len(want))
	}
	for i, s := range want {
		d := docs[i]
		if d.heading() != s.Heading || d.path() != s.Path || d.anchor() != sectionAnchorOf(s.Heading, s.Level) ||
			d.semKey() != chunkKey(title, chunkText(s.Path, s.Body)) {
			t.Errorf("section %d: %q %q %q, want %+v", i, d.heading(), d.path(), d.anchor(), s)
		}
	}
	if d := pageSearchDocs(nil)[0]; d.heading() != "" || d.anchor() != "" || d.path() != "" {
		t.Errorf("a page doc has a section's: %q %q %q", d.heading(), d.anchor(), d.path())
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
	testWiki(t, semanticPages)
	x := testIndex(newRecorder(), nil)
	x.sync()
	old := semantic
	semantic = x
	t.Cleanup(func() { semantic = old })
	var got []string
	for _, d := range retrieve(&Req{}, "car repair", 8, "", false) {
		got = append(got, resultTarget(d))
	}
	if len(got) == 0 || got[0] != "golf#werkstatt" {
		t.Errorf("car repair: %v, want golf#werkstatt first", got)
	}
}

// restartSearch: search's caches as a start finds them, empty, but for the
// index files in .zone/index.
func restartSearch() {
	searchDocCache = pageCache[*SearchDoc]{}
	chunkDocCache = pageCache[[]*SearchDoc]{}
	searchIndexCache = indexCache{file: "pages.idx"}
	chunkIndexCache = indexCache{file: "sections.idx"}
	docTexts = textCache{}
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
	testWiki(t, pages)
	restartSearch()
	t.Cleanup(restartSearch)
	targets := func(docs []*SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, resultTarget(d))
		}
		return out
	}
	queries := []string{"apples", "pears plums", "uber", "apples 3", "tasky"}
	same := func(label string) {
		t.Helper()
		pages, chunks := searchIndex(nil), chunkIndex(nil)
		for _, q := range queries {
			for _, x := range []*docIndex{pages, chunks} {
				fresh := newDocIndex(docsOf(x))
				if a, b := targets(x.search(q, 100)), targets(fresh.search(q, 100)); !slices.Equal(a, b) {
					t.Errorf("%s %q: %v, want %v", label, q, a, b)
				}
			}
		}
	}
	same("built")
	for _, f := range []string{"pages.idx", "sections.idx"} {
		if _, err := os.Stat(statePath("index", f)); err != nil {
			t.Fatal(err)
		}
	}

	restartSearch()
	before := pageReads.Load()
	pagesIx, chunksIx := searchIndex(nil), chunkIndex(nil)
	if n := pageReads.Load() - before; n != 1 {
		t.Errorf("a start read %d pages, want 1 (the one with [[task:…]])", n)
	}
	if pagesIx.count() != len(pages) || chunksIx.count() < 3*30 {
		t.Fatalf("%d page docs, %d section docs", pagesIx.count(), chunksIx.count())
	}
	for _, d := range chunksIx.all() {
		if d.Slug == "notes/p07" && d.heading() == "Über" {
			if body, ok := d.body(); !ok || body != "Plums." || d.anchor() != "#über" || d.path() != "Page 7 › Pears › Über" && d.path() != "Pears › Über" {
				t.Errorf("a section from the file: %q %v %q %q", body, ok, d.anchor(), d.path())
			}
		}
	}
	same("a start")

	path := filepath.Join(cfg.Data, "notes", "p03.md")
	if err := os.WriteFile(path, []byte("# Page 3\n\nNow about quinces.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	restartSearch()
	before = pageReads.Load()
	searchIndex(nil)
	chunkIndex(nil)
	// tasky; p03 for its page doc and its sections; p03's tokens for each
	// index's changes.
	if n := pageReads.Load() - before; n > 5 {
		t.Errorf("a start after an edit read %d pages", n)
	}
	queries = append(queries, "quinces")
	same("a start after an edit")
}

// A doc's meta in the index file makes the doc again; one that isn't a
// doc's (a task's, cut short, another version) makes none.
func TestDocMeta(t *testing.T) {
	testWiki(t, nil)
	mtime := time.Date(2026, 11, 8, 15, 4, 5, 123456789, time.UTC)
	key := textsearch.DocKey{1, 2, 3}
	for _, d := range []*SearchDoc{
		{Slug: "notes/über", Title: "Über alles", Mtime: mtime, Tags: []string{"a", "b c"}, TaskRefs: true, file: &pageFile{}},
		{Slug: "x", Title: "", Mtime: mtime, Section: true, nth: 300, file: &pageFile{}},
	} {
		got, ok := docFromMeta(docMeta(d), key)
		if !ok || got.Slug != d.Slug || got.Title != d.Title || !got.Mtime.Equal(d.Mtime) || !slices.Equal(got.Tags, d.Tags) ||
			got.Section != d.Section || got.TaskRefs != d.TaskRefs || got.nth != d.nth || got.key != key ||
			got.file == nil || got.file.path != filepath.Join(cfg.Data, filepath.FromSlash(d.Slug)+".md") {
			t.Errorf("%q: %+v", d.Slug, got)
		}
		m := docMeta(d)
		for cut := range len(m) {
			if _, ok := docFromMeta(m[:cut], key); ok {
				t.Errorf("%q cut at %d: a doc", d.Slug, cut)
			}
		}
	}
	if docMeta(&SearchDoc{Task: &Task{ID: "t"}}) != nil {
		t.Error("a task has a meta")
	}
	if _, ok := docFromMeta([]byte{metaVersion + 1, 0, 0, 0, 0}, key); ok {
		t.Error("another version's meta made a doc")
	}
}

// A rebuild with its base in a file merges from it: only the docs changed
// since are asked for their tokens, and it answers as one built anew.
func TestRebuildReadsOnlyChanges(t *testing.T) {
	testWiki(t, nil)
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
	c.get(nil, docs)
	first := sharedIn(c).base
	for i := 0; i < 40; i++ { // past maxChanges: built again
		docs[i*2] = doc(fmt.Sprintf("p%d", i*2), "apple", "pear", fmt.Sprintf("w%d", i%5))
	}
	asked = 0
	got := c.get(nil, docs).search("apple pear w3", 1000)
	if sharedIn(c).base == first {
		t.Fatal("not built again")
	}
	if asked != 40 {
		t.Errorf("the rebuild asked %d docs for their tokens, want the 40 changed", asked)
	}
	if fresh := newDocIndex(docs).search("apple pear w3", 1000); !slices.Equal(got, fresh) {
		t.Error("not as if built afresh")
	}
}

// A change in a group's folder is a change to the group's index, as one to
// a shared page is to the shared one: the next member's search asks only the
// changed page for its tokens, and finds what an index built anew would.
// Past maxChanges the group's index is built again, and no one else's.
func TestAnEditInAGroupReadsOnlyThatPage(t *testing.T) {
	for _, file := range []string{"", "pages.idx"} {
		testWiki(t, nil)
		withGroups(t, nil, "alice:dev", "bob")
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
		c.get(alice, docs)
		dev := c.places[docPlace{place: place{ofGroup, "dev"}}]
		shared, group := sharedIn(c).base, dev.base
		if asked != len(docs) || group == nil {
			t.Fatalf("%q: the first search asked %d docs for their tokens, want each of the %d once", file, asked, len(docs))
		}
		fresh := func() []*SearchDoc { return newDocIndex(docs).search("apple pear w3 plum", 1000) }

		asked = 0
		docs[7] = doc("groups/dev/g3", "apple", "plum", "w3")
		docs = slices.Delete(docs, 21, 22) // groups/dev/g10 is deleted
		docs = slices.Insert(docs, 40, doc("groups/dev/new", "plum", "plum"))
		got := c.get(alice, docs).search("apple pear w3 plum", 1000)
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
		if bob := c.get(&Req{user: asUser("bob")}, docs); bob != sharedIn(c).base || asked != 0 {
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
		got = c.get(alice, docs).search("apple pear w3 plum", 1000)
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
	testWiki(t, nil)
	withGroups(t, nil, "alice:dev", "bob", "carol:dev")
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
	sharedFile, pagesFile, tasksFile := statePath("index", "pages.idx"), statePath("index", "groups", "dev", "pages.idx"), statePath("index", "groups", "dev", "tasks-pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }

	// Who is not in the group makes no file of it.
	c := &indexCache{file: "pages.idx"}
	c.get(bob, docs)
	if !exists(sharedFile) || exists(pagesFile) || exists(tasksFile) {
		t.Fatalf("after bob's search: the shared file %v, the group's %v and %v", exists(sharedFile), exists(pagesFile), exists(tasksFile))
	}
	want := c.get(alice, docs).search("apple ocelotharp devtask w3", 1000)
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
		switch p := placeOfDoc(d); {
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
	entries, _ := os.ReadDir(statePath("index", "groups"))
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
	if got := c.get(alice, docs).search("apple ocelotharp devtask w3", 1000); !slices.Equal(got, want) || asked != 2 {
		t.Errorf("a start: %d docs' tokens asked for (want alice's own 2), the same hits: %v", asked, slices.Equal(got, want))
	}
	asked = 0
	if got := c.get(carol, docs).search("ocelotharp", 1000); len(got) != 20 || asked != 0 {
		t.Errorf("carol after alice: %d of the group's 20 pages, %d docs' tokens asked for", len(got), asked)
	}
	if got := c.get(bob, docs).search("ocelotharp ocelothar devtask", 1000); len(got) != 0 {
		t.Errorf("bob finds %d of the group's docs", len(got))
	}

	// A page edited while Zonewiki was down is the one change to the
	// group's index a start finds.
	docs[3] = doc("groups/dev/g1", nil, "apple", "ocelotharp", "plum")
	asked = 0
	c = &indexCache{file: "pages.idx"}
	got := c.get(alice, docs).search("plum ocelotharp", 1000)
	if dev := c.places[docPlace{place: place{ofGroup, "dev"}}]; asked != 3 || len(dev.dead) != 1 || len(dev.delta) != 1 || got[0] != docs[3] {
		t.Errorf("a start after an edit in the group: %d docs' tokens asked for (want alice's own 2 and the page), %d dead, %d new", asked, len(dev.dead), len(dev.delta))
	}

	// The group's tasks are gone: their file goes, the pages' stays; then
	// the pages too, and the folder with them.
	noTasks := slices.DeleteFunc(slices.Clone(docs), func(d *SearchDoc) bool { return d.taskID() == "t1" })
	c.get(alice, noTasks)
	if exists(tasksFile) || !exists(pagesFile) {
		t.Errorf("the group's tasks gone: their file is there %v, the pages' %v", exists(tasksFile), exists(pagesFile))
	}
	none := slices.DeleteFunc(slices.Clone(noTasks), func(d *SearchDoc) bool { return strings.HasPrefix(d.Slug, "groups/") })
	c.get(alice, none)
	if exists(pagesFile) || exists(filepath.Dir(pagesFile)) {
		t.Errorf("the group's pages gone: their file is there %v, its folder %v", exists(pagesFile), exists(filepath.Dir(pagesFile)))
	}

	// Files left by a group that went while Zonewiki was down go at the
	// start's first search; another index's files there are left alone.
	c.get(alice, docs)
	other := statePath("index", "groups", "dev", "sections.idx")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	(&indexCache{file: "pages.idx"}).get(bob, none)
	if exists(pagesFile) || exists(tasksFile) || !exists(other) {
		t.Errorf("a start without the group: its files are there %v %v, another index's %v", exists(pagesFile), exists(tasksFile), exists(other))
	}

	// A wiki only read (zonewiki eval) writes and removes none.
	(&indexCache{file: "pages.idx"}).get(alice, docs)
	writeIndexFiles = false
	defer func() { writeIndexFiles = true }()
	(&indexCache{file: "pages.idx"}).get(alice, none)
	if !exists(pagesFile) {
		t.Error("a wiki only read: the group's file was removed")
	}
}

// A group's pages are in no index but its members' (docs/spec/search.md,
// Who searches what): to anyone else the search is, to the last number, that of a
// wiki without the folder, so neither a ranking nor a typo's suggestion
// tells that a word is in there.
func TestAGroupsPagesAreInItsMembersIndexAlone(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, map[string][]string{"product": {"dev"}}, "alice:dev", "bob", "carol:dev")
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
	bob, alice, carol := c.get(&Req{user: asUser("bob")}, docs), c.get(&Req{user: asUser("alice")}, docs), c.get(&Req{user: asUser("carol")}, docs)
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
	without := newDocIndex(shared)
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
	if all := c.get(nil, docs); all.count() != len(docs) {
		t.Errorf("Zonewiki's own index has %d docs", all.count())
	}
}

// A group's tasks are a place too, as its pages are: they are in its
// members' index alone, and a member who leaves the group no longer has
// them, though no task changed.
func TestAGroupsTasksAreInItsMembersIndexAlone(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, nil, "alice:hiring", "bob", "carol:hiring")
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
	bob, alice := c.get(&Req{user: asUser("bob")}, docs), c.get(&Req{user: asUser("alice")}, docs)
	if !slices.Equal(docsOf(bob), shared) {
		t.Fatalf("bob's index has %d docs, want the %d shared ones", bob.count(), len(shared))
	}
	if alice.count() != 5 || !slices.Equal(docsOf(alice), docsOf(c.get(&Req{user: asUser("carol")}, docs))) {
		t.Errorf("alice's index has %d docs, want the shared ones and the group's two", alice.count())
	}
	without := newDocIndex(shared)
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
	withGroups(t, nil, "alice:hiring", "bob", "carol")
	if carol := c.get(&Req{user: asUser("carol")}, docs); carol.count() != 3 {
		t.Errorf("carol out of the group: her index has %d docs", carol.count())
	}
}

// A search asks about each task owner once (docHider) and leaves out what
// hiddenDoc does, for each user: a group's tasks to who is none of it,
// another's private task and pages; and the next search sees a change of
// the group.
func TestASearchHidesWhatHiddenDocDoes(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, nil, "alice:hiring", "bob", "carol:hiring")
	task := func(id string, owner Owner, list string) *SearchDoc {
		return &SearchDoc{Slug: "task:" + id, Task: &Task{ID: id, Owner: owner, List: list}}
	}
	docs := []*SearchDoc{
		task("t1", "", ""), task("t2", "", "team"), task("h1", "@hiring", "hiring"), task("t3", "", "team"),
		task("h2", "@hiring", "hiring"), task("a1", "alice", ""), task("b1", "bob", "mine"),
		{Slug: "p1"}, {Slug: "private/alice/notes"}, {Slug: "groups/hiring/plan"},
	}
	for _, rq := range []*Req{nil, {user: asUser("alice")}, {user: asUser("bob")}, {user: asUser("carol")}, {user: asUser(visitor)}} {
		hidden := docHider(rq)
		for _, d := range docs {
			if got, want := hidden(d), hiddenDoc(rq, d); got != want {
				t.Errorf("%v: %s hidden %v, hiddenDoc says %v", rq, d.Slug, got, want)
			}
		}
	}
	if hidden := docHider(&Req{user: asUser("bob")}); !hidden(docs[2]) || hidden(docs[1]) {
		t.Errorf("bob sees the group's task, or not the team's")
	}
	withGroups(t, nil, "alice:hiring", "bob", "carol")
	if hidden := docHider(&Req{user: asUser("carol")}); !hidden(docs[2]) {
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
	testWiki(t, nil)
	users := []string{"outsider"}
	for i := 0; i < 20; i++ {
		users = append(users, fmt.Sprintf("m%d:dev", i))
	}
	withGroups(t, nil, users...)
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
	c.get(&Req{user: asUser("outsider")}, docs)
	base := time.Since(start)
	start = time.Now()
	first := c.get(&Req{user: asUser("m0")}, docs)
	view := time.Since(start)
	start = time.Now()
	for i := 1; i < 20; i++ {
		c.get(&Req{user: asUser(fmt.Sprintf("m%d", i))}, docs)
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

// sharedIn: the shared place's docs in c with their index, as the cache has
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
// connection given less too; a search for someone it didn't take reads
// nothing of it: no doc's tokens, no file, and to the last number the
// ranking of a wiki without the shared pages.
func TestTheSharedIndexIsChosenByItsPlace(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, nil, "alice:dev", "bob", "carol:dev")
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
	sharedFile := statePath("index", "pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	same := func(who string, got *docIndex, visible []*SearchDoc) {
		t.Helper()
		if !slices.Equal(docsOf(got), visible) {
			t.Errorf("%s: the index is over %d docs, want the %d of the places that take them", who, got.count(), len(visible))
		}
		want := newDocIndex(visible)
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
	got := c.view(docs, func(p docPlace) bool { return !p.shared() && p.sees(member) })
	var groups []*SearchDoc
	for _, d := range docs {
		if p := placeOfDoc(d); !p.shared() && p.sees(member) {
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
		if placeOfDoc(d).shared() && asked[d.Slug+"/"+d.taskID()] != 0 {
			t.Errorf("without the shared place: %s was asked for its tokens", d.Slug)
		}
	}
	if sharedIn(c).base != nil || exists(sharedFile) {
		t.Errorf("without the shared place: its index was made (%v), its file is there (%v)", sharedIn(c).base != nil, exists(sharedFile))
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
			if p := placeOfDoc(d); p.seenBy(rq.user) {
				visible = append(visible, d)
				if p.shared() {
					shared++
				}
			}
		}
		if shared != 4 {
			t.Errorf("%s: the shared place takes them for %d of its 4 docs", who, shared)
		}
		same(who, c.get(rq, docs), visible)
	}
	if sharedIn(c).base == nil || !exists(sharedFile) {
		t.Errorf("the shared place's index was made (%v), its file is there (%v)", sharedIn(c).base != nil, exists(sharedFile))
	}
	// A visitor sees no task: the shared one is in the index they search,
	// and left out of what they are shown.
	if !slices.Contains(docsOf(c.get(visitorRq, docs)), sharedTask) || !hiddenDoc(visitorRq, sharedTask) {
		t.Error("a visitor's index has the shared place's task, which their results leave out")
	}
}

// Search names the shared place where a place's docs differ by what the
// place is, and nowhere else: no index, key or file is everyone's but by
// the mechanism every place's are (placeOfDoc, indexCache.view, placePath).
// The list only gets shorter.
func TestSearchKeepsNoIndexForEveryoneApart(t *testing.T) {
	today := map[string]int{
		"retrieval.go placeOfDoc":            1, // its tasks are in one index with its pages, as its file has them
		"retrieval.go sharedDocs":            1, // the shared place's docs, by their place
		"retrieval.go indexCache.placePath":  1, // its file is in the index folder itself, a group's in a folder there
		"retrieval.go indexCache.startFiles": 1, // its file is one a start opens
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "everyone", "sharedDocs") || s.of(n, "place", "shared")
	})
	for where := range found {
		if !strings.HasPrefix(where, "retrieval.go ") && !strings.HasPrefix(where, "embed.go ") {
			delete(found, where)
		}
	}
	holdTo(t, []string{"placeOfDoc, sharedDocs, indexCache.placePath and startFiles (retrieval.go)"}, found, today, "the shared place (everyone(), place.shared, sharedDocs) in search's code",
		"The shared place's docs are one place's among the others: ask the doc's place (placeOfDoc) and the place who sees it (place.sees), "+
			"and keep its index as every place's is kept, not in a field, key or file of its own.")
}

// Which indexes a search reads, for every kind of asker there is and every
// kind of place a doc can be in: the shared place's for everyone who asks,
// and another place's for who may see its docs (docVisible), which is what
// search read when the shared index was every search's base. A place that
// says a visitor is in it (a folder under the visitor's name, were there
// one) still gives its tasks to no visitor.
func TestEveryAskerReadsTheIndexesOfTheirPlaces(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, map[string][]string{"product": {"dev"}}, "alice:dev,ops", "bob", "carol:dev", "vera:dev", "dana")
	settings().Users["vera"].Role, settings().Users["dana"].Role = roleViewer, roleAdmin
	defer func(was string) { cfg.Public = was }(cfg.Public)
	n := 0
	page := func(slug string) *SearchDoc {
		n++
		return &SearchDoc{Slug: slug, Tokens: fixedTokens("apple", fmt.Sprintf("w%d", n))}
	}
	task := func(owner Owner) *SearchDoc {
		n++
		return &SearchDoc{Slug: taskfiles.DirName, Task: &Task{ID: fmt.Sprintf("t%d", n), Owner: owner}, Tokens: fixedTokens("apple", fmt.Sprintf("w%d", n))}
	}
	docs := []*SearchDoc{
		page("p1"), page("notes/p2"), task(taskmodel.SharedOwner),
		page(userFolder("alice") + "/a"), task(taskmodel.UserOwner("alice")),
		page(userFolder("bob") + "/b"), task(taskmodel.UserOwner("bob")),
		page(groupFolder("dev") + "/d"), task(taskmodel.GroupOwner("dev")),
		page(groupFolder("ops") + "/o"), task(taskmodel.GroupOwner("ops")),
		page(groupFolder("product") + "/p"), task(taskmodel.GroupOwner("product")),
		page(groupFolder("nobody") + "/n"), task(taskmodel.GroupOwner("nobody")),
		page(userFolder("ghost") + "/g"), task(taskmodel.UserOwner("ghost")),
		page(usersFolder() + "/x"), page(groupsFolder() + "/y"),
		page(userFolder(visitor) + "/v"), task(taskmodel.UserOwner(visitor)),
		page(taskFilesDir + "/t1/note"), // a task's files: no doc is there, and were one, it is as its path says
	}
	label := func(d *SearchDoc) string { return d.Slug + "/" + d.taskID() }
	askers := map[string]asker{
		"a user in no group":                    asUser("bob"),
		"a member of two groups":                asUser("alice"),
		"a member of one":                       asUser("carol"),
		"an admin in no group":                  asUser("dana"),
		"a viewer":                              asUser("vera"),
		"a visitor":                             asUser(visitor),
		"no one":                                {},
		"someone who is no user":                asUser("mallory"),
		"a connection without the private":      {Name: "alice", NoPrivate: true},
		"a connection with one group":           asUser("alice").WithGroups([]string{"dev"}),
		"a connection with one group, no more":  asker{Name: "alice", NoPrivate: true}.WithGroups([]string{"ops"}),
		"a connection with a group not theirs":  asUser("carol").WithGroups([]string{"ops"}),
		"a connection with no group":            asUser("alice").WithGroups(nil),
		"a connection that only reads":          {Name: "alice", ReadOnly: true},
		"a viewer's connection, with one group": asUser("vera").WithGroups([]string{"dev"}),
	}
	read := 0
	for _, public := range []string{"", publicView, publicEdit} {
		cfg.Public = public
		var c indexCache
		for who, user := range askers {
			var want []*SearchDoc
			for _, d := range docs {
				if placeOfDoc(d).shared() || docVisible(user, d) {
					want = append(want, d)
				}
			}
			got := docsOf(c.get(&Req{user: user}, docs))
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
		if all := c.get(nil, docs); !slices.Equal(docsOf(all), docs) {
			t.Errorf("public %q: Zonewiki itself reads %d of the %d docs", public, all.count(), len(docs))
		}
	}
	// The visitor's own name's tasks are a place's that takes the visitor,
	// and the cases above have a member's, a user's own and no one's read.
	if at := placeOfDoc(docs[len(docs)-2]); !at.sees(asUser(visitor)) || at.seenBy(asUser(visitor)) || read < 3*len(askers)*3 {
		t.Errorf("the test should ask a place that takes a visitor for its tasks (it sees %v, reads %v), and read some docs (%d)", at.sees(asUser(visitor)), at.seenBy(asUser(visitor)), read)
	}
}

// A wiki whose shared place has no doc (every page and task is a user's or
// a group's) has no index of it, and no file: a search finds what an index
// over what its asker sees finds, whether the shared docs were never
// there, went, came back, or a start found their file or none.
func TestTheSharedPlaceWithoutDocsHasNoIndex(t *testing.T) {
	testWiki(t, nil)
	withGroups(t, nil, "alice:dev", "bob")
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
	sharedFile := statePath("index", "pages.idx")
	exists := func() bool { _, err := os.Stat(sharedFile); return err == nil }
	same := func(step string, c *indexCache, docs []*SearchDoc, file bool) {
		t.Helper()
		for who, rq := range map[string]*Req{"alice": alice, "bob": bob} {
			var visible []*SearchDoc
			for _, d := range docs {
				if docVisible(rq.user, d) {
					visible = append(visible, d)
				}
			}
			got, want := c.get(rq, docs), newDocIndex(visible)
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
}
