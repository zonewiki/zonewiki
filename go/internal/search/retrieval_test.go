package search_test

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/search"
	"zonewiki/internal/semantic"
	sharedpkg "zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

// A request that ended before its pages were listed (a type-ahead's
// search the next keystroke aborted) leaves the pages' docs and sections
// kept for every request as they were: the next search reads no page
// again, and finds what it found (review B4.3a1 M1).
func TestSearchKeepsItsPagesPastAnEndedRequest(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/a": "# A\n\nzzqword here\n", "main/b": "# B\n\nzzqword too\n"})
	alice := access.AsUser("alice")
	wk.SearchIndex(&sharedpkg.Req{User: alice})
	wk.ChunkIndex(&sharedpkg.Req{User: alice})
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	wk.SearchIndex(&sharedpkg.Req{User: alice, Ctx: ended})
	wk.ChunkIndex(&sharedpkg.Req{User: alice, Ctx: ended})
	before := wk.PageReads.Load()
	if n := len(wk.SearchIndex(&sharedpkg.Req{User: alice}).Search("zzqword", 10)); n != 2 {
		t.Errorf("pages found after an ended request: %d, want 2", n)
	}
	wk.ChunkIndex(&sharedpkg.Req{User: alice})
	if n := wk.PageReads.Load() - before; n != 0 {
		t.Errorf("pages read again after an ended request: %d", n)
	}
}

// A page whose file vanishes or can't be read between listing and reading is
// left out of the search, not a failed search.
func TestUnreadablePagesAreSkipped(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/fine": "# Fine\n\nzzqword here\n"})
	// A socket by a page's name can't be read (a link is no page at all:
	// IterPages skips it). The main space's folder made where the store
	// keeps none (SQLite).
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "main"), 0o777); err != nil {
		t.Fatal(err)
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(wk.Cfg.Data, "main/unread.md"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	l.Close()
	if err := os.Symlink(filepath.Join(wk.Cfg.Data, "main/nowhere.md"), filepath.Join(wk.Cfg.Data, "main/gone.md")); err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, d := range wk.PageSearchDocs(nil) {
		slugs = append(slugs, d.Slug)
	}
	if len(slugs) != 1 || slugs[0] != "main/fine" {
		t.Errorf("pages searched: %q", slugs)
	}
}

func TestChunkSections(t *testing.T) {
	t.Parallel()
	text := "Intro [link](http://x) text\n\n# Top\n\nOne\n\n```\n# not a heading\n```\n\n## Sub ##\n\nTwo\n\n#### Deep\n\nThree\n\n## Empty\n"
	got := semantic.ChunkSections(text, semantic.MaxChunkChars)
	want := []semantic.ChunkSection{
		{Heading: "", Body: "Intro [link] text", Level: 0, Path: ""},
		{Heading: "Top", Body: "One\n\n```\n# not a heading\n```", Level: 1, Path: "Top"},
		{Heading: "Sub", Body: "Two", Level: 2, Path: "Top › Sub"},
		{Heading: "Deep", Body: "Three", Level: 4, Path: "Top › Sub › Deep"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if a := search.SectionAnchorOf("Deep", 4); a != "" {
		t.Errorf("an h4 has no anchor: %q", a)
	}
}

// Adding users changes which documents are private without a document
// changing: the cache must not keep the split it made before. Before
// naming, what is in spaces/ is no one's: no user's folder is there yet,
// so alice's own diary comes into her index only with her account.
func TestIndexCacheFollowsTheUsers(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	docs := []*search.SearchDoc{
		{Slug: "main/plans", Tokens: fixedTokens("plans", "quokkaflute")},
		{Slug: layouttest.Own("alice", "diary"), Tokens: fixedTokens("diary", "secretword")},
	}
	var c search.IndexCache
	alice, bob := &sharedpkg.Req{User: access.AsUser("alice")}, &sharedpkg.Req{User: access.AsUser("bob")}
	if got := c.Get(wk.Search, alice, docs); got.Count() != 1 || searchDocsOf(got)[0].Slug != "main/plans" || got.Ix.Search("secretword", 5) != nil {
		t.Fatalf("not named yet, alice's index holds %d docs: ~/alice/home/ read as hers before she is a user", got.Count())
	}
	searchWithUsers(t, wk, "alice", "bob")
	if got := c.Get(wk.Search, bob, docs); got.Count() != 1 || searchDocsOf(got)[0].Slug != "main/plans" || got.Ix.Search("secretword", 5) != nil {
		t.Errorf("after users were added bob's index holds %d docs, and finds secretword: %v", got.Count(), got.Ix.Search("secretword", 5))
	}
	if got := c.Get(wk.Search, alice, docs); got.Count() != 2 || len(got.Ix.Search("secretword", 5)) != 1 {
		t.Errorf("after users were added alice's index is the one cached before them: %d docs, without her diary", got.Count())
	}
	wk.Settings().Users = nil
	if got := c.Get(wk.Search, alice, docs); got.Count() != 1 || got.Ix.Search("secretword", 5) != nil {
		t.Errorf("after the users were removed alice's index is the one cached with them: %d docs, with her diary", got.Count())
	}
}

// Edits, deletions and new pages and tasks, round after round: every
// viewer's index answers as one built afresh over what they may see, in the
// same order, whether the cache kept its base and corrected it or built it
// again. With the base in a file, Zonewiki starts again now and then, and finds
// it there.
func TestIndexCacheStaysAsIfBuiltAfresh(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"", "test.idx"} {
		t.Run("file "+file, func(t *testing.T) { indexCacheStaysAsIfBuiltAfresh(t, file) })
	}
}

func indexCacheStaysAsIfBuiltAfresh(t *testing.T, file string) {
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, map[string][]string{"all": {"dev"}}, "alice:dev", "bob", "carol:dev")
	r := rand.New(rand.NewSource(5))
	words := strings.Fields("apple apples applet banana bananas cherry cherries date fig grape grapes kiwi lemon lime mango melon nectar orange papaya peach pear plum quince raisin")
	tokens := func() []string {
		out := make([]string, 3+r.Intn(25))
		for i := range out {
			out[i] = words[r.Intn(len(words))]
		}
		return out
	}
	serial, record := 0, searchRecordMaker(t)
	newDoc := func() *search.SearchDoc {
		serial++
		switch r.Intn(8) {
		case 6: // a group's page, a group's that includes it, a group's nobody is in, no one's
			folder := []string{layouttest.Space("dev"), layouttest.Space("all"), layouttest.Space("empty"), layouttest.Own("nobody")}[r.Intn(4)]
			return &search.SearchDoc{Slug: fmt.Sprintf("%s/g%d", folder, serial), Tokens: fixedTokens(tokens()...)}
		case 0:
			return &search.SearchDoc{Slug: fmt.Sprintf("~/alice/home/a%d", serial), Tokens: fixedTokens(tokens()...)}
		case 1:
			return &search.SearchDoc{Slug: fmt.Sprintf("~/bob/home/b%d", serial), Tokens: fixedTokens(tokens()...)}
		case 2:
			owner := []access.Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.UserOwner("bob")}[r.Intn(3)]
			return &search.SearchDoc{Slug: taskfiles.DirName, Tk: record(fmt.Sprintf("t%d", serial), owner, ""), Tokens: fixedTokens(tokens()...)}
		}
		return &search.SearchDoc{Slug: fmt.Sprintf("main/p%d", serial), Tokens: fixedTokens(tokens()...)}
	}
	label := func(d *search.SearchDoc) string { return d.Slug + "/" + d.TaskID() }
	keyed := func(d *search.SearchDoc) *search.SearchDoc { d.Key = testKey(wk, d); return d }
	edited := func(d *search.SearchDoc) *search.SearchDoc { // the doc as a changed file would give it: new
		return keyed(&search.SearchDoc{Slug: d.Slug, Tk: d.Tk, Tokens: fixedTokens(tokens()...)})
	}
	var docs []*search.SearchDoc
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
		docs = append(docs, keyed(&search.SearchDoc{Slug: taskfiles.DirName, Tk: record(fmt.Sprintf("t%d", serial), taskmodel.SharedOwner(), ""), Tokens: taskTokens()}))
	}
	queries := []string{"apple", "banana cherry", "grap", "aple", "bananna", "pech", "zzzz", "kiwi lemon lime", "nectar orange papaya"}
	viewers := map[string]*sharedpkg.Req{"alice": {User: access.AsUser("alice")}, "bob": {User: access.AsUser("bob")}, "carol": {User: access.AsUser("carol")}, "leaf": nil}
	c := &search.IndexCache{File: file}
	rebuilds, corrected, starts := 0, 0, 0
	placesCorrected, placesFromFiles := 0, 0
	var lastBase *search.DocIndex
	tasksRebuilds, tasksCorrected, tasksFromFiles := 0, 0, 0
	var lastTasksBase *search.DocIndex
	for round := 0; round < 60; round++ {
		if file != "" && round%7 == 3 { // Zonewiki starts again
			c, lastBase = &search.IndexCache{File: file}, nil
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
					if d.IsTask() && d.Task().Owner.Shared() {
						docs[i] = keyed(&search.SearchDoc{Slug: d.Slug, Tk: d.Tk, Tokens: taskTokens()})
					}
				}
			}
		}
		for name, rq := range viewers {
			got := c.Get(wk.Search, rq, docs)
			var visible []*search.SearchDoc
			for _, d := range docs {
				if rq == nil || wk.DocVisible(rq.User, d) {
					visible = append(visible, d)
				}
			}
			want := wk.NewDocIndex(visible)
			for _, q := range queries {
				for _, limit := range []int{4, 1000} {
					a, b := got.Search(q, limit), want.Search(q, limit)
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
			if !slices.Equal(searchDocsOf(got), visible) {
				t.Fatalf("round %d %s: the docs differ from what the viewer may see", round, name)
			}
			if got.Count() != len(visible) {
				t.Fatalf("round %d %s: counts %d docs, has %d", round, name, got.Count(), len(visible))
			}
			for id, d := range got.All() {
				if got.Doc(id) != d {
					t.Fatalf("round %d %s: %s has another's number in the index", round, name, label(d))
				}
			}
		}
		if searchSharedIn(c).Base != lastBase && lastBase != nil {
			rebuilds++
		} else if len(searchSharedIn(c).Dead)+len(searchSharedIn(c).Delta) > 0 {
			corrected++
		}
		lastBase = searchSharedIn(c).Base
		// The shared place's tasks have an index of their own beside its
		// pages', kept in every way too.
		if tasks := c.Places[sharedTaskDocs]; tasks != nil && tasks.Base != nil {
			if tasks.Base != lastTasksBase && lastTasksBase != nil {
				tasksRebuilds++
			} else if len(tasks.Dead)+len(tasks.Delta) > 0 {
				tasksCorrected++
			}
			if tasks.Base.Ix.Keys() != nil {
				tasksFromFiles++
			}
			lastTasksBase = tasks.Base
		}
		for at, p := range c.Places {
			if at == searchSharedDocs {
				continue // counted above; these are the places beside it
			}
			if p.Base != nil && len(p.Dead)+len(p.Delta) > 0 {
				placesCorrected++
			}
			if p.Base != nil && p.Base.Ix.Keys() != nil {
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
func testKey(wk *searchWiki, d *search.SearchDoc) textsearch.DocKey {
	return search.DocKey("test", d.Slug, d.TaskID(), strings.Join(d.IndexTokens(wk.Search), " "))
}

// A start finds the base in its file and doesn't build it: no doc's tokens
// are asked for, only those of a doc that changed meanwhile. A damaged file
// is built again.
func TestStartFindsTheIndexFile(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	asked := 0
	doc := func(slug string, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
		d.Key = search.DocKey("test", slug, strings.Join(words, " "))
		return d
	}
	var docs []*search.SearchDoc
	for i := range 100 {
		docs = append(docs, doc(fmt.Sprintf("main/p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
	}
	searchIn := func(c *search.IndexCache) []*search.SearchDoc {
		return c.Get(wk.Search, nil, docs).Search("apple w3", 1000)
	}
	want := searchIn(&search.IndexCache{File: "pages.idx"})
	if asked != len(docs) {
		t.Fatalf("the first build asked for %d docs' tokens", asked)
	}
	path := wk.StatePath("index", "pages.idx")
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}

	asked = 0
	if got := searchIn(&search.IndexCache{File: "pages.idx"}); !slices.Equal(got, want) || asked != 0 {
		t.Errorf("a start: %d docs' tokens asked for, the same hits: %v", asked, slices.Equal(got, want))
	}

	// Docs in another order than the file's, nothing else changed (a task
	// moved in its list): the file is used still, and equal scores go by the
	// order now.
	inOrder := slices.Clone(docs)
	p3 := docs[3] // has "w3": tied with p10, p17 …
	docs = append(slices.Delete(docs, 3, 4), p3)
	asked = 0
	rc := &search.IndexCache{File: "pages.idx"}
	got := searchIn(rc)
	if !searchSharedIn(rc).Reordered || asked != 0 {
		t.Errorf("a start, the docs reordered: reordered %v, %d docs' tokens asked for", searchSharedIn(rc).Reordered, asked)
	}
	if fresh := wk.NewDocIndex(docs).Search("apple w3", 1000); !slices.Equal(got, fresh) || slices.Equal(got, want) {
		t.Errorf("reordered: not as if built afresh")
	}
	docs = inOrder

	docs[5] = doc("main/p5", "apple", "w3", "w3") // changed while Zonewiki was down
	asked = 0
	c := &search.IndexCache{File: "pages.idx"}
	got = searchIn(c)
	if asked != 1 || len(searchSharedIn(c).Dead) != 1 || len(searchSharedIn(c).Delta) != 1 {
		t.Errorf("a start after an edit: %d docs' tokens asked for, %d dead, %d new", asked, len(searchSharedIn(c).Dead), len(searchSharedIn(c).Delta))
	}
	if fresh := wk.NewDocIndex(docs).Search("apple w3", 1000); !slices.Equal(got, fresh) {
		t.Errorf("after an edit: not as if built afresh")
	}

	b, _ := os.ReadFile(path)
	b[len(b)-1] ^= 1
	if err := os.WriteFile(path, b, 0o666); err != nil {
		t.Fatal(err)
	}
	asked = 0
	if got := searchIn(&search.IndexCache{File: "pages.idx"}); !slices.Equal(got, wk.NewDocIndex(docs).Search("apple w3", 1000)) || asked != 2*len(docs) {
		t.Errorf("a damaged file: %d docs' tokens asked for (built, and the check against a fresh one)", asked)
	}
}

// Users with nothing private of their own are searched with one and the same
// index, also while it has changes: how many users there are costs nothing.
func TestUsersWithNothingPrivateShareAnIndex(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithUsers(t, wk, "alice", "bob", "carol")
	docs := []*search.SearchDoc{
		{Slug: "main/p1", Tokens: fixedTokens("apple")}, {Slug: "main/p2", Tokens: fixedTokens("pear")},
		{Slug: layouttest.Own("alice", "a"), Tokens: fixedTokens("fig")},
	}
	var c search.IndexCache
	c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("bob")}, docs)
	docs[1] = &search.SearchDoc{Slug: "main/p2", Tokens: fixedTokens("pear", "plum")} // an edit: the base now has changes
	bob, carol, alice := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("bob")}, docs), c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("carol")}, docs), c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("alice")}, docs)
	if len(searchSharedIn(&c).Dead)+len(searchSharedIn(&c).Delta) == 0 {
		t.Fatal("the base should have changes")
	}
	if !slices.Equal(searchDocsOf(bob), searchDocsOf(carol)) || len(c.Places) != 2 {
		t.Errorf("bob and carol have nothing private: the same docs, and one place beside the shared one (%d)", len(c.Places))
	}
	if alice.Count() != 3 || bob.Count() != 2 {
		t.Errorf("alice has a private page: her index has %d docs, bob's %d", alice.Count(), bob.Count())
	}
}

// fixedTokens: a doc's tokens, as the doc asks for them.
func fixedTokens(w ...string) func() []string { return func() []string { return w } }

// A -word goes by the index, so it has to see what the tokens would have: the
// title and the slug, and a page edited since the index was built.
func TestExcludedWordsComeFromTheIndex(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	docs := []*search.SearchDoc{
		{Slug: "main/a", Tokens: fixedTokens("apple", "spam")},
		{Slug: "main/b", Tokens: fixedTokens("apple")},
		{Slug: "main/c", Tokens: fixedTokens("apple", "spam")},
	}
	var c search.IndexCache
	c.Get(wk.Search, nil, docs)
	docs[1] = &search.SearchDoc{Slug: "main/b", Tokens: fixedTokens("apple", "spam")} // an edit: now it holds it
	docs[2] = &search.SearchDoc{Slug: "main/c", Tokens: fixedTokens("apple")}         // and this one doesn't
	x := c.Get(wk.Search, nil, docs)
	var got []string
	for _, d := range wk.Bm25(x, textsearch.ParseQuery("apple -spam"), 10, nil) {
		got = append(got, d.Slug)
	}
	if !slices.Equal(got, []string{"main/c"}) {
		t.Errorf("found %v, want only c", got)
	}
}

// Page and section docs keep no text: they read it from their file again,
// their tokens too, and a page gone since gives none.
func TestDocsReadTheirTextAgain(t *testing.T) {
	t.Parallel()
	page := "# Gärten  ÜBER\n\nIntro with a [link](http://example.com/zzqtarget).\n\n## Roses\n\nRed zzqrose here.\n\n## Tulips\n\nYellow   Straße zzqtulip.\n"
	wk := testSearch(t, map[string]string{"main/garden": page})
	docs := wk.PageSearchDocs(nil)
	if len(docs) != 1 {
		t.Fatalf("%d docs", len(docs))
	}
	d := docs[0]
	body, ok := d.Body(wk.Search)
	if !ok || body != wk.SearchText("main/garden", page) || strings.Contains(body, "zzqtarget") {
		t.Errorf("the page's text: %v %q", ok, body)
	}
	if !slices.Contains(d.IndexTokens(wk.Search), "zzqrose") || !d.HasPhrase(wk.Search, "red zzqrose here") {
		t.Errorf("tokens %v", d.IndexTokens(wk.Search))
	}
	var tulips *search.SearchDoc
	stats, err := (*sharedpkg.Req)(nil).ListedStats(wk.Content.Shared)
	if err != nil {
		t.Fatal(err)
	}
	for _, chunks := range search.PerPage(wk.Search, &wk.ChunkDocCache, stats, access.Unlisted{}, wk.PageChunks, "", nil) {
		for _, c := range chunks {
			if c.Heading(wk.Search) == "Tulips" {
				tulips = c
			}
		}
	}
	if tulips == nil {
		t.Fatal("no Tulips section")
	}
	if body, ok := tulips.Body(wk.Search); !ok || body != "Yellow   Straße zzqtulip." || !strings.HasSuffix(tulips.Text(wk.Search), "Tulips\nYellow   Straße zzqtulip.") {
		t.Errorf("the section's text: %v %q / %q", ok, body, tulips.Text(wk.Search))
	}
	if toks := tulips.IndexTokens(wk.Search); !slices.Contains(toks, "zzqtulip") || slices.Contains(toks, "zzqrose") {
		t.Errorf("the section's tokens: %v", toks)
	}
	// What goes into the index file: the same tokens, the text squashed.
	for _, doc := range []*search.SearchDoc{d, tulips} {
		toks, squashed, same := doc.Indexed(wk.Search)
		if !slices.Equal(toks, doc.IndexTokens(wk.Search)) || squashed != textsearch.Squash(doc.Text(wk.Search)) || !same {
			t.Errorf("%s %q: indexed %q (same file %v), want %q", doc.Slug, doc.Heading(wk.Search), squashed, same, textsearch.Squash(doc.Text(wk.Search)))
		}
	}

	// The file changed since the docs were made: what is read is no longer
	// what their keys say (build stores them under no key).
	wk.DocTexts = search.TextCache{}
	searchTouch(t, wk, "main/garden")
	for _, doc := range []*search.SearchDoc{d, tulips} {
		if _, _, same := doc.Indexed(wk.Search); same {
			t.Errorf("%s %q: a changed file read as the same", doc.Slug, doc.Heading(wk.Search))
		}
	}

	wk.DocTexts = search.TextCache{} // as after the cache started over
	searchByHand(t, wk, "main/garden.md", nil)
	if body, ok := d.Body(wk.Search); ok || body != "" {
		t.Errorf("a page gone: %v %q", ok, body)
	}
	if _, ok := tulips.Body(wk.Search); ok {
		t.Error("a page gone: its section still has text")
	}
}

// Phrases (phraseFirst, a quoted query's filters) checked in the index file
// (TextHas) find what the docs' own texts find in an index built in memory,
// also for a page changed since (not in the file) and after a start.
func TestPhrasesInTheFileAsInMemory(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{
		"main/alpha": "# Alpha\n\nThe quick brown fox jumps.\n",
		"main/beta":  "# Beta\n\nA quick fox, brown and lazy.\n",
		"main/gamma": "# Gamma\n\nbrown quick fox\n\n## Fox notes\n\nThe   QUICK Brown fox again.\n",
		"main/delta": "# Delta\n\nNothing about foxes here, quick or brown.\n",
	})
	queries := []string{`"quick brown fox"`, `fox "brown and lazy"`, `fox -"quick brown"`, `quick brown`, `"the quick" fox`, `-"fox" quick`}
	same := func(label string, c *search.IndexCache) {
		t.Helper()
		docs := wk.PageSearchDocs(nil)
		got, want := c.Get(wk.Search, nil, docs), wk.NewDocIndex(docs)
		if got.Ix.Keys() == nil {
			t.Fatalf("%s: the index isn't from a file", label)
		}
		for _, raw := range queries {
			q := textsearch.ParseQuery(raw)
			a, b := wk.RankedDocs(q, got, nil, 100), wk.RankedDocs(q, want, nil, 100)
			if !slices.Equal(a, b) {
				t.Errorf("%s %s: %d hits, want %d", label, raw, len(a), len(b))
			}
		}
	}
	c := &search.IndexCache{File: "pages.idx"}
	same("built", c)

	path := filepath.Join(wk.Cfg.Data, "main/delta.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { // where the store keeps no folder (SQLite)
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Delta\n\nNow the quick brown fox, and brown and lazy too.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	same("a page changed", c)
	same("a start", &search.IndexCache{File: "pages.idx"})
}

// A section doc keeps only what its page's sections share and which one it
// is: its heading, path, anchor and semantic key come from its page split
// again, and are what the split gives, a long section's parts too.
func TestSectionDocsReadWhatTheyShow(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("Many words in a long section. ", semantic.MaxChunkChars/20)
	page := "# Garden\n\nIntro.\n\n## Roses\n\nRed.\n\n### Pruning\n\nIn March.\n\n#### Tools\n\nShears.\n\n## Long\n\n" + long + "\n"
	wk := testSearch(t, map[string]string{"main/garden": page})
	title, body := wk.SemanticText(page, "main/garden")
	want := semantic.ChunkSections(body, semantic.MaxChunkChars)
	var docs []*search.SearchDoc
	for _, d := range wk.ChunkIndex(nil).All() {
		if d.Slug == "main/garden" {
			docs = append(docs, d)
		}
	}
	if len(docs) != len(want) || len(want) < 6 {
		t.Fatalf("%d section docs, the split has %d", len(docs), len(want))
	}
	for i, s := range want {
		d := docs[i]
		if d.Heading(wk.Search) != s.Heading || d.Path(wk.Search) != s.Path || d.Anchor(wk.Search) != search.SectionAnchorOf(s.Heading, s.Level) ||
			d.SemKey(wk.Search) != semantic.ChunkKey(title, semantic.ChunkText(s.Path, s.Body)) {
			t.Errorf("section %d: %q %q %q, want %+v", i, d.Heading(wk.Search), d.Path(wk.Search), d.Anchor(wk.Search), s)
		}
	}
	if d := wk.PageSearchDocs(nil)[0]; d.Heading(wk.Search) != "" || d.Anchor(wk.Search) != "" || d.Path(wk.Search) != "" {
		t.Errorf("a page doc has a section's: %q %q %q", d.Heading(wk.Search), d.Anchor(wk.Search), d.Path(wk.Search))
	}
}

// What every page and section costs while it is indexed: a doc of a few
// words (8 bytes each), not its text, headings or keys. A field added to
// SearchDoc is one more for each of hundreds of thousands of sections.
func TestSearchDocStaysSmall(t *testing.T) {
	t.Parallel()
	if n := unsafe.Sizeof(search.SearchDoc{}); n > 144 {
		t.Errorf("a SearchDoc is %d bytes", n)
	}
}

// search_wiki (retrieve) fuses keywords with meaning: a section found only
// by meaning is matched to its doc by its key, worked out only for the
// pages hit.
func TestRetrieveFindsSectionsByMeaning(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, searchSemanticPages)
	x := searchSemanticIndex(t, wk)
	x.Sync()
	wk.Semantic = x
	var got []string
	for _, d := range wk.Retrieve(&sharedpkg.Req{}, "car repair", 8, "", false) {
		got = append(got, wk.ResultTarget(d))
	}
	if len(got) == 0 || got[0] != "main/golf#werkstatt" {
		t.Errorf("car repair: %v, want golf#werkstatt first", got)
	}
}

// A start makes the docs from the index files' metas, not from the pages:
// its first search reads no page that hasn't changed since (a page with
// [[task:…]] is read, its doc depends on the tasks), and answers as an index
// built anew. A page changed while Zonewiki was down is read, and only it.
func TestStartReadsNoPages(t *testing.T) {
	t.Parallel()
	pages := map[string]string{
		"main/tasky": "# Tasky\n\nSee [[task:a1b2c3]] about apples.\n",
	}
	for i := range 30 {
		pages[fmt.Sprintf("main/notes/p%02d", i)] = fmt.Sprintf("# Page %d\n\ntags: [fruit]\n\nApples %d.\n\n## Pears\n\nPears and apples, %d.\n\n### Über\n\nPlums.\n", i, i%5, i%3)
	}
	wk := testSearch(t, pages)
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	targets := func(docs []*search.SearchDoc) []string {
		var out []string
		for _, d := range docs {
			out = append(out, wk.ResultTarget(d))
		}
		return out
	}
	queries := []string{"apples", "pears plums", "uber", "apples 3", "tasky"}
	same := func(label string) {
		t.Helper()
		pages, chunks := wk.SearchIndex(nil), wk.ChunkIndex(nil)
		for _, q := range queries {
			for _, x := range []*search.DocIndex{pages, chunks} {
				fresh := wk.NewDocIndex(searchDocsOf(x))
				if a, b := targets(x.Search(q, 100)), targets(fresh.Search(q, 100)); !slices.Equal(a, b) {
					t.Errorf("%s %q: %v, want %v", label, q, a, b)
				}
			}
		}
	}
	same("built")
	for _, f := range []string{"pages.idx", "sections.idx"} {
		if _, err := os.Stat(wk.StatePath("index", f)); err != nil {
			t.Fatal(err)
		}
	}

	restartSearch(wk)
	before := wk.PageReads.Load()
	pagesIx, chunksIx := wk.SearchIndex(nil), wk.ChunkIndex(nil)
	if n := wk.PageReads.Load() - before; n != 1 {
		t.Errorf("a start read %d pages, want 1 (the one with [[task:…]])", n)
	}
	if pagesIx.Count() != len(pages) || chunksIx.Count() < 3*30 {
		t.Fatalf("%d page docs, %d section docs", pagesIx.Count(), chunksIx.Count())
	}
	for _, d := range chunksIx.All() {
		if d.Slug == "main/notes/p07" && d.Heading(wk.Search) == "Über" {
			if body, ok := d.Body(wk.Search); !ok || body != "Plums." || d.Anchor(wk.Search) != "#über" || d.Path(wk.Search) != "Page 7 › Pears › Über" && d.Path(wk.Search) != "Pears › Über" {
				t.Errorf("a section from the file: %q %v %q %q", body, ok, d.Anchor(wk.Search), d.Path(wk.Search))
			}
		}
	}
	same("a start")

	quinces := "# Page 3\n\nNow about quinces.\n"
	searchByHand(t, wk, "notes/p03.md", &quinces)
	searchTouch(t, wk, "notes/p03")
	restartSearch(wk)
	before = wk.PageReads.Load()
	wk.SearchIndex(nil)
	wk.ChunkIndex(nil)
	// tasky; p03 for its page doc and its sections; p03's tokens for each
	// index's changes.
	if n := wk.PageReads.Load() - before; n > 5 {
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
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/a": "# Ay\n\nalpha\n", layouttest.Space("dev", "d"): "# Dee\n\nalpha\n"})
	searchWithGroups(t, wk, nil, "alice:dev", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	wk.SearchIndex(nil)
	wk.ChunkIndex(nil)
	real := wk.StatePath("index", "spaces", "dev")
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
	links := []string{real, wk.StatePath("index", "spaces", "nobody")}
	for _, l := range links {
		if err := os.Symlink(outside, l); err != nil {
			t.Skip("no symlinks here:", err)
		}
	}

	// Where the index files are only read (eval), a start removes nothing,
	// the link neither, and nothing is written where it points.
	wk.WriteIndexFiles = false
	restartSearch(wk)
	if got := len(wk.SearchIndex(&sharedpkg.Req{User: access.AsUser("alice")}).Search("alpha", 10)); got != 2 {
		t.Errorf("reading only, a member finds %d pages for alpha, want 2", got)
	}
	wk.ChunkIndex(&sharedpkg.Req{User: access.AsUser("alice")})
	wk.WriteIndexFiles = true
	untouched("after a start that only reads")
	for _, l := range links {
		if fi, err := os.Lstat(l); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Errorf("a start that only reads removed or replaced the link %s (%v)", filepath.Base(l), err)
		}
	}

	restartSearch(wk)
	for _, who := range []string{"bob", "alice"} {
		rq := &sharedpkg.Req{User: access.AsUser(who)}
		wk.PageSearchDocs(rq)
		wk.ChunkDocs(rq)
		wk.SearchIndex(rq)
		wk.ChunkIndex(rq)
	}
	wk.SearchIndex(nil)
	wk.ChunkIndex(nil)
	untouched("after a start and its searches")
	if fi, err := os.Lstat(links[1]); err == nil {
		t.Errorf("the link for no group is still there (%v)", fi.Mode())
	}
	if fi, err := os.Lstat(real); err != nil || !fi.IsDir() {
		t.Errorf("the group's index folder is a folder again, made by its search: %v", err)
	}
	if got := len(wk.SearchIndex(&sharedpkg.Req{User: access.AsUser("alice")}).Search("alpha", 10)); got != 2 {
		t.Errorf("a member finds %d pages for alpha, want 2", got)
	}
}

// A link that takes a group's index folder's place while Zonewiki runs is
// followed neither: the group's index is built again, and its pages are
// then gone (when its files would be removed), with nothing written or
// removed where the link points, and a member finds the group's pages from
// memory.
func TestALinkPutAmongTheGroupsIndexFoldersLaterIsNotFollowed(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/a": "# Ay\n\nalpha\n", layouttest.Space("dev", "d"): "# Dee\n\nalpha\n"})
	searchWithGroups(t, wk, nil, "alice:dev", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	alice := &sharedpkg.Req{User: access.AsUser("alice")}
	wk.SearchIndex(alice)
	wk.ChunkIndex(alice)
	real := wk.StatePath("index", "spaces", "dev")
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
	for _, c := range []*search.IndexCache{&wk.SearchIndexCache, &wk.ChunkIndexCache} {
		for _, tasks := range []bool{false, true} {
			if path := c.PlacePath(wk.Search, search.DocPlace{Place: wk.OwnerPlace(taskmodel.SpaceOwner("dev")), Tasks: tasks}); path != "" {
				t.Errorf("a group whose index folder is a link has its index at %q, want in memory", path)
			}
		}
	}
	// A place that was told its file before the link came opens none.
	if (&search.DocSet{Path: filepath.Join(real, "pages.idx")}).Load(wk.Search) {
		t.Error("an index was loaded from where the link points")
	}

	// More pages than an index takes as changes: it is built again.
	n := search.MaxChanges(0) + 8
	for i := range n {
		searchWritePageNow(t, wk, fmt.Sprintf("dev/n%d", i), fmt.Sprintf("# N %d\n\nalpha %d\n\n## More\n\nbeta %d\n", i, i, i))
	}
	alice = &sharedpkg.Req{User: access.AsUser("alice")}
	if got := len(wk.SearchIndex(alice).Search("alpha", 1000)); got != n+2 {
		t.Errorf("a member finds %d pages for alpha, want %d", got, n+2)
	}
	if got := len(wk.ChunkIndex(alice).Search("beta", 1000)); got != n {
		t.Errorf("a member finds %d sections for beta, want %d", got, n)
	}
	untouched("after the group's indexes were built again")

	// The group's pages gone (its store's folder stays): its index files
	// would be removed.
	for i := range n {
		searchByHand(t, wk, fmt.Sprintf("dev/n%d.md", i), nil)
	}
	searchByHand(t, wk, layouttest.Space("dev", "d.md"), nil)
	alice = &sharedpkg.Req{User: access.AsUser("alice")}
	if got := len(wk.SearchIndex(alice).Search("alpha", 1000)); got != 1 {
		t.Errorf("with the group's pages gone a member finds %d pages for alpha, want 1", got)
	}
	wk.ChunkIndex(alice)
	untouched("after the group's pages were gone")
}

// A start finds the index files of a group no one is in any more too: its
// folder's pages are still its place's docs and their files are still there
// (sweep keeps them), so the first listing after a start reads none of
// those pages, nor does the first search.
func TestStartReadsNoPagesOfAGroupWithoutMembers(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"main/a": "# Ay\n\nalpha\n"}
	for i := range 10 {
		pages[fmt.Sprintf("ops/n%d", i)] = fmt.Sprintf("# N %d\n\nalpha %d\n\n## More\n\nbeta %d\n", i, i, i)
		pages[fmt.Sprintf("dev/d%d", i)] = fmt.Sprintf("# D %d\n\nalpha %d\n", i, i)
	}
	wk := testSearch(t, pages)
	searchWithGroups(t, wk, nil, "alice:dev,ops", "bob")
	restartSearch(wk)
	t.Cleanup(func() { restartSearch(wk) })
	wk.SearchIndex(nil)
	wk.ChunkIndex(nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob") // the last member of ops is removed
	wk.SearchIndex(nil)
	wk.ChunkIndex(nil)
	for _, f := range []string{"pages.idx", "sections.idx"} {
		if _, err := os.Stat(wk.StatePath("index", "spaces", "ops", f)); err != nil {
			t.Fatalf("the group's index file is kept while its folder has pages: %v", err)
		}
	}

	restartSearch(wk)
	before := wk.PageReads.Load()
	docs, chunks := wk.PageSearchDocs(&sharedpkg.Req{User: access.AsUser("bob")}), wk.ChunkDocs(&sharedpkg.Req{User: access.AsUser("bob")})
	if n := wk.PageReads.Load() - before; n != 0 {
		t.Errorf("the first listing after a start read %d pages, want none", n)
	}
	if len(docs) != len(pages) || len(chunks) < len(pages)+10 {
		t.Errorf("the listing has %d page docs and %d section docs of %d pages", len(docs), len(chunks), len(pages))
	}
	pagesIx, chunksIx := wk.SearchIndex(nil), wk.ChunkIndex(nil)
	if n := wk.PageReads.Load() - before; n != 0 {
		t.Errorf("the first search after a start read %d pages, want none", n)
	}
	if pagesIx.Count() != len(pages) || len(pagesIx.Search("alpha 7", 100)) != len(pages) || len(chunksIx.Search("beta", 100)) != 10 {
		t.Errorf("a start: %d page docs, %d found for alpha, %d sections for beta", pagesIx.Count(), len(pagesIx.Search("alpha 7", 100)), len(chunksIx.Search("beta", 100)))
	}
}

// A doc's meta in the index file makes the doc again; one that isn't a
// doc's (a task's, cut short, another version) makes none.
func TestDocMeta(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	mtime := time.Date(2026, 11, 8, 15, 4, 5, 123456789, time.UTC)
	key := textsearch.DocKey{1, 2, 3}
	for _, d := range []*search.SearchDoc{
		{Slug: "main/notes/über", Title: "Über alles", Mtime: mtime, Tags: []string{"a", "b c"}, TaskRefs: true, File: &search.DocFile{}},
		{Slug: "main/x", Title: "", Mtime: mtime, Section: true, Nth: 300, File: &search.DocFile{}},
	} {
		got, ok := wk.DocFromMeta(search.DocMeta(d), key)
		if !ok || got.Slug != d.Slug || got.Title != d.Title || !got.Mtime.Equal(d.Mtime) || !slices.Equal(got.Tags, d.Tags) ||
			got.Section != d.Section || got.TaskRefs != d.TaskRefs || got.Nth != d.Nth || got.Key != key ||
			got.File == nil || got.File.Path != filepath.Join(wk.Cfg.Data, filepath.FromSlash(d.Slug)+".md") {
			t.Errorf("%q: %+v", d.Slug, got)
		}
		m := search.DocMeta(d)
		for cut := range len(m) {
			if _, ok := wk.DocFromMeta(m[:cut], key); ok {
				t.Errorf("%q cut at %d: a doc", d.Slug, cut)
			}
		}
	}
	if search.DocMeta(&search.SearchDoc{Tk: searchRecordMaker(t)("t", taskmodel.SharedOwner(), "")}) != nil {
		t.Error("a task has a meta")
	}
	if _, ok := wk.DocFromMeta([]byte{search.MetaVersion + 1, 0, 0, 0, 0}, key); ok {
		t.Error("another version's meta made a doc")
	}
}

// A rebuild with its base in a file merges from it: only the docs changed
// since are asked for their tokens, and it answers as one built anew.
func TestRebuildReadsOnlyChanges(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	asked := 0
	doc := func(slug string, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
		d.Key = search.DocKey("test", slug, strings.Join(words, " "))
		return d
	}
	var docs []*search.SearchDoc
	for i := range 100 {
		docs = append(docs, doc(fmt.Sprintf("main/p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
	}
	c := &search.IndexCache{File: "pages.idx"}
	c.Get(wk.Search, nil, docs)
	first := searchSharedIn(c).Base
	for i := 0; i < 40; i++ { // past MaxChanges: built again
		docs[i*2] = doc(fmt.Sprintf("main/p%d", i*2), "apple", "pear", fmt.Sprintf("w%d", i%5))
	}
	asked = 0
	got := c.Get(wk.Search, nil, docs).Search("apple pear w3", 1000)
	if searchSharedIn(c).Base == first {
		t.Fatal("not built again")
	}
	if asked != 40 {
		t.Errorf("the rebuild asked %d docs for their tokens, want the 40 changed", asked)
	}
	if fresh := wk.NewDocIndex(docs).Search("apple pear w3", 1000); !slices.Equal(got, fresh) {
		t.Error("not as if built afresh")
	}
}

// A change in a group's folder is a change to the group's index, as one to
// a shared page is to the shared one: the next member's search asks only the
// changed page for its tokens, and finds what an index built anew would.
// Past MaxChanges the group's index is built again, and no one else's.
func TestAnEditInAGroupReadsOnlyThatPage(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"", "pages.idx"} {
		wk := testSearch(t, nil)
		searchWithGroups(t, wk, nil, "alice:dev", "bob")
		asked := 0
		doc := func(slug string, words ...string) *search.SearchDoc {
			d := &search.SearchDoc{Slug: slug, Tokens: func() []string { asked++; return words }}
			d.Key = search.DocKey("test", slug, strings.Join(words, " "))
			return d
		}
		var docs []*search.SearchDoc
		for i := range 100 {
			docs = append(docs, doc(fmt.Sprintf("main/p%d", i), "apple", fmt.Sprintf("w%d", i%7)))
			docs = append(docs, doc(fmt.Sprintf("dev/g%d", i), "apple", "pear", fmt.Sprintf("w%d", i%5)))
		}
		alice := &sharedpkg.Req{User: access.AsUser("alice")}
		c := &search.IndexCache{File: file}
		c.Get(wk.Search, alice, docs)
		dev := c.Places[search.DocPlace{Place: place.Place{Kind: place.OfSpace, Name: "dev"}}]
		shared, group := searchSharedIn(c).Base, dev.Base
		if asked != len(docs) || group == nil {
			t.Fatalf("%q: the first search asked %d docs for their tokens, want each of the %d once", file, asked, len(docs))
		}
		fresh := func() []*search.SearchDoc { return wk.NewDocIndex(docs).Search("apple pear w3 plum", 1000) }

		asked = 0
		docs[7] = doc(layouttest.Space("dev", "g3"), "apple", "plum", "w3")
		docs = slices.Delete(docs, 21, 22) // spaces/dev/g10 is deleted
		docs = slices.Insert(docs, 40, doc(layouttest.Space("dev", "new"), "plum", "plum"))
		got := c.Get(wk.Search, alice, docs).Search("apple pear w3 plum", 1000)
		if asked != 2 || dev.Base != group || len(dev.Dead) != 2 || len(dev.Delta) != 2 || searchSharedIn(c).Base != shared || len(searchSharedIn(c).Dead)+len(searchSharedIn(c).Delta) != 0 {
			t.Errorf("%q: after three changes in the group: %d docs' tokens asked for (want the 2 new), the group's index made anew: %v, %d dead and %d new in it, %d changes to the shared one",
				file, asked, dev.Base != group, len(dev.Dead), len(dev.Delta), len(searchSharedIn(c).Dead)+len(searchSharedIn(c).Delta))
		}
		asked = 0
		if want := fresh(); !slices.Equal(got, want) {
			t.Errorf("%q: after changes in the group: not as if built afresh", file)
		}
		// Who is not in the group searches the shared index as it was.
		asked = 0
		if bob := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("bob")}, docs); bob != searchSharedIn(c).Base || asked != 0 {
			t.Errorf("%q: bob's index is not the shared one, or docs were asked for it (%d)", file, asked)
		}

		edits := 0
		for i, d := range docs { // past MaxChanges: the group's is built again
			if edits < 40 && strings.HasPrefix(d.Slug, layouttest.Space("dev", "g")) && d.Slug != layouttest.Space("dev", "g3") {
				docs[i] = doc(d.Slug, "apple", "quince", fmt.Sprintf("w%d", i%3))
				edits++
			}
		}
		asked = 0
		got = c.Get(wk.Search, alice, docs).Search("apple pear w3 plum", 1000)
		if dev.Base == group || searchSharedIn(c).Base != shared || len(dev.Dead)+len(dev.Delta) != 0 {
			t.Errorf("%q: past MaxChanges: the group's index built again: %v, the shared one: %v", file, dev.Base != group, searchSharedIn(c).Base != shared)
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
// .zone/index/spaces/ (its pages', and its lists' tasks'), made when a
// member first searches: the shared file has nothing of the group, a start
// finds the group's there and asks no doc for its tokens, what is one
// user's own is in no file, and a group's files go when its docs do.
func TestAGroupsIndexIsAFileOfItsOwn(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob", "carol:dev")
	asked := 0
	record := searchRecordMaker(t)
	doc := func(slug string, task *tasks.TaskRecord, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: slug, Tk: task, Tokens: func() []string { asked++; return words }}
		d.Key = search.DocKey("test", slug, d.TaskID(), strings.Join(words, " "))
		return d
	}
	var docs []*search.SearchDoc
	for i := range 20 {
		docs = append(docs, doc(fmt.Sprintf("main/p%d", i), nil, "apple", fmt.Sprintf("w%d", i%7)))
		docs = append(docs, doc(fmt.Sprintf("dev/g%d", i), nil, "apple", "ocelotharp", fmt.Sprintf("w%d", i%5)))
	}
	docs = append(docs, doc(layouttest.Own("alice", "diary"), nil, "apple", "annasword"))
	docs = append(docs, doc(taskfiles.DirName, record("t1", taskmodel.SpaceOwner("dev"), ""), "apple", "devtask"))
	docs = append(docs, doc(taskfiles.DirName, record("t2", taskmodel.UserOwner("alice"), ""), "apple", "ownt"))
	alice, bob, carol := &sharedpkg.Req{User: access.AsUser("alice")}, &sharedpkg.Req{User: access.AsUser("bob")}, &sharedpkg.Req{User: access.AsUser("carol")}
	sharedFile, pagesFile, tasksFile := wk.StatePath("index", "pages.idx"), wk.StatePath("index", "spaces", "dev", "pages.idx"), wk.StatePath("index", "spaces", "dev", "tasks-pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }

	// Who is not in the group makes no file of it.
	c := &search.IndexCache{File: "pages.idx"}
	c.Get(wk.Search, bob, docs)
	if !exists(sharedFile) || exists(pagesFile) || exists(tasksFile) {
		t.Fatalf("after bob's search: the shared file %v, the group's %v and %v", exists(sharedFile), exists(pagesFile), exists(tasksFile))
	}
	want := c.Get(wk.Search, alice, docs).Search("apple ocelotharp devtask w3", 1000)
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
		switch p := wk.PlaceOfDoc(d); {
		case p.Shared():
			in = sharedFile
		case p.Kind == place.OfSpace && p.Tasks:
			in = tasksFile
		case p.Kind == place.OfSpace:
			in = pagesFile
		}
		for path, keys := range files {
			if keys[d.Key] != (path == in) {
				t.Errorf("%s %s in %s: %v", d.Slug, d.TaskID(), path, keys[d.Key])
			}
		}
	}
	entries, _ := os.ReadDir(wk.StatePath("index", "spaces"))
	if len(entries) != 1 {
		t.Errorf("%d folders in index/spaces, want the one of dev", len(entries))
	}
	if info, err := os.Stat(pagesFile); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the group's file is readable by more than Zonewiki's user: %v", info.Mode().Perm())
	}

	// A start: the group's files are found, no doc of the shared ones or
	// the group's is asked for its tokens (alice's own two are), and a
	// member finds the same, another member with her.
	asked = 0
	c = &search.IndexCache{File: "pages.idx"}
	if got := c.Get(wk.Search, alice, docs).Search("apple ocelotharp devtask w3", 1000); !slices.Equal(got, want) || asked != 2 {
		t.Errorf("a start: %d docs' tokens asked for (want alice's own 2), the same hits: %v", asked, slices.Equal(got, want))
	}
	asked = 0
	if got := c.Get(wk.Search, carol, docs).Search("ocelotharp", 1000); len(got) != 20 || asked != 0 {
		t.Errorf("carol after alice: %d of the group's 20 pages, %d docs' tokens asked for", len(got), asked)
	}
	if got := c.Get(wk.Search, bob, docs).Search("ocelotharp ocelothar devtask", 1000); len(got) != 0 {
		t.Errorf("bob finds %d of the group's docs", len(got))
	}

	// A page edited while Zonewiki was down is the one change to the
	// group's index a start finds.
	docs[3] = doc(layouttest.Space("dev", "g1"), nil, "apple", "ocelotharp", "plum")
	asked = 0
	c = &search.IndexCache{File: "pages.idx"}
	got := c.Get(wk.Search, alice, docs).Search("plum ocelotharp", 1000)
	if dev := c.Places[search.DocPlace{Place: place.Place{Kind: place.OfSpace, Name: "dev"}}]; asked != 3 || len(dev.Dead) != 1 || len(dev.Delta) != 1 || got[0] != docs[3] {
		t.Errorf("a start after an edit in the group: %d docs' tokens asked for (want alice's own 2 and the page), %d dead, %d new", asked, len(dev.Dead), len(dev.Delta))
	}

	// The group's tasks are gone: their file goes, the pages' stays; then
	// the pages too, and the folder with them.
	noTasks := slices.DeleteFunc(slices.Clone(docs), func(d *search.SearchDoc) bool { return d.TaskID() == "t1" })
	c.Get(wk.Search, alice, noTasks)
	if exists(tasksFile) || !exists(pagesFile) {
		t.Errorf("the group's tasks gone: their file is there %v, the pages' %v", exists(tasksFile), exists(pagesFile))
	}
	none := slices.DeleteFunc(slices.Clone(noTasks), func(d *search.SearchDoc) bool { return strings.HasPrefix(d.Slug, "dev/") })
	c.Get(wk.Search, alice, none)
	if exists(pagesFile) || exists(filepath.Dir(pagesFile)) {
		t.Errorf("the group's pages gone: their file is there %v, its folder %v", exists(pagesFile), exists(filepath.Dir(pagesFile)))
	}

	// Files left by a group that went while Zonewiki was down go at the
	// start's first search; another index's files there are left alone.
	c.Get(wk.Search, alice, docs)
	other := wk.StatePath("index", "spaces", "dev", "sections.idx")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	(&search.IndexCache{File: "pages.idx"}).Get(wk.Search, bob, none)
	if exists(pagesFile) || exists(tasksFile) || !exists(other) {
		t.Errorf("a start without the group: its files are there %v %v, another index's %v", exists(pagesFile), exists(tasksFile), exists(other))
	}

	// A wiki only read (zonewiki eval) writes and removes none.
	(&search.IndexCache{File: "pages.idx"}).Get(wk.Search, alice, docs)
	wk.WriteIndexFiles = false
	(&search.IndexCache{File: "pages.idx"}).Get(wk.Search, alice, none)
	if !exists(pagesFile) {
		t.Error("a wiki only read: the group's file was removed")
	}
}

// A group's pages are in no index but its members' (docs/spec/search.md,
// Who searches what): to anyone else the search is, to the last number, that of a
// wiki without the folder, so neither a ranking nor a typo's suggestion
// tells that a word is in there.
func TestAGroupsPagesAreInItsMembersIndexAlone(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, map[string][]string{"product": {"dev"}}, "alice:dev", "bob", "carol:dev")
	shared := []*search.SearchDoc{
		{Slug: "main/p1", Tokens: fixedTokens("apple", "pear", "roadmap")}, {Slug: "main/p2", Tokens: fixedTokens("pear", "pear", "plum")},
		{Slug: "main/p3", Tokens: fixedTokens("apple", "ocelotharq")},
	}
	groups := []*search.SearchDoc{
		{Slug: layouttest.Space("dev", "a"), Tokens: fixedTokens("ocelotharp", "apple", "apple", "apple")},
		{Slug: layouttest.Space("dev", "b"), Tokens: fixedTokens("ocelotharp", "pear", "pear", "pear", "pear", "pear", "pear")},
		{Slug: layouttest.Space("product", "c"), Tokens: fixedTokens("ocelotharp", "plum")},
		{Slug: layouttest.Space("nobody", "d"), Tokens: fixedTokens("ocelotharp")},
	}
	docs := slices.Concat(shared[:2], groups, shared[2:])
	var c search.IndexCache
	bob, alice, carol := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("bob")}, docs), c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("alice")}, docs), c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("carol")}, docs)
	if !slices.Equal(searchDocsOf(bob), shared) {
		t.Fatalf("bob's index has %d docs, want the %d shared ones", bob.Count(), len(shared))
	}
	if alice.Count() != 6 || !slices.Equal(searchDocsOf(alice), searchDocsOf(carol)) {
		t.Errorf("alice's index has %d docs, carol's %d: the shared ones and their groups' three", alice.Count(), carol.Count())
	}
	// A group's pages are indexed once, for whoever is in it: two indexes
	// made (dev's and product's) beside the shared one, none for the folder
	// nobody is in.
	made := 0
	for _, l := range c.Places {
		if l.Base != nil {
			made++
		}
	}
	if dev := c.Places[search.DocPlace{Place: place.Place{Kind: place.OfSpace, Name: "dev"}}]; made != 3 || len(c.Places) != 4 || dev == nil || dev.Base == nil {
		t.Errorf("%d indexes made of %d places, want the shared one's, dev's and product's of four", made, len(c.Places))
	}
	without := wk.NewDocIndex(shared)
	for _, q := range []string{"apple", "pear", "plum", "ocelotharp", "ocelothar", "ocelotharq", "apple pear", "roadmap"} {
		got, want := bob.Search(q, 10), without.Search(q, 10)
		if !slices.Equal(got, want) {
			t.Errorf("%q for bob: %d hits, in a wiki without the folder %d", q, len(got), len(want))
		}
	}
	// His typo of the group's word still finds his own page: the word is in no vocabulary of his.
	if hits := bob.Search("ocelotharp", 10); len(hits) != 1 || hits[0].Slug != "main/p3" {
		t.Errorf("bob's search for the group's word: %d hits", len(hits))
	}
	if hits := alice.Search("ocelotharp", 10); len(hits) != 3 {
		t.Errorf("alice's search for the group's word: %d hits, want her groups' three", len(hits))
	}
	// Zonewiki itself has every doc.
	if all := c.Get(wk.Search, nil, docs); all.Count() != len(docs) {
		t.Errorf("Zonewiki's own index has %d docs", all.Count())
	}
}

// A group's tasks are a place too, as its pages are: they are in its
// members' index alone, and a member who leaves the group no longer has
// them, though no task changed.
func TestAGroupsTasksAreInItsMembersIndexAlone(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:hiring", "bob", "carol:hiring")
	record := searchRecordMaker(t)
	task := func(id string, owner access.Owner, words ...string) *search.SearchDoc {
		return &search.SearchDoc{Slug: "task:" + id, Tk: record(id, owner, "x"), Tokens: fixedTokens(words...)}
	}
	shared := []*search.SearchDoc{
		{Slug: "main/p1", Tokens: fixedTokens("apple", "pear")}, task("t1", taskmodel.SharedOwner(), "pear", "plum"),
		{Slug: "main/p3", Tokens: fixedTokens("apple", "ocelotharq")},
	}
	theirs := []*search.SearchDoc{
		task("h1", taskmodel.SpaceOwner("hiring"), "ocelotharp", "apple", "apple"), task("h2", taskmodel.SpaceOwner("hiring"), "ocelotharp", "pear", "pear", "pear"),
	}
	docs := slices.Concat(shared[:2], theirs, shared[2:])
	var c search.IndexCache
	bob, alice := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("bob")}, docs), c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("alice")}, docs)
	if !slices.Equal(searchDocsOf(bob), shared) {
		t.Fatalf("bob's index has %d docs, want the %d shared ones", bob.Count(), len(shared))
	}
	if alice.Count() != 5 || !slices.Equal(searchDocsOf(alice), searchDocsOf(c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("carol")}, docs))) {
		t.Errorf("alice's index has %d docs, want the shared ones and the group's two", alice.Count())
	}
	without := wk.NewDocIndex(shared)
	for _, q := range []string{"apple", "pear", "plum", "ocelotharp", "ocelothar", "ocelotharq", "apple pear"} {
		if got, want := bob.Search(q, 10), without.Search(q, 10); !slices.Equal(got, want) {
			t.Errorf("%q for bob: %d hits, in a wiki without the group's tasks %d", q, len(got), len(want))
		}
	}
	if hits := bob.Search("ocelotharp", 10); len(hits) != 1 || hits[0].Slug != "main/p3" {
		t.Errorf("bob's search for the group's word: %d hits, want his own page by the typo", len(hits))
	}
	if hits := alice.Search("ocelotharp", 10); len(hits) != 2 {
		t.Errorf("alice's search for the group's word: %d hits, want the group's two", len(hits))
	}
	// Carol leaves the group: her next search has none of its tasks.
	searchWithGroups(t, wk, nil, "alice:hiring", "bob", "carol")
	if carol := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("carol")}, docs); carol.Count() != 3 {
		t.Errorf("carol out of the group: her index has %d docs", carol.Count())
	}
}

// A search asks about each task owner once (DocHider) and leaves out what
// HiddenDoc does, for each user: a group's tasks to who is none of it,
// another's private task and pages; and the next search sees a change of
// the group.
func TestASearchHidesWhatHiddenDocDoes(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:hiring", "bob", "carol:hiring")
	record := searchRecordMaker(t)
	task := func(id string, owner access.Owner, list string) *search.SearchDoc {
		return &search.SearchDoc{Slug: "task:" + id, Tk: record(id, owner, list)}
	}
	docs := []*search.SearchDoc{
		task("t1", taskmodel.SharedOwner(), ""), task("t2", taskmodel.SharedOwner(), "team"), task("h1", taskmodel.SpaceOwner("hiring"), "hiring"), task("t3", taskmodel.SharedOwner(), "team"),
		task("h2", taskmodel.SpaceOwner("hiring"), "hiring"), task("a1", taskmodel.UserOwner("alice"), ""), task("b1", taskmodel.UserOwner("bob"), "mine"),
		{Slug: "main/p1"}, {Slug: layouttest.Own("alice", "notes")}, {Slug: layouttest.Space("hiring", "plan")},
	}
	for _, rq := range []*sharedpkg.Req{nil, {User: access.AsUser("alice")}, {User: access.AsUser("bob")}, {User: access.AsUser("carol")}, {User: access.AsUser(store.Visitor)}} {
		hidden := wk.DocHider(rq)
		for _, d := range docs {
			if got, want := hidden(d), wk.HiddenDoc(rq, d); got != want {
				t.Errorf("%v: %s hidden %v, HiddenDoc says %v", rq, d.Slug, got, want)
			}
		}
	}
	if hidden := wk.DocHider(&sharedpkg.Req{User: access.AsUser("bob")}); !hidden(docs[2]) || hidden(docs[1]) {
		t.Errorf("bob sees the group's task, or not the team's")
	}
	searchWithGroups(t, wk, nil, "alice:hiring", "bob", "carol")
	if hidden := wk.DocHider(&sharedpkg.Req{User: access.AsUser("carol")}); !hidden(docs[2]) {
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
	wk := testSearch(t, nil)
	users := []string{"outsider"}
	for i := 0; i < 20; i++ {
		users = append(users, fmt.Sprintf("m%d:dev", i))
	}
	searchWithGroups(t, wk, nil, users...)
	r := rand.New(rand.NewSource(7))
	text := func() []string {
		out := make([]string, 300)
		for i := range out {
			out[i] = fmt.Sprintf("w%d", r.Intn(5000))
		}
		return out
	}
	var docs []*search.SearchDoc
	for i := 0; i < 4000; i++ {
		slug := fmt.Sprintf("main/p%d", i)
		if i%2 == 0 {
			slug = layouttest.Space("dev", slug)
		}
		docs = append(docs, &search.SearchDoc{Slug: slug, Tokens: fixedTokens(text()...)})
	}
	var c search.IndexCache
	start := time.Now()
	c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("outsider")}, docs)
	base := time.Since(start)
	start = time.Now()
	first := c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser("m0")}, docs)
	view := time.Since(start)
	start = time.Now()
	for i := 1; i < 20; i++ {
		c.Get(wk.Search, &sharedpkg.Req{User: access.AsUser(fmt.Sprintf("m%d", i))}, docs)
	}
	others := time.Since(start) / 19
	start = time.Now()
	hits := first.Search("w17 w4242", 15)
	t.Logf("2,000 shared pages and 2,000 of a group, 300 words each: the shared index %v, a member's view %v, each further member's %v, a search in it %v (%d hits)",
		base, view, others, time.Since(start), len(hits))
	if first.Count() != 4000 || view > 5*time.Second {
		t.Errorf("a member's view: %d docs in %v", first.Count(), view)
	}
}

// sharedTaskDocs: the shared place's tasks, and its pages that say tasks'
// titles.
var sharedTaskDocs = search.DocPlace{Place: place.Everyone(), Tasks: true}

// The shared place's index is one place's among the others: a search reads
// it because the shared place says its asker sees it, as it reads a group's
// because the group's place says so (docs/spec/search.md, Who searches
// what). The shared place takes everyone who asks, a visitor and a
// connection given less too, and for its tasks everyone but a visitor; a
// search for someone it didn't take reads nothing of it: no doc's tokens,
// no file, and to the last number the ranking of a wiki without the shared
// pages.
func TestTheSharedIndexIsChosenByItsPlace(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob", "carol:dev")
	asked := map[string]int{}
	record := searchRecordMaker(t)
	doc := func(slug string, task *tasks.TaskRecord, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: slug, Tk: task}
		d.Tokens = func() []string { asked[slug+"/"+d.TaskID()]++; return words }
		d.Key = search.DocKey("test", slug, d.TaskID(), strings.Join(words, " "))
		return d
	}
	// More of the group's than of everyone's: a member's view starts from
	// the group's index, and the shared one is a layer of it.
	var docs []*search.SearchDoc
	for i := range 3 {
		docs = append(docs, doc(fmt.Sprintf("main/p%d", i), nil, "apple", "sharedword", fmt.Sprintf("w%d", i)))
	}
	for i := range 6 {
		docs = append(docs, doc(fmt.Sprintf("dev/g%d", i), nil, "apple", "ocelotharp", fmt.Sprintf("w%d", i%4)))
	}
	docs = append(docs, doc(layouttest.Own("alice", "diary"), nil, "apple", "annasword"))
	sharedTask := doc(taskfiles.DirName, record("t0", taskmodel.SharedOwner(), ""), "apple", "sharedtask")
	docs = append(docs, sharedTask)
	docs = append(docs, doc(taskfiles.DirName, record("t1", taskmodel.SpaceOwner("dev"), ""), "apple", "devtask"))
	queries := []string{"apple", "sharedword", "sharedwort", "sharedtask", "ocelotharp", "ocelothar", "annasword", "apple w1", "devtask w3"}
	sharedFile := wk.StatePath("index", "pages.idx")
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }
	sharedTasksFile := wk.StatePath("index", "tasks-pages.idx")
	same := func(who string, got *search.DocIndex, visible []*search.SearchDoc) {
		t.Helper()
		if !slices.Equal(searchDocsOf(got), visible) {
			t.Errorf("%s: the index is over %d docs, want the %d of the places that take them", who, got.Count(), len(visible))
		}
		want := wk.NewDocIndex(visible)
		for _, q := range queries {
			if a, b := got.Search(q, 1000), want.Search(q, 1000); !slices.Equal(a, b) {
				t.Errorf("%s, %q: %d hits, an index of what their places hold finds %d", who, q, len(a), len(b))
			}
		}
	}

	// Someone the shared place doesn't take, in the group: the group's docs
	// alone, and nothing of the shared place is made or read.
	c := &search.IndexCache{File: "pages.idx"}
	member := access.AsUser("carol")
	got := c.View(wk.Search, docs, func(p search.DocPlace) bool { return !p.Shared() && wk.Sees(p.Place, member) })
	var groups []*search.SearchDoc
	for _, d := range docs {
		if p := wk.PlaceOfDoc(d); !p.Shared() && wk.Sees(p.Place, member) {
			groups = append(groups, d)
		}
	}
	same("without the shared place", got, groups)
	if len(groups) != 7 || got.Count() != 7 {
		t.Errorf("without the shared place: %d docs, want the group's 6 pages and its task", got.Count())
	}
	if hits := got.Search("sharedword sharedwort sharedtask", 1000); len(hits) != 0 {
		t.Errorf("without the shared place: %d hits for words only it has", len(hits))
	}
	for _, d := range docs {
		if wk.PlaceOfDoc(d).Shared() && asked[d.Slug+"/"+d.TaskID()] != 0 {
			t.Errorf("without the shared place: %s was asked for its tokens", d.Slug)
		}
	}
	if searchSharedIn(c).Base != nil || exists(sharedFile) {
		t.Errorf("without the shared place: its index was made (%v), its file is there (%v)", searchSharedIn(c).Base != nil, exists(sharedFile))
	}
	if c.Places[sharedTaskDocs] == nil || c.Places[sharedTaskDocs].Base != nil || exists(sharedTasksFile) {
		t.Errorf("without the shared place: its tasks' index was made (%v), its file is there (%v)", c.Places[sharedTaskDocs] == nil || c.Places[sharedTaskDocs].Base != nil, exists(sharedTasksFile))
	}

	// Everyone who asks is in the shared place: each one's index is
	// of the places that say they see them, the shared one among them.
	visitorRq := &sharedpkg.Req{User: access.AsUser(store.Visitor)}
	askers := map[string]*sharedpkg.Req{
		"alice":                      {User: access.AsUser("alice")},
		"bob":                        {User: access.AsUser("bob")},
		"a visitor":                  visitorRq,
		"alice's connection, less":   {User: access.Asker{Name: "alice", NoPrivate: true}},
		"alice's connection, groups": {User: access.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"main"}}},
	}
	for who, rq := range askers {
		var visible []*search.SearchDoc
		shared := 0
		for _, d := range docs {
			if p := wk.PlaceOfDoc(d); p.SeenBy(wk.Search, rq.User) {
				visible = append(visible, d)
				if p.Shared() {
					shared++
				}
			}
		}
		if want := map[bool]int{false: 4, true: 3}[rq == visitorRq]; shared != want {
			t.Errorf("%s: the shared place takes them for %d of its 4 docs, want %d", who, shared, want)
		}
		same(who, c.Get(wk.Search, rq, docs), visible)
	}
	if searchSharedIn(c).Base == nil || !exists(sharedFile) {
		t.Errorf("the shared place's index was made (%v), its file is there (%v)", searchSharedIn(c).Base != nil, exists(sharedFile))
	}
	if c.Places[sharedTaskDocs].Base == nil || !exists(sharedTasksFile) {
		t.Errorf("the shared place's tasks' index was made (%v), its file is there (%v)", c.Places[sharedTaskDocs].Base != nil, exists(sharedTasksFile))
	}
	// A visitor sees no task: the shared one is in no index they search,
	// and nothing of it was read for them (its file is the tasks' own).
	c = &search.IndexCache{File: "pages.idx"}
	clear(asked)
	if slices.Contains(searchDocsOf(c.Get(wk.Search, visitorRq, docs)), sharedTask) || !wk.HiddenDoc(visitorRq, sharedTask) ||
		asked[sharedTask.Slug+"/"+sharedTask.TaskID()] != 0 || c.Places[wk.PlaceOfDoc(sharedTask)].Base != nil {
		t.Error("a visitor's search read the shared place's task")
	}
}

// Which indexes a search reads, for every kind of asker there is and every
// kind of place a doc can be in, written out: a place's pages for who sees
// the place, its tasks and its pages that say tasks' titles (a page with
// [[task:…]]) for who sees tasks there. So everyone who asks reads all of
// the shared place but a visitor, who reads its pages without a reference
// and nothing else; and the tasks under the visitor's name are no one's
// (no store keeps the visitor's), so no visitor reads them.
func TestEveryAskerReadsTheIndexesOfTheirPlaces(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, map[string][]string{"product": {"dev"}}, "alice:dev,ops", "bob", "carol:dev", "vera:dev", "dana")
	wk.Settings().Users["vera"].Role, wk.Settings().Users["dana"].Role = people.RoleViewer, people.RoleAdmin
	n := 0
	// Each doc with whose it is and what it is: "a page", "a page with a
	// reference", "a task".
	type kind struct{ whose, what string }
	kinds := map[*search.SearchDoc]kind{}
	var docs []*search.SearchDoc
	add := func(whose, what string, d *search.SearchDoc) {
		n++
		d.Tokens = fixedTokens("apple", fmt.Sprintf("w%d", n))
		kinds[d], docs = kind{whose, what}, append(docs, d)
	}
	pages := func(whose string, folder string) {
		add(whose, "a page", &search.SearchDoc{Slug: folder + "plain"})
		add(whose, "a page with a reference", &search.SearchDoc{Slug: folder + "refers", TaskRefs: true})
	}
	record := searchRecordMaker(t)
	task := func(whose string, owner access.Owner) {
		add(whose, "a task", &search.SearchDoc{Slug: taskfiles.DirName, Tk: record(fmt.Sprintf("t%d", n), owner, "")})
	}
	pages("everyone's", "main/")
	pages("everyone's", "main/notes/")
	task("everyone's", taskmodel.SharedOwner())
	for _, user := range []string{"alice", "bob"} {
		pages(user+"'s", place.UserFolder(user)+"/")
		task(user+"'s", taskmodel.UserOwner(user))
	}
	for _, group := range []string{"dev", "ops", "product"} {
		pages(group+"'s", place.SpaceFolder(group)+"/")
		task(group+"'s", taskmodel.SpaceOwner(group))
	}
	// No one's: a group nobody is in, a user there isn't, spaces/ (the
	// old folder of the spaces, in no store now).
	pages("no one's", place.SpaceFolder("nobody")+"/")
	task("no one's", taskmodel.SpaceOwner("nobody"))
	pages("no one's", place.UserFolder("ghost")+"/")
	task("no one's", taskmodel.UserOwner("ghost"))
	pages("no one's", place.SpacesFolder()+"/")
	// Everyone's: private/ and groups/ in the main space's folder, where
	// Zonewiki 0.7 kept a user's and a group's pages.
	pages("everyone's", "main/private/alice/")
	pages("everyone's", "main/groups/dev/")
	// Under the visitor's name: its folder is no user's, nor its tasks'
	// place (OwnerPlace: no store keeps the visitor's).
	pages("no one's", place.UserFolder(store.Visitor)+"/")
	task("the visitor's", taskmodel.UserOwner(store.Visitor))
	pages("everyone's", "main/"+place.TaskFilesDir+"/t1/") // a task's files: no doc is there, and were one, it is as its path says

	// Whose docs each asker reads, all three kinds of them; a visitor's
	// are given apart.
	askers := map[string]struct {
		user  access.Asker
		whose []string
	}{
		"a user in no group":                    {access.AsUser("bob"), []string{"everyone's", "bob's"}},
		"a member of two groups":                {access.AsUser("alice"), []string{"everyone's", "alice's", "dev's", "ops's", "product's"}}, // product is made of dev
		"a member of one":                       {access.AsUser("carol"), []string{"everyone's", "dev's", "product's"}},
		"an admin in no group":                  {access.AsUser("dana"), []string{"everyone's"}},
		"a viewer":                              {access.AsUser("vera"), []string{"everyone's", "dev's", "product's"}},
		"no one":                                {access.Asker{}, []string{"everyone's"}},
		"someone who is no user":                {access.AsUser("mallory"), []string{"everyone's"}},
		"a connection without the private":      {access.Asker{Name: "alice", NoPrivate: true}, []string{"everyone's", "dev's", "ops's", "product's"}},
		"a connection with one group":           {access.AsUser("alice").WithSpaces([]string{"main", "dev"}), []string{"everyone's", "alice's", "dev's"}},
		"a connection with one group, no more":  {access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "ops"}), []string{"everyone's", "ops's"}},
		"a connection with a group not theirs":  {access.AsUser("carol").WithSpaces([]string{"main", "ops"}), []string{"everyone's"}},
		"a connection with no group":            {access.AsUser("alice").WithSpaces([]string{"main"}), []string{"everyone's", "alice's"}},
		"a connection that only reads":          {access.Asker{Name: "alice", ReadOnly: true}, []string{"everyone's", "alice's", "dev's", "ops's", "product's"}},
		"a viewer's connection, with one group": {access.AsUser("vera").WithSpaces([]string{"main", "dev"}), []string{"everyone's", "dev's"}},
	}
	reads := func(who string, d *search.SearchDoc) bool {
		k := kinds[d]
		if who == "a visitor" {
			return k == kind{"everyone's", "a page"}
		}
		return slices.Contains(askers[who].whose, k.whose)
	}
	label := func(d *search.SearchDoc) string { return d.Slug + "/" + d.TaskID() }
	read := 0
	for _, public := range []string{"", store.PublicView, store.PublicEdit} {
		wk.Cfg.Public = public
		var c search.IndexCache
		ask := func(who string, user access.Asker) {
			var want []*search.SearchDoc
			for _, d := range docs {
				if reads(who, d) {
					want = append(want, d)
				}
			}
			got := searchDocsOf(c.Get(wk.Search, &sharedpkg.Req{User: user}, docs))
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
		ask("a visitor", access.AsUser(store.Visitor))
		if all := c.Get(wk.Search, nil, docs); !slices.Equal(searchDocsOf(all), docs) {
			t.Errorf("public %q: Zonewiki itself reads %d of the %d docs", public, all.Count(), len(docs))
		}
	}
	// The visitor's own name's tasks are no one's place, and the cases
	// above have a member's, a user's own and no one's read.
	visitors := docs[len(docs)-3]
	if at := wk.PlaceOfDoc(visitors); kinds[visitors].whose != "the visitor's" || at.Place != (place.Place{}) || at.SeenBy(wk.Search, access.AsUser(store.Visitor)) || read < 3*(len(askers)+1)*3 {
		t.Errorf("the test should ask the visitor's tasks' place, no one's (it is %+v, read %v), and read some docs (%d)", at.Place, at.SeenBy(wk.Search, access.AsUser(store.Visitor)), read)
	}
}

// A wiki whose shared place has no doc (every page and task is a user's or
// a group's) has no index of it, and no file: a search finds what an index
// over what its asker sees finds, whether the shared docs were never
// there, went, came back, or a start found their file or none.
func TestTheSharedPlaceWithoutDocsHasNoIndex(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob")
	doc := func(slug string, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: slug, Tokens: fixedTokens(words...)}
		d.Key = search.DocKey("test", slug, strings.Join(words, " "))
		return d
	}
	none := []*search.SearchDoc{
		doc(layouttest.Space("dev", "a"), "apple", "ocelotharp"), doc(layouttest.Space("dev", "b"), "apple", "pear", "pear"), doc(layouttest.Own("alice", "c"), "apple", "fig"),
	}
	with := slices.Concat([]*search.SearchDoc{doc("main/p1", "apple", "sharedword"), doc("main/p2", "pear", "sharedword", "plum")}, none)
	alice, bob := &sharedpkg.Req{User: access.AsUser("alice")}, &sharedpkg.Req{User: access.AsUser("bob")}
	sharedFile := wk.StatePath("index", "pages.idx")
	exists := func() bool { _, err := os.Stat(sharedFile); return err == nil }
	same := func(step string, c *search.IndexCache, docs []*search.SearchDoc, file bool) {
		t.Helper()
		for who, rq := range map[string]*sharedpkg.Req{"alice": alice, "bob": bob} {
			var visible []*search.SearchDoc
			for _, d := range docs {
				if wk.DocVisible(rq.User, d) {
					visible = append(visible, d)
				}
			}
			got, want := c.Get(wk.Search, rq, docs), wk.NewDocIndex(visible)
			if !slices.Equal(searchDocsOf(got), visible) {
				t.Errorf("%s, %s: the index is over %d docs, want %d", step, who, got.Count(), len(visible))
			}
			for _, q := range []string{"apple", "pear", "sharedword", "sharedwort", "ocelothar", "apple fig plum"} {
				if a, b := got.Search(q, 1000), want.Search(q, 1000); !slices.Equal(a, b) {
					t.Errorf("%s, %s, %q: %d hits, an index of what they see finds %d", step, who, q, len(a), len(b))
				}
			}
		}
		if exists() != file {
			t.Errorf("%s: the shared place's file is there: %v", step, exists())
		}
	}
	c := &search.IndexCache{File: "pages.idx"}
	same("no shared docs", c, none, false)
	same("a start, still none", &search.IndexCache{File: "pages.idx"}, none, false)
	c = &search.IndexCache{File: "pages.idx"}
	same("a start, shared docs come", c, with, true)
	same("they go", c, none, false)
	same("and come back", c, with, true)
	// A file left from before (an earlier Zonewiki wrote one for no docs
	// too) is no index of anything now: a start with it finds the same.
	same("a start with their file, the docs gone", &search.IndexCache{File: "pages.idx"}, none, true)
	same("a start with their file", &search.IndexCache{File: "pages.idx"}, with, true)
	if err := os.Remove(sharedFile); err != nil {
		t.Fatal(err)
	}
	same("a start without it", &search.IndexCache{File: "pages.idx"}, with, true)

	// The shared place's tasks have an index and a file of their own, and
	// neither where it has no task: the same of them, whatever its pages do.
	record := searchRecordMaker(t)
	task := func(id string, words ...string) *search.SearchDoc {
		d := &search.SearchDoc{Slug: taskfiles.DirName, Tk: record(id, taskmodel.SharedOwner(), ""), Tokens: fixedTokens(words...)}
		d.Key = search.DocKey("test", d.Slug, id, strings.Join(words, " "))
		return d
	}
	tasks := slices.Concat([]*search.SearchDoc{task("t1", "apple", "sharedword"), task("t2", "pear", "sharedword", "plum")}, none)
	both := slices.Concat(with[:2], tasks)
	tasksFile := wk.StatePath("index", "tasks-pages.idx")
	sameTasks := func(step string, c *search.IndexCache, docs []*search.SearchDoc, pagesFile, file bool) {
		t.Helper()
		same(step, c, docs, pagesFile)
		if _, err := os.Stat(tasksFile); (err == nil) != file {
			t.Errorf("%s: the shared place's tasks' file is there: %v", step, err == nil)
		}
		if p := c.Places[sharedTaskDocs]; (p != nil) != slices.ContainsFunc(docs, (*search.SearchDoc).IsTask) {
			t.Errorf("%s: the shared place's tasks are a place of the cache's: %v", step, p != nil)
		}
	}
	c = &search.IndexCache{File: "pages.idx"}
	sameTasks("shared pages, no shared task", c, with, true, false)
	sameTasks("the pages go", c, none, false, false)
	sameTasks("a start, still none", &search.IndexCache{File: "pages.idx"}, none, false, false)
	c = &search.IndexCache{File: "pages.idx"}
	sameTasks("a start, shared tasks come", c, tasks, false, true)
	sameTasks("they go", c, none, false, false)
	sameTasks("and come back", c, tasks, false, true)
	sameTasks("with pages", c, both, true, true)
	sameTasks("the tasks go, the pages stay", c, with, true, false)
	sameTasks("the tasks come back, the pages go", c, tasks, false, true)
	sameTasks("a start with their file, the tasks gone", &search.IndexCache{File: "pages.idx"}, none, false, true)
	sameTasks("a start with their file", &search.IndexCache{File: "pages.idx"}, tasks, false, true)
	if err := os.Remove(tasksFile); err != nil {
		t.Fatal(err)
	}
	sameTasks("a start without it", &search.IndexCache{File: "pages.idx"}, tasks, false, true)
}

// guideWiki: narrowedMain with the wiki's guide (wiki-guide pulling in
// notes/style, and a page of the space devs, which it can't), the top's
// AGENTS.md, a guide of the main space's folder (notes/AGENTS) and pages.
func guideWiki(t *testing.T) *searchWiki {
	t.Helper()
	wk := searchNarrowedMain(t)
	searchWriteSpace(t, wk, "devs", "members = @dev, frank:owns\n")
	for rel, text := range map[string]string{
		"main/wiki-guide.md": "# Guide\n\n@notes/style.md\n@../devs/x.md\n", "main/AGENTS.md": "# Top\n",
		"main/notes/style.md": "# Style\n", "main/notes/AGENTS.md": "# Notes\n", "main/notes/x.md": "# X\n", layouttest.Space("devs", "x.md"): "# Devs\n",
	} {
		p := wk.Cfg.Data + "/" + rel
		_ = os.MkdirAll(p[:strings.LastIndex(p, "/")], 0o777)
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk
}

// The search's docs are split by their places anew when what decides a
// place changes though no doc did: the users, the spaces' files, and the
// pages the wiki's guide pulls in. A page a line pulls in is searched as
// the guide's then, and as the main space's once the line is gone.
func TestTheSearchSplitsItsDocsAnewWhenThePlacesChange(t *testing.T) {
	searchOnDiskOnly(t, "what the wiki's guide pulls in is read from the guides' files on disk (access's GuideReading), not yet through the store")
	t.Parallel()
	wk := guideWiki(t)
	docs := wk.PageSearchDocs(nil)
	var c search.IndexCache
	placeOf := func() place.Place {
		c.View(wk.Search, docs, func(search.DocPlace) bool { return true })
		for p := range c.Places {
			for _, d := range c.View(wk.Search, docs, func(at search.DocPlace) bool { return at == p }).All() {
				if d.Slug == "main/notes/x" {
					return p.Place
				}
			}
		}
		return place.Place{Kind: place.OfNoOne}
	}
	before := placeOf()
	guide := "# Guide\n\n@notes/style.md\n@notes/x.md\n"
	searchByHand(t, wk, "main/wiki-guide.md", &guide)
	wk.ForgetGuideReadings([]string{filepath.Join(wk.WikiRoot(), "main", "wiki-guide.md")})
	if pulled := placeOf(); before != place.Everyone() || pulled != (place.Place{Kind: place.OfGuide}) {
		t.Errorf("main/notes/x, pulled into the guide, is searched in %+v (before: %+v)", pulled, before)
	}
	// The guide's docs, with the tasks a page of it names too, are read
	// by the searches of who is in the main space alone.
	for _, tasks := range []bool{false, true} {
		at := search.DocPlace{Place: place.Place{Kind: place.OfGuide}, Tasks: tasks}
		if at.SeenBy(wk.Search, access.AsUser("bob")) || !at.SeenBy(wk.Search, access.AsUser("alice")) {
			t.Errorf("the guide's docs (tasks: %v) are searched by bob, outside the main space, or not by alice", tasks)
		}
	}
}

// Sharing mode leaves a page out as soon as new settings make its tag one
// not for sharing: what content keeps of the old settings' noshare tags is
// forgotten when the new ones are taken (testSearch's settings hook, as the
// wiki's), though the page's file didn't change.
func TestSharingModeTakesUpANewNoshareTag(t *testing.T) {
	searchOnDiskOnly(t, "sharing mode judges a page by its file's path (IsNoshare asks SafePath), which a store with no files never gives")
	wk := testSearch(t, map[string]string{"main/garden": "---\ntags: [draft]\n---\n# Garden\n\nquillfeather beds\n"})
	rq := &sharedpkg.Req{Sharing: true}
	finds := func() bool {
		for _, d := range wk.Retrieve(rq, "quillfeather", 8, "", false) {
			if d.Slug == "main/garden" {
				return true
			}
		}
		return false
	}
	if !finds() {
		t.Fatal("sharing mode left out a page whose tag the settings don't name")
	}
	path := filepath.Join(t.TempDir(), "settings")
	if err := os.WriteFile(path, []byte("noshare = #noshare, #draft, secret/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	after, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.PutInEffect(after.WithSpaceBook(people.LoadSpaceBook(wk.StatePath(people.SpaceFilesDir), wk.Settings().Spaces())))()
	if finds() {
		t.Error("sharing mode still finds a page whose tag the new settings keep from sharing")
	}
}

// visitorSkips keeps from a visitor every page with a [[task:…]], one in a
// fenced block or inline code too (search puts the task's title there as
// well), and no page with only [[tasks: …]]: the meta entry's ForReaders,
// read on the text as it is, says what its TaskRefs said (C7b). Whoever
// signs in is never skipped.
func TestVisitorSkipsAPageWithATaskRefInCode(t *testing.T) {
	t.Parallel()
	pages := map[string]string{
		"main/both":   "# Both\n\n[[tasks: list=jam]] and [[task:a1b2c3d4]]\n",
		"main/fenced": "# Fenced\n\nNo task here.\n\n```\n[[task:a1b2c3d4]]\n```\n",
		"main/inline": "# Inline\n\n`[[task:a1b2c3d4]]`\n",
		"main/lists":  "# Lists\n\n[[tasks: list=jam]]\n\n```\n[[tasks: list=pantry]]\n```\n",
		"main/plain":  "# Plain\n\n[[task:abc]] is no ref.\n",
	}
	wk := testSearch(t, pages)
	wk.Cfg.Public = store.PublicView // a visitor finds the pages: what hides one is visitorSkips
	visitor, alice := &sharedpkg.Req{User: access.AsUser(store.Visitor)}, &sharedpkg.Req{User: access.AsUser("alice")}
	skips := func(rq *sharedpkg.Req, slug string) bool { return wk.HiddenDoc(rq, &search.SearchDoc{Slug: slug}) }
	for slug, text := range pages {
		if got, want := skips(visitor, slug), tasksyntax.TaskRefRE.MatchString(text); got != want {
			t.Errorf("%s: a visitor skips it: %v, want %v", slug, got, want)
		}
		if skips(alice, slug) || skips(nil, slug) {
			t.Errorf("%s: skipped for alice or Zonewiki", slug)
		}
	}
	if !skips(visitor, "main/fenced") {
		t.Error("a page whose only [[task:…]] is in a fenced block reaches a visitor")
	}
}
