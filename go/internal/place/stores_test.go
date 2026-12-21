package place_test

import (
	"slices"
	"testing"

	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
)

// The store of a wiki rel under each layout (design-router 1.3): under
// OneStore every rel is the store ""'s as it is; under SpaceStores a
// space's folder is its store's, and what lies at the top, in spaces/,
// in a user's folder outside a space, or in a folder no space can be
// called is no one's.
func TestStoreOfReadsASpaceFromARelsNames(t *testing.T) {
	t.Parallel()
	type at struct {
		key, inner string
		ok         bool
	}
	none := at{}
	for _, c := range []struct {
		rel    string
		spaces at
	}{
		{"recipes/soup.md", at{"recipes", "soup.md", true}},
		{"main/recipes/soup.md", at{"main", "recipes/soup.md", true}},
		{"spaces/dev/idea.md", none},
		{"dev/idea.md", at{"dev", "idea.md", true}},
		{"dev/notes/deep/idea.md", at{"dev", "notes/deep/idea.md", true}},
		{"~/alice/home/x.md", at{"~/alice/home", "x.md", true}},
		{"~/alice/journal/x.md", at{"~/alice/journal", "x.md", true}},
		{"~/alice/journal/a/b.md", at{"~/alice/journal", "a/b.md", true}},
		{"~/alice/x.md", none},
		{"~/x.md", none},
		{"x.md", none},
		{"_tasks/open.json", none},
		{"_assets/logo.png", none},
		{"dev", none},
		{"~/alice/home", none},
		{"Dev/idea.md", none},
		{"~/Alice/home/x.md", none},
		{"~/alice/_assets/x.png", none},
		{"private/x.md", none},
		{"shared/x.md", none},
	} {
		if key, inner, ok := place.StoreOf(place.OneStore, c.rel); key != "" || inner != c.rel || !ok {
			t.Errorf("OneStore %q: %q, %q, %v; want the store \"\", the rel as it is", c.rel, key, inner, ok)
		}
		if key, inner, ok := place.StoreOf(place.SpaceStores, c.rel); (at{key, inner, ok}) != c.spaces {
			t.Errorf("SpaceStores %q: %q, %q, %v; want %+v", c.rel, key, inner, ok, c.spaces)
		}
	}
	if key, inner, ok := place.StoreOf(place.StoreLayout(99), "dev/a.md"); (at{key, inner, ok}) != none {
		t.Errorf("an unknown layout: %q, %q, %v; want no one's", key, inner, ok)
	}
	for _, key := range []string{"", "dev", "~/alice/home"} {
		if got := place.StoreFolder(key); got != key {
			t.Errorf("StoreFolder(%q): %q", key, got)
		}
	}
}

// A typed name's rel under each layout: under OneStore its slug
// (mdtext.ToSlug, unchanged); under SpaceStores the space's key as
// written (StoreOf) and the rest slugged, the whole slugged where its
// names are no space's (design-6b, Facts), and "" (refused) for a name

// StoreKeeps: under SpaceStores the .gitignore at a store's top, its
// history's, and nothing else (one deeper in the space, or at the
// wiki's top, outside every store, is content or no store's); under
// OneStore nothing, the wiki's top being no space's folder.
func TestStoreKeepsItsIgnoreFileAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		rel    string
		spaces bool
	}{
		{"dev/.gitignore", true},
		{"main/.gitignore", true},
		{"~/alice/journal/.gitignore", true},
		{"dev/notes/.gitignore", false},
		{"dev/gitignore", false},
		{"dev/idea.md", false},
		{".gitignore", false},
		{"spaces/.gitignore", false},
		{"~/alice/.gitignore", false},
	} {
		if got := place.StoreKeeps(place.SpaceStores, c.rel); got != c.spaces {
			t.Errorf("SpaceStores %s: %v, want %v", c.rel, got, c.spaces)
		}
		if place.StoreKeeps(place.OneStore, c.rel) {
			t.Errorf("OneStore %s: kept, want none", c.rel)
		}
	}
}

// led by "~" that is no private space's.
func TestSlugCutsTheSpaceKeyFirst(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"Tickets/BUG 1234", "spaces/~/Alice/Notes", "spaces/~Alice", "~/alice/home/My Page", "Main/X", ""} {
		if got, want := place.OneStore.Slug(name), mdtext.ToSlug(name); got != want {
			t.Errorf("OneStore.Slug(%q) = %q, want ToSlug's %q", name, got, want)
		}
	}
	for name, want := range map[string]string{
		"~/alice/home/My Page":  "~/alice/home/my-page",
		"~/alice/journal/A/B c": "~/alice/journal/a/b-c",
		"~/alice/home/../x":     "",
		"main/Tickets/BUG 1234": "main/tickets/bug-1234",
		"dev/x y":               "dev/x-y",
		"Dev/X":                 "dev/x",
		"~/Alice/home/x":        "",
		" ~/alice/home/x ":      "~/alice/home/x",
		"~/alice/home /x":       "",
		"~/zed":                 "",
		"~":                     "",
		"~alice/journal/x":      "",
		"~Alice/home/x":         "",
		" Dev/X":                "dev/x",
		"~/alice/home":          "~/alice/home",
		"dev/":                  "dev",
		"~/alice/home/..":       "",
		"Tickets/BUG 1234":      "tickets/bug-1234",
		"spaces/~/alice/home/x": "spaces/~/alice/home/x",
	} {
		if got := place.SpaceStores.Slug(name); got != want {
			t.Errorf("SpaceStores.Slug(%q) = %q, want %q", name, got, want)
		}
	}
}

// A typed name with a part that is "." or ".." (spaces trimmed) is
// refused under SpaceStores (""), never slugged into another page's name
// (ToSlug drops such a part: ops/../dev/diary would be ops/dev/diary);
// dots inside a part are no climb. OneStore slugs as it always did.
func TestSpaceStoresSlugRefusesAClimb(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ops/../dev/diary", "main/./a", "~/bob/home/../../alice/home/diary", " .. /a", "..", ".", "dev/x/ . ", "main/a/../../~/bob/home/x"} {
		if got := place.SpaceStores.Slug(name); got != "" {
			t.Errorf("SpaceStores.Slug(%q) = %q, want \"\" (refused)", name, got)
		}
		if !place.SpaceStores.Climbs(name) || place.OneStore.Climbs(name) {
			t.Errorf("Climbs(%q): SpaceStores %v, OneStore %v; want true, false", name, place.SpaceStores.Climbs(name), place.OneStore.Climbs(name))
		}
	}
	for name, want := range map[string]string{"main/a..b": "main/a-b", "main/...": "main", "dev/.x": "dev/x", "dev/": "dev"} {
		if got := place.SpaceStores.Slug(name); got != want {
			t.Errorf("SpaceStores.Slug(%q) = %q, want %q", name, got, want)
		}
		if place.SpaceStores.Climbs(name) {
			t.Errorf("SpaceStores.Climbs(%q): true, want false", name)
		}
	}
	for _, name := range []string{"ops/../dev/diary", "main/./a", " .. /a"} {
		if got, want := place.OneStore.Slug(name), mdtext.ToSlug(name); got != want {
			t.Errorf("OneStore.Slug(%q) = %q, want ToSlug's %q", name, got, want)
		}
	}
	if got := place.SpaceStores.PromotedSlug("ops/../dev", "N", ""); got != "" {
		t.Errorf("SpaceStores.PromotedSlug(ops/../dev) = %q, want \"\" (refused)", got)
	}
}

// Where a note moved into the wiki goes under each layout: under
// OneStore mdtext.PromotedSlug's answer, unchanged; under SpaceStores the
// folder's space key as written, the rest slugged.
func TestPromotedSlugCutsTheSpaceKeyFirst(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]string{{"Folder X", "My/Note", "2026-01-02"}, {"spaces/~/Alice/Notes", "n", ""}, {"", "n", ""}, {"a", "", ""}} {
		if got, want := place.OneStore.PromotedSlug(c[0], c[1], c[2]), mdtext.PromotedSlug(c[0], c[1], c[2]); got != want {
			t.Errorf("OneStore.PromotedSlug(%q) = %q, want mdtext's %q", c, got, want)
		}
	}
	for _, c := range [][4]string{
		{"~/alice/home", "My Note", "", "~/alice/home/my-note"},
		{"~/alice/journal/Sub F", "My/Note", "2026-01-02", "~/alice/journal/sub-f/2026-01-02_my-note"},
		{"dev", "N", "", "dev/n"},
		{"", "N", "", "n"},
		{"~/alice/home", "", "", ""},
		{"~/Alice/home", "N", "", ""},
	} {
		if got := place.SpaceStores.PromotedSlug(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("SpaceStores.PromotedSlug(%q, %q, %q) = %q, want %q", c[0], c[1], c[2], got, c[3])
		}
	}
}

// The words of a text that are a store's rels (design-4 4.1): by
// spelling, case folded, starting after any rune that cannot continue a
// name, at "~" or after "%2F" (overlapping where one starts inside
// another), a path's runes read as privateNameRE reads them (any
// script's letters), going on past a space as NameGoesOn says; a store's
// key alone with its slash, the old spelling under spaces/, %2F and a
// backslash count; a bare space name, "dev / plan" and a look-alike
// tilde do not; spellings found only as words of stores that may not
// exist are found as those.
func TestStoreWordsFindsEachStoresRels(t *testing.T) {
	t.Parallel()
	l := place.SpaceStores
	type w = [2]string // a word and its store's key
	for _, c := range []struct {
		text string
		want []w
	}{
		{"Move main/a.md to dev/b.md", []w{{"main/a.md", "main"}, {"dev/b.md", "dev"}}},
		{"Move ~/alice/home/x.md and ~/ALICE/Journal/y.md.", []w{
			{"~/alice/home/x.md", "~/alice/home"}, {"alice/home/x.md", "alice"}, {"home/x.md", "home"},
			{"~/ALICE/Journal/y.md", "~/alice/journal"}, {"ALICE/Journal/y.md", "alice"}, {"Journal/y.md", "journal"}}},
		{"~/\u212alaus/home/x", []w{{"~/\u212alaus/home/x", "~/klaus/home"}, {"\u212alaus/home/x", "klaus"}, {"home/x", "home"}}},
		{`See "dev/plan", (main/x), [dev/y]; done!`, []w{{"dev/plan", "dev"}, {"main/x", "main"}, {"dev/y", "dev"}}},
		{"‘dev/plan’: Dev/Plan?", []w{{"dev/plan", "dev"}, {"Dev/Plan", "dev"}}},
		{"update read/write now", []w{{"read/write now", "read"}}},
		{"[[/dev/plan]] [x](/main/y) ./dev/z", []w{{"dev/plan", "dev"}, {"main/y", "main"}, {"dev/z", "dev"}}},
		{"[[x|dev/plan]] |main/a| [[dev/b|B]]", []w{{"dev/plan", "dev"}, {"main/a", "main"}, {"dev/b", "dev"}}},
		{"**main/x**, _dev/y_, -dev/z, #dev/a, @dev/b", []w{{"main/x", "main"}, {"dev/y_", "dev"}, {"dev/z", "dev"}, {"dev/a", "dev"}, {"dev/b", "dev"}}},
		{"key=dev/plan, path:main/x, https://wiki.example/dev/y", []w{{"dev/plan", "dev"}, {"main/x", "main"}, {"example/dev/y", "example"}, {"dev/y", "dev"}}},
		{"—dev/plan, \u200bmain/x", []w{{"dev/plan", "dev"}, {"main/x", "main"}}},
		{"http://localhost/dev/plan", []w{{"localhost/dev/plan", "localhost"}, {"dev/plan", "dev"}}},
		{"Remove the space ~/alice/secret", []w{{"~/alice/secret", "~/alice/secret"}, {"alice/secret", "alice"}}},
		{"Move dev/ and main/ away", []w{{"dev/", "dev"}, {"main/ away", "main"}}},
		{"spaces/dev/x", []w{{"spaces/dev/x", "dev"}, {"dev/x", "dev"}}},
		{"spaces/~/alice/journal/x", []w{
			{"spaces/~/alice/journal/x", "~/alice/journal"}, {"~/alice/journal/x", "~/alice/journal"},
			{"alice/journal/x", "alice"}, {"journal/x", "journal"}}},
		{`dev%2Fplan, dev%2fplan, dev\plan`, []w{{"dev%2Fplan", "dev"}, {"dev%2fplan", "dev"}, {`dev\plan`, "dev"}}},
		{"～/alice/home/x", []w{{"alice/home/x", "alice"}, {"home/x", "home"}}},
		{"Moved...dev/secret, e.g.dev/x, foo.dev/plan", []w{{"dev/secret", "dev"}, {"dev/x", "dev"}, {"dev/plan", "dev"}}},
		{"Done.~/alice/secret/x, foo~/alice/secret/y", []w{
			{"~/alice/secret/x", "~/alice/secret"}, {"alice/secret/x", "alice"}, {"secret/x", "secret"},
			{"~/alice/secret/y", "~/alice/secret"}, {"alice/secret/y", "alice"}, {"secret/y", "secret"}}},
		{"[[Dev/Secret Plan]]", []w{{"Dev/Secret Plan]]", "dev"}}},
		{"Add dev/計画書, dev/Gehälter", []w{{"dev/計画書", "dev"}, {"dev/Gehälter", "dev"}}},
		{"Upload ~/alice/home/Arztbrief März.pdf to dev/x", []w{
			{"~/alice/home/Arztbrief März.pdf", "~/alice/home"}, {"alice/home/Arztbrief März.pdf", "alice"},
			{"home/Arztbrief März.pdf", "home"}, {"dev/x", "dev"}}},
		{"~/alice/secret is gone", []w{{"~/alice/secret is gone", "~/alice/secret"}, {"alice/secret is gone", "alice"}}},
		{"main%2Fdev%2Fplan", []w{{"main%2Fdev%2Fplan", "main"}, {"2Fdev%2Fplan", "2fdev"}, {"dev%2Fplan", "dev"}}},
		{"spaces/~alice/journal/x, spaces/~/alice/plan.md", []w{
			{"alice/journal/x", "alice"}, {"journal/x", "journal"}, {"alice/plan.md", "alice"}}},
		{"no rel here: dev, main, ~/alice, spaces/, index.md, dev / plan", nil},
		{"", nil},
	} {
		got := l.StoreWords(c.text)
		if len(got) != len(c.want) {
			t.Errorf("%q: got %v, want %v", c.text, got, c.want)
			continue
		}
		for i := range got {
			if (w{got[i].Word, got[i].Store}) != c.want[i] {
				t.Errorf("%q: word %d is %v, want %v", c.text, i, got[i], c.want[i])
			}
		}
	}
}

// A word says where it starts in the text and the rel it reads as, folded,
// "%2F" and a backslash read as "/", without "spaces/" or its last "/".
func TestStoreWordsSayWhereAndWhichRel(t *testing.T) {
	t.Parallel()
	got := place.SpaceStores.StoreWords(`Move Dev%2FPlan.md, spaces/main/x/ and ~/alice\home\y`)
	want := []place.StoreWord{
		{Word: "Dev%2FPlan.md", Store: "dev", At: 5, Rel: "dev/plan.md"},
		{Word: "spaces/main/x/", Store: "main", At: 20, Rel: "main/x"},
		{Word: "main/x/", Store: "main", At: 27, Rel: "main/x"},
		{Word: "x/", Store: "x", At: 32, Rel: "x"},
		{Word: `~/alice\home\y`, Store: "~/alice/home", At: 39, Rel: "~/alice/home/y"},
		{Word: `alice\home\y`, Store: "alice", At: 41, Rel: "alice/home/y"},
		{Word: `home\y`, Store: "home", At: 47, Rel: "home/y"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("word %d: %+v, want %+v", i, got[i], want[i])
		}
	}
}

// Under OneStore no word is a store's rel.
func TestStoreWordsNoneUnderOneStore(t *testing.T) {
	t.Parallel()
	if got := place.OneStore.StoreWords("Move main/a.md to dev/b.md and ~/alice/home/x"); got != nil {
		t.Errorf("OneStore found %v", got)
	}
}

// A text written in a store names another where a word of that store
// stands outside the paths of the store's own words: an own path read
// from within names nothing more, the same text after it does, also
// where the own word's name goes on over it.
func TestOtherStoresWordsJudgedWhereTheyStand(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, key string
		want      []string
	}{
		{"Move ~/alice/home/x to ~/alice/home/y", "~/alice/home", nil},
		{"Move ~/ALICE/Home/x", "~/alice/home", nil},
		{"Edit main/dev/plan", "main", nil},
		{"Edit spaces/main/x/", "main", nil},
		{"Edit main/dev/plan", "dev", []string{"main/dev/plan"}},
		{"Move main/a then dev/x", "main", []string{"dev/x"}},
		{"Edit main/dev/x and dev/x", "main", []string{"dev/x"}},
		{"Move main/a to ~/alice/home/x", "main", []string{"~/alice/home/x", "alice/home/x", "home/x"}},
		{"Move ~/alice/home/x", "~/alice/journal", []string{"~/alice/home/x", "alice/home/x", "home/x"}},
		{"Edit plan", "dev", nil},
	} {
		var got []string
		for _, w := range place.SpaceStores.OtherStoresWords(c.text, c.key) {
			got = append(got, w.Word)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q in %s: %q, want %q", c.text, c.key, got, c.want)
		}
	}
	if got := place.OneStore.OtherStoresWords("Move main/a to dev/b", "main"); got != nil {
		t.Errorf("OneStore found %v", got)
	}
}

// IsStoreKey: main, a made space's name and a user's space's folder are
// store keys; the top, the reserved, a user's folder, a path inside a
// store and a name in another case are not.
func TestIsStoreKeyNamesTheStoresFoldersAlone(t *testing.T) {
	for key, want := range map[string]bool{
		"main": true, "dev": true, "~/alice/home": true, "~/alice/journal": true,
		"": false, "spaces": false, "~": false, "~/alice": false, "Dev": false,
		"main/sub": false, "~/alice/home/x": false, "~/Alice/home": false, "dev/": false,
	} {
		if got := place.IsStoreKey(key); got != want {
			t.Errorf("IsStoreKey(%q) = %v, want %v", key, got, want)
		}
	}
}

// A wiki kept whole on SpaceStores' paths (SQLite's) keeps every rel a
// space holds in the one store "", the rel itself; a rel StoreOf gives
// no store is no one's there too.
func TestKeptWholeOf(t *testing.T) {
	for _, rel := range []string{"main/x", "~/a/home/x", "dev/x"} {
		if key, inner, ok := place.KeptWholeOf(place.SpaceStores, rel); !ok || key != "" || inner != rel {
			t.Errorf("KeptWholeOf(%q) = %q, %q, %v; want \"\", %q", rel, key, inner, ok, rel)
		}
	}
	for _, rel := range []string{"top.md", "~/a/home", "spaces/x", "~/A!/home/x", "main"} {
		if key, inner, ok := place.KeptWholeOf(place.SpaceStores, rel); ok {
			t.Errorf("KeptWholeOf(%q) = %q, %q; want no one's", rel, key, inner)
		}
	}
}
