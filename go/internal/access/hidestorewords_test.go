package access

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A hand commit in main's store whose message names dev/plan, alice's
// ~/alice/journal/plan, a task's file and a main page: each reader is shown
// a name, and what follows it, only where its store is the wiki's and they read that place now
// (alice dev's and her own, bob and dana, an admin, main's alone, a
// visitor main's but the task's file, a connection narrowed to dev
// without private pages dev's alone); the first other name is said as what it is, and
// ends the message.
func TestHidePrivateNamesPerStoreReader(t *testing.T) {
	ac := placeSpacedAccess(t)
	msg := "Move dev/plan, ~/alice/journal/plan and main/_tasks/files/t1/scan.png to main/notes"
	devOnly := Less{NoPrivate: true, Spaces: &[]string{"dev"}}.Asker("alice")
	for _, c := range []struct {
		who  Asker
		want string
	}{
		{AsUser("alice"), msg},
		{AsUser("bob"), "Move a group's page"},
		{AsUser("dana"), "Move a group's page"},
		{AsUser(store.Visitor), "Move a group's page"},
		{devOnly, "Move dev/plan, a private page"},
	} {
		if got := ac.HideCommitNames(c.who, msg, nil); got != c.want {
			t.Errorf("%s: %q, want %q", c.who.Name, got, c.want)
		}
	}
}

// Where each space is a store, a word of a place the settings have is
// hidden from who reads every place too where it has no store (ops) or
// isn't a clean rel; a word overlapping a hidden one is hidden with it, as
// one; a store's key alone is shown as its home is; and "%2F" and a
// backslash are read as "/". A word that names no place reads as written,
// and is judged by each way it may be read before that: a user's mark
// however spelled, a path cleaned, an address without its scheme.
func TestHidePrivateNamesFailsClosed(t *testing.T) {
	ac := placeSpacedAccess(t)
	for msg, want := range map[string]string{
		"Edit ops/plan":                       "Edit a group's page",
		"Edit spaces/~alice/journal/x now":    "Edit spaces/~alice/journal/x now",
		"Edit (ops/).":                        "Edit (a group's page",
		"Edit x/~/alice/../bob/home/x":        "Edit a group's page",
		"Edit ~/alice/../bob/home/x":          "Edit a private page",
		"Edit ~//alice/home/x":                "Edit ~//alice/home/x",
		"Ask ~/ghost, ~/ghost/ and %7Eghost/": "Ask ~/ghost, ~/ghost/ and %7Eghost/",
		"Edit ~/ghost/journal":                "Edit a private page",
		"Fix and/or list (see main/y)":        "Fix and/or list (see main/y)",
		"Edit gone/Plan (x), 24/7":            "Edit gone/Plan (x), 24/7",
		"See zone.example/dev and 100%/x":     "See zone.example/dev and 100%/x",
		"See zone.example/ops.":               "See zone.a group's page",
		"Edit dev/../main/x":                  "Edit a group's page",
		"Edit main/dev/plan":                  "Edit main/dev/plan",
		"Move dev/ away":                      "Move dev/ away",
		"Edit dev%2Fplan":                     "Edit dev%2Fplan",
	} {
		if got := ac.HideCommitNames(AsUser("alice"), msg, nil); got != want {
			t.Errorf("alice: %q: %q, want %q", msg, got, want)
		}
	}
	for msg, want := range map[string]string{
		"Edit main/dev/plan to x":      "Edit a private page",
		"Move dev/ away":               "Move a group's page",
		"Edit dev%2Fplan":              "Edit a group's page",
		`Edit dev\plan`:                "Edit a group's page",
		"Edit ~/alice/home/a b.md":     "Edit a private page",
		"Edit main/x/dev/plan":         "Edit a private page",
		"Edit ~/alice/../bob/home/x":   "Edit a private page",
		"Edit %7E/alice/home/x":        "Edit a private page",
		"Edit %7E/alice":               "Edit a private page",
		"Edit ~//alice/home/x":         "Edit a private page",
		"Edit x/~//alice/home/y":       "Edit a group's page",
		"Edit gone/../dev/":            "Edit a group's page",
		"Fix and/or (see DEV/).":       "Fix and/or (see a group's page",
		"Fix and/or list, dev/plan":    "Fix a group's page",
		"See (zone.example/dev).":      "See (zone.a group's page",
		"See zone.example/x?space=dev": "See zone.a group's page",
		"Edit x/%64ev/plan":            "Edit a group's page",
		"Edit %257E/alice/home/x":      "Edit %a group's page",
		"Edit &#126;/alice/home/x":     "Edit &#126;/a group's page",
		"Edit x/%25252525257Ey/z":      "Edit a group's page",
		"Edit alice/home/x":            "Edit a group's page",
		"Edit ～/alice/journal/x":       "Edit ～/a group's page",
		"Ask alice/bob, ghost/home/x":  "Ask alice/bob, ghost/home/x",
		"Edit main/alice/home/x":       "Edit main/alice/home/x",
		"Edit main/a/dev":              "Edit main/a/dev",
		"Edit ~/alice and ~/bob":       "Edit a private page",
		"Edit ~/alice/home/notes/x":    "Edit a private page",
		"Move dev/a b/plan to main/x":  "Move a group's page",
		"Edit ~/alice/home/x\n\nWhy: dev/plan\nSource: ~/alice/journal/y": "Edit a private page\n\nWhy: a group's page\nSource: a private page",
	} {
		if got := ac.HideCommitNames(AsUser("bob"), msg, nil); got != want {
			t.Errorf("bob: %q: %q, want %q", msg, got, want)
		}
	}
	// A space's name is known by its file, whatever that says: its words are
	// written while no such space was ever there, hidden once it was made.
	for _, c := range []struct{ file, want string }{
		{"", "Edit Shed/plan (x)"}, {"members = alice:owns\n", "Edit a group's page"}, {"ended = yes\n", "Edit a group's page"},
		{"ended = erased\n", "Edit a group's page"}, {"what\n", "Edit a group's page"},
	} {
		if c.file != "" {
			writeSpaceFile(t, ac, "shed", c.file)
		}
		if got := ac.HideCommitNames(AsUser("bob"), "Edit Shed/plan (x)", nil); got != c.want {
			t.Errorf("shed's file %q: %q, want %q", c.file, got, c.want)
		}
	}
}

// Where each space is a store, a hidden file of a made space's store is said to be
// a group's page, a private space's a private page, a task's file as
// such: hiddenAs reads the layout, and the folders of a hidden file are
// those below its store's key (FoldersWithin).
func TestHiddenAsGroupPage(t *testing.T) {
	ac := placeSpacedAccess(t)
	for rel, want := range map[string]string{
		"dev/plan.md": "a group's page", "~/alice/journal/plan.md": "a private page", "main/x.md": "a private page",
		"dev/_tasks/files/t1/a.png": "a task's file", "spaces/dev/x": "a private page",
	} {
		if got := place.HiddenAs(rel); got != want {
			t.Errorf("hiddenAs(%q) = %q, want %q", rel, got, want)
		}
	}
	if got := ac.HideCommitNames(AsUser("bob"), "Move dev/a b/plan to main/x", []string{"dev/a b/plan.md"}); got != "Move a group's page to main/x" {
		t.Errorf("bob: %q", got)
	}
	// A place's own folder is no folder of the file's: its word hides it, with the rest.
	if got := ac.HideCommitNames(AsUser("bob"), "The group dev is called ops: dev/ is ops/", []string{"dev/a.md", "ops/a.md"}); got != "The group dev is called ops: a group's page" {
		t.Errorf("bob: the spaces' folders alone: %q", got)
	}
	if got := place.FoldersWithin("~/alice/journal/a/b.md"); len(got) != 1 || got[0] != "~/alice/journal/a/" {
		t.Errorf("FoldersWithin: %q", got)
	}
}

// A path one folder deep or more is shown to who reads it: the words of no
// store read again inside it ("a/b" in "main/a/b", "tasks/files/…" in
// "main/_tasks/files/…", "b/plan" in "dev/a b/plan") hide nothing; and a
// user's folder alone ("~/alice") is shown to its user, hidden from others.
func TestHidePrivateNamesNestedPathsShownToTheirReader(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, msg := range []string{
		"Edit main/a/b", "Edit main/notes/sub/page", "Edit ~/alice/home/notes/x", "Move dev/a b/plan to main/x",
		"Upload main/_tasks/files/t1/scan.png", "Edit ~/alice and ~/bob/",
	} {
		if got := ac.HideCommitNames(AsUser("alice"), msg, nil); got != msg && msg != "Edit ~/alice and ~/bob/" {
			t.Errorf("alice: %q: %q", msg, got)
		}
	}
	if got := ac.HideCommitNames(AsUser("alice"), "Edit ~/alice and ~/bob/", nil); got != "Edit ~/alice and a private page" {
		t.Errorf("alice: her folder and bob's: %q", got)
	}
	if got := ac.HideCommitNames(AsUser(store.Visitor), "Edit ~/alice", nil); got != "Edit a private page" {
		t.Errorf("a visitor: %q", got)
	}
}

// Where the wiki's list of stores names none of the spaces' (a wiki
// whose stores aren't set reads as the one store "", as one whose store
// can't be opened does), or the spaces' files can't be told, every word is
// hidden, from who reads every place too: any may name a space.
func TestHidePrivateNamesStoresUnlistedHidesAll(t *testing.T) {
	ac := placeSpacedAccess(t)
	ac.SplitStores(nil)
	if keys := ac.HistoryKeys(); slices.Contains(keys, "dev") {
		t.Fatalf("the stores are listed: %q", keys)
	}
	hidesAll := func(when string) {
		t.Helper()
		for msg, want := range map[string]string{
			"Move dev/plan to main/x": "Move a group's page", "Fix and/or list": "Fix a group's page", "See https://h/x": "See https://a group's page",
		} {
			if got := ac.HideCommitNames(AsUser("alice"), msg, nil); got != want {
				t.Errorf("%s: %q: %q, want %q", when, msg, got, want)
			}
		}
	}
	hidesAll("no store told")
	ac = placeSpacedAccess(t)
	ac.Current.Store(ac.Settings().WithSpaceBook(nil))
	hidesAll("the spaces' files untold")
}

// A Source trailer is read per reader in a store per space as a message is
// (HideSourceNames): a URL from outside, whose host and path are words of
// no store, is shown whole; a store's word in a URL is judged as anywhere
// ("https://host/dev/plan" shown to alice, in dev, hidden from bob, a
// visitor and a connection narrowed to main, the whole URL hidden: its
// host and path may hold more of the place), a user's folder in one too;
// a word of a space with no store standing alone still hides.
func TestHideSourceNamesPerStoreReader(t *testing.T) {
	ac := placeSpacedAccess(t)
	mainOnly := Less{Spaces: &[]string{"main"}}.Asker("alice")
	for _, src := range []string{"https://en.wikipedia.org/wiki/Foo", "a mail from Bob", "http://example.com/a/b?c=d/e", "https://host/main/notes"} {
		for _, who := range []Asker{AsUser("alice"), AsUser("bob"), AsUser(store.Visitor), mainOnly} {
			if got := ac.HideSourceNames(who, src); got != src {
				t.Errorf("%s: %q: %q", who.Name, src, got)
			}
		}
	}
	for src, want := range map[string]string{
		"https://host/dev/plan":               "https://a group's page",
		"https://host/spaces/dev/plan":        "https://a group's page",
		"see https://host/~/alice/journal/x":  "see https://a private page",
		"https://host/x/~/alice and dev/plan": "https://a private page",
		"ops/plan":                            "a group's page",
	} {
		if got := ac.HideSourceNames(AsUser("bob"), src); got != want {
			t.Errorf("bob: %q: %q, want %q", src, got, want)
		}
		if got := ac.HideSourceNames(AsUser(store.Visitor), src); got != want {
			t.Errorf("a visitor: %q: %q, want %q", src, got, want)
		}
	}
	for src, want := range map[string]string{
		"https://host/dev/plan":               "https://host/dev/plan",
		"see https://host/~/alice/journal/x":  "see https://host/~/alice/journal/x",
		"https://host/x/~/alice and dev/plan": "https://host/x/~/alice and dev/plan",
	} {
		if got := ac.HideSourceNames(AsUser("alice"), src); got != want {
			t.Errorf("alice: %q: %q, want %q", src, got, want)
		}
	}
	if got := ac.HideSourceNames(mainOnly, "https://host/dev/plan"); got != "https://a group's page" {
		t.Errorf("alice narrowed to main: %q", got)
	}
}

// A user's folder named inside a shown word is judged by its place as
// anywhere ("main/x/~/alice" hides from bob; "~/ghost" is no one's and
// reads as written), not taken for a word of no store; a
// user's own folder written with its "/" ("~/alice/") is shown to her;
// the old spelling "spaces/~/bob" and "%7E/alice/…" are hidden whole, as
// "a private page".
func TestHidePrivateNamesUserFoldersJudgedWhereverTheyLie(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, c := range []struct{ who, msg, want string }{
		{"bob", "Edit main/x/~/alice", "Edit a private page"},
		{"bob", "Edit main/x~/alice", "Edit a private page"},
		{"alice", "Edit main/x/~/alice", "Edit main/x/~/alice"},
		{"alice", "Edit main/x/~/ghost", "Edit main/x/~/ghost"},
		{"alice", "Edit ~/alice/", "Edit ~/alice/"},
		{"alice", "Edit ~/alice/.", "Edit ~/alice/."},
		{"bob", "Edit ~/alice/.x", "Edit a private page"},
		{"bob", "Edit ~/alice/", "Edit a private page"},
		{"alice", "Edit spaces/~/bob", "Edit a private page"},
		{"bob", "Edit spaces/~/bob", "Edit spaces/~/bob"},
		{"alice", "Edit Spaces/~/bob/", "Edit a private page"},
		{"bob", "Edit main/x/%7E/alice/journal/s", "Edit main/x/a private page"},
	} {
		if got := ac.HideCommitNames(AsUser(c.who), c.msg, nil); got != c.want {
			t.Errorf("%s: %q: %q, want %q", c.who, c.msg, got, c.want)
		}
	}
}

// Inside a URL the wiki's own address forms, percent-decoded, are read
// as words of their store or user and judged so (review 1 of 4b2, H1):
// an upload of alice's private space, "%7E" for "~", "~alice" and a
// segment naming a store alone hide the whole URL from bob and a visitor,
// as Source and in a message, and are shown to alice, who reads them.
func TestHideSourceNamesWikiAddressesInURLs(t *testing.T) {
	ac := placeSpacedAccess(t)
	for src, as := range map[string]string{
		"https://zone.example/uploads/~alice/journal/secret-plan.pdf": "a private page",
		"https://zone.example/uploads/~alice/secret.pdf":              "a private page",
		"https://zone.example/uploads/%7Ealice/journal/x.pdf":         "a private page",
		"https://zone.example/%7E/alice/journal/secret":               "a private page",
		"https://zone.example/x/%7E/alice/journal/secret":             "a private page",
		"https://zone.example/x/%257E/alice/journal/secret":           "a private page",
		"https://h/~/alice/x":                                         "a private page",
		"https://h/~alice":                                            "a private page",
		"https://zone.example/uploads/dev/x.png":                      "a group's page",
		"https://h/dev":                                               "a group's page",
		"https://h/x?space=DEV":                                       "a group's page",
	} {
		scheme, _, _ := strings.Cut(src, "://")
		for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor)} {
			if got, want := ac.HideSourceNames(who, src), scheme+"://"+as; got != want {
				t.Errorf("%s: Source %q: %q, want %q", who.Name, src, got, want)
			}
			if got, want := ac.HideCommitNames(who, "Edit "+src, nil), "Edit "+scheme+"://"+as; got != want {
				t.Errorf("%s: message %q: %q, want %q", who.Name, src, got, want)
			}
		}
		if got := ac.HideSourceNames(AsUser("alice"), src); got != src {
			t.Errorf("alice: %q: %q", src, got)
		}
	}
	if got := ac.HideSourceNames(AsUser("alice"), "https://h/~bob/x"); got != "https://a private page" {
		t.Errorf("alice: bob's folder: %q", got)
	}
}

// Where the stores can't be told (the list names none of the spaces'),
// a URL is hidden as any other text is, a URL from outside too (review 1
// of 4b2, M1).
func TestHideSourceNamesStoresUnlistedHidesURLs(t *testing.T) {
	accessOnDiskOnly(t, "stores that can't be told: SQLite's one store always is")
	ac := placeSpacedAccess(t)
	ac.SplitStores(nil)
	for _, src := range []string{"https://h/dev/plan", "https://h/~/alice/journal/x", "https://en.wikipedia.org/wiki/Foo"} {
		if got := ac.HideSourceNames(AsUser("alice"), src); got == src || strings.Contains(got, "/wiki/") || strings.Contains(got, "plan") || strings.Contains(got, "journal") {
			t.Errorf("%q: %q", src, got)
		}
	}
}

// A URL ends at a space, a no-break or other Unicode space too (review 3
// of 4b2): a folder or a word named after it is judged on its
// own, not hidden with the URL's words or shown as one of them; a "://"
// with no scheme before it starts no URL, its words judged as anywhere.
func TestHideSourceNamesURLEndsAtASpace(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, c := range []struct{ who, src, want string }{
		{"alice", "https://h/x ~/alice", "https://h/x ~/alice"},
		{"bob", "https://h/x ~/alice", "https://h/x a private page"},
		{"bob", "https://h/x\u00a0ops/plan", "https://h/x\u00a0a group's page"},
		{"bob", "https://h/x\u3000alice/journal/x", "https://h/x\u3000a group's page"},
		{"bob", "https://h/\u00a0dev", "https://h/\u00a0dev"},
		{"bob", "://dev/plan", "://a group's page"},
		{"bob", "1://dev/plan", "1://a group's page"},
		{"bob", "see ://h/x/y", "see ://h/x/y"},
	} {
		if got := ac.HideSourceNames(AsUser(c.who), c.src); got != c.want {
			t.Errorf("%s: %q: %q, want %q", c.who, c.src, got, c.want)
		}
	}
	if spans := place.URLSpans("://dev/plan 1://x"); len(spans) != 0 {
		t.Errorf("URLs without a scheme: %v", spans)
	}
}

// Inside a URL a segment is a run of the runes a space's or user's name
// may hold: whatever else ends the URL in its text (markdown's ")", "<…>",
// "&gt;", a sentence's "." or ",", quotes) separates,
// so a space's name as the last segment is still judged (review 2 of
// 4b2, F1): hidden from bob and a visitor, shown to alice, who reads dev.
func TestHideSourceNamesURLSegmentsEndAtNoNameRune(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, c := range []struct{ src, want string }{
		{"[x](https://h/dev)", "[x](https://a group's page"},
		{"<https://h/dev>", "<https://a group's page"},
		{"&lt;https://h/dev&gt;", "&lt;https://a group's page"},
		{"https://h/dev)", "https://a group's page"},
		{"https://h/dev.", "https://a group's page"},
		{"https://h/dev,", "https://a group's page"},
		{`"https://h/dev"`, `"https://a group's page`},
		{"https://h/dev*", "https://a group's page"},
		{"https://h/`dev`", "https://a group's page"},
		{"https://h/~alice).", "https://a private page"},
	} {
		for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor)} {
			if got := ac.HideSourceNames(who, c.src); got != c.want {
				t.Errorf("%s: Source %q: %q, want %q", who.Name, c.src, got, c.want)
			}
			if got := ac.HideCommitNames(who, "Edit "+c.src, nil); got != "Edit "+c.want {
				t.Errorf("%s: message %q: %q, want %q", who.Name, c.src, got, "Edit "+c.want)
			}
		}
		if got := ac.HideSourceNames(AsUser("alice"), c.src); got != c.src {
			t.Errorf("alice: %q: %q", c.src, got)
		}
	}
	for _, src := range []string{"https://h/devx", "https://h/x-dev", "https://h/ｄｅｖ/plan"} {
		if got := ac.HideSourceNames(AsUser("bob"), src); got != src {
			t.Errorf("bob: no space's name: %q: %q", src, got)
		}
	}
}

// A space the settings have but the store list doesn't (the test wiki's
// ops) is judged inside a URL as outside one, by seesStoreWord: hidden
// from everyone, as "ops/plan" is (review 2 of 4b2, F2).
func TestHideSourceNamesURLSpaceWithoutStore(t *testing.T) {
	ac := placeSpacedAccess(t)
	for _, src := range []string{"https://h/ops/plan", "https://h/ops", "https://h/x?space=OPS"} {
		for _, who := range []Asker{AsUser("alice"), AsUser("bob"), AsUser(store.Visitor)} {
			if got := ac.HideSourceNames(who, src); got != "https://a group's page" {
				t.Errorf("%s: %q: %q", who.Name, src, got)
			}
		}
	}
}

// Text still holding an escape after place's PercentDecoded rounds is hidden
// whole, from its own reader too (review 2 of 4b2, F3): no address the
// wiki serves is encoded so often.
func TestHideSourceNamesURLEncodedTooOften(t *testing.T) {
	ac := placeSpacedAccess(t)
	src := "https://h/%25252525257E/alice/journal/secret"
	for _, who := range []Asker{AsUser("alice"), AsUser("bob"), AsUser(store.Visitor)} {
		if got := ac.HideSourceNames(who, src); got != "https://a private page" {
			t.Errorf("%s: %q", who.Name, got)
		}
	}
}

// A URL is read with its HTML character references decoded as its
// percent escapes are, as markdown reads a link's address ("&#126;" is
// "~"): alice's private space named so is hidden from bob and a visitor,
// shown to alice; "&amp;" between a query's parts names nothing (review 3
// of 4b2).
func TestHideSourceNamesURLCharacterReferences(t *testing.T) {
	// Its stores on disk, as "&#126;" holds a "#": with a store that can't
	// be read no list's name is told, and every source with one is hidden.
	ac := spacesWiki(t)
	putTestFile(t, ac, "~/alice/journal/x.md", "# X\n")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for _, c := range []struct{ src, want string }{
		{"[x](https://h/&#126;alice/journal)", "[x](https://a private page"},
		{"https://h/&#x7E;alice/journal/x", "https://a private page"},
		{"https://h/&tilde;/alice/journal", "https://h/&tilde;/alice/journal"},
		{"https://h/%26%23126;alice/journal", "https://a private page"},
		{"https://h/x?a=1&amp;b=2", "https://h/x?a=1&amp;b=2"},
	} {
		for _, who := range []Asker{AsUser("bob"), AsUser(store.Visitor)} {
			if got := ac.HideSourceNames(who, c.src); got != c.want {
				t.Errorf("%s: %q: %q, want %q", who.Name, c.src, got, c.want)
			}
		}
		if got := ac.HideSourceNames(AsUser("alice"), c.src); got != c.src {
			t.Errorf("alice: %q: %q", c.src, got)
		}
	}
}

// One rule names a hidden name on both sides: what a summary landing in
// dev's store keeps of another place (place.HideOtherStores
// judging by the settings' places, people's Names, as store's land does:
// the write side) is what the read side shows a reader who sees dev alone
// (a connection narrowed to it), each path form and URL alike: a space
// made but not written yet (ops), a path read cleaned, one inside dev's
// own, a user's folder alone. A word of no place the settings name
// ("client/server", "~/ghost", a trailer's "claude/web") lands as
// written, and the read side shows it as it shows the summary itself.
func TestHiddenAsOneRule(t *testing.T) {
	ac := placeSpacedAccess(t)
	writeSpace(t, ac, "ops", "title = Ops\n") // listed, no store
	ac.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/home", "~/alice/journal"})
	devOnly := Less{NoPrivate: true, Spaces: &[]string{"dev"}}.Asker("alice")
	mainOnly := Less{NoPrivate: true, Spaces: &[]string{place.MainSpaceName}}.Asker("alice")
	names := func(k string) bool { return ac.Settings().Names(k) }
	for _, c := range []struct{ key, msg, written string }{
		{"dev", "Edit dev/plan from main/x/../../dev/y", ""},
		{"main", "Edit main/plan from dev/../../main/x", ""},
		{"dev", "Edit dev/plan, ask ~/Bob and ~/BOB/", ""},
		{"dev", "Edit dev/plan from %7Ealice/home/x and ~//alice/home/y", ""},
		{"dev", "Edit dev/plan from ~/./alice/home/x", ""},
		{"main", "Edit main/plan from ~/dev/plan, ~dev/x, %7Edev/y, spaces/~/dev/z and ~/ops/w", ""},
		{"dev", "Edit dev/plan from ~/alice/journal/plan", ""},
		{"dev", "Edit dev/plan from %7E/alice/journal/plan and spaces/~/alice/journal/x", ""},
		{"dev", "Edit dev/plan, main/notes and main/_tasks/files/t1/scan.png", ""},
		{"dev", "Edit dev/plan\n\nAssistant: claude\nSource: https://h/~alice/journal/x", ""},
		{"dev", "Edit dev/plan from ops/plan and https://h/ops/plan", ""},
		{"dev", "Edit dev/plan from dev/../main/x", ""},
		{"dev", "Edit dev/plan from dev/notes/~/alice/home/salary", ""},
		{"dev", "Edit dev/plan, ask ~/bob", ""},
		{"dev", "Edit dev/plan\n\nAssistant: claude/web\nSource: https://en.wikipedia.org/wiki/x", "="},
		{"dev", "Fix client/server bug and/or TCP/IP", "="},
		{"dev", "Edit dev/plan, ask ~/ghost", "="},
	} {
		reader := devOnly
		if c.key == place.MainSpaceName {
			reader = mainOnly
		}
		written, _ := place.HideOtherStores(c.msg, c.key, nil, names)
		read := ac.HideCommitNames(reader, c.msg, nil)
		if c.written == "=" && written != c.msg || c.written == "" && (written != read || written == c.msg) {
			t.Errorf("%q: written %q, read %q", c.msg, written, read)
		}
		if again := ac.HideCommitNames(reader, written, nil); again != read {
			t.Errorf("%q: written %q read as %q, the summary as %q", c.msg, written, again, read)
		}
	}
}

// A URL into the main space where main has no store yet is shown to who
// reads main, as before the settings named main, and hidden from who
// doesn't (a connection narrowed to dev).
func TestHideURLIntoMainWithoutStore(t *testing.T) {
	ac := placeSpacedAccess(t)
	ac.SplitStores([]storage.StoreKey{"dev", "~/alice/home", "~/alice/journal"})
	msg := "Edit dev/plan\n\nSource: https://h/main/x"
	if got := ac.HideCommitNames(AsUser("alice"), msg, nil); got != msg {
		t.Errorf("main's reader: %q", got)
	}
	devOnly := Less{NoPrivate: true, Spaces: &[]string{"dev"}}.Asker("alice")
	if got := ac.HideCommitNames(devOnly, msg, nil); strings.Contains(got, "main") {
		t.Errorf("dev's reader: %q", got)
	}
}

// What the message or the Source of a commit names of a space its reader
// isn't in is hidden where it is a page's path (hideStoreWords), and reads
// as written where it is a list's name, in either store; the space's owner
// reads all of it as written.
func TestAMessageAndASourceNameNoUnseenSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	message := func(who Asker, text string) string { return ac.HideCommitNames(who, text, nil) }
	source := func(who Asker, text string) string { return ac.HideSourceNames(who, text) }
	for _, c := range []struct {
		what       string
		read       func(Asker, string) string
		text, want string
	}{
		{"message", message, "Edit frsh/plan", "Edit a group's page"},
		{"message", message, "Rename #newplan to x", "Rename #newplan to x"},
		{"source", source, "see frsh/plan", "see a group's page"},
		{"source", source, "the tasks of #newplan", "the tasks of #newplan"},
	} {
		if got := c.read(AsUser("outsider"), c.text); got != c.want {
			t.Errorf("%s %q to an outsider: %q, want %q", c.what, c.text, got, c.want)
		}
		if got := c.read(AsUser("owner"), c.text); got != c.text {
			t.Errorf("%s %q to the owner: %q", c.what, c.text, got)
		}
	}
}
