package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// What the grep is told to read (SeenScope) holds no file user may not
// see: a file at the wiki's top, in no space's folder, is no one's, with
// users or not yet, nor is another user's or a space's she isn't in; a
// page of main named private, groups or spaces is the main space's.
func TestGrepReadsNoPageAtTheTopNoOneSees(t *testing.T) {
	accessOnDiskOnly(t, "SeenScope's folders are the stores', which SQLite's one store has none of")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# I\n", "main/private": "# P\n", "main/Groups": "# G\n", "main/spaces": "# S\n",
		"~/alice/home/x": "# X\n", "~/bob/home/y": "# Y\n", "main/notes/a": "# A\n"})
	if in, err := ac.SeenScope(AsUser("alice")); err != nil || in.Covers("spaces") || in.Covers("index") || !in.Covers("main/index") {
		t.Errorf("not named yet: %v", err)
	}
	withGroups(t, ac, nil, "alice", "bob:dev")
	in, err := ac.SeenScope(AsUser("alice"))
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]bool{"main/index": true, "main/private": true, "main/Groups": true, "main/spaces": true,
		"main/notes/a": true, "~/alice/home/x": true, "index": false, "spaces": false, "~/bob/home/y": false, "dev/x": false} {
		if in.Covers(rel) != want {
			t.Errorf("%s: covered %v, want %v", rel, !want, want)
		}
	}
}

// Where each space is a store, the places whose pages user sees are the stores at
// the top they see (main, dev) and their own below ~ (SeenFolders), and
// the pages listed for them (SeenPagesStrict) are those of these alone,
// each store's top pages too: never attic's, nor ghost's; for a
// connection given only the main space, main's alone.
func TestSeenPagesStrictAcrossStores(t *testing.T) {
	ac := listingsSpacedAccess(t)
	alice := AsUser("alice")
	folders, err := ac.SeenFolders(alice)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"main", "dev", "~/alice/home", "~/alice/journal"} {
		if !slices.Contains(folders, f) {
			t.Errorf("SeenFolders = %q, without %s", folders, f)
		}
	}
	pages, err := ac.SeenPagesStrict(alice, "")
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, p := range pages {
		slugs = append(slugs, p.Slug)
	}
	for slug, want := range map[string]bool{"main/page": true, "dev/page": true, "~/alice/home/page": true, "attic/page": false, "~/ghost/home/page": false} {
		if slices.Contains(slugs, slug) != want {
			t.Errorf("SeenPagesStrict = %q: %s listed %v, want %v", slugs, slug, !want, want)
		}
	}
	narrowed := alice.WithSpaces([]string{"main"})
	narrowed.NoPrivate = true
	if pages, err := ac.SeenPagesStrict(narrowed, ""); err != nil || len(pages) != 1 || pages[0].Slug != "main/page" {
		t.Errorf("for a connection given main alone: %v, %v", pages, err)
	}
}

// Where each space is a store, every page of a store whose place user sees is one
// they find, whatever its name (a page named spaces, a guide, one a guide
// pulls in): so SeenScope takes each such store whole, with no list of
// pages to leave out.
func TestSeenStoresHoldOnlyPagesFound(t *testing.T) {
	names := []string{"page", "spaces", "Spaces", "private", "Groups", "wiki-guide", "AGENTS", "CLAUDE", "index", "main", "dev", "pulled", "a/spaces", "a/AGENTS", "how to/b c"}
	ac := listingsSpacedAccess(t)
	for _, key := range listingsSpacedKeys {
		for _, name := range names {
			listingsSpacedWrite(t, ac, string(key)+"/"+name+".md", "# P\n\n@pulled.md\n")
		}
	}
	ac.Cfg.Public = store.PublicView
	if ac.PlaceOf("main/wiki-guide").Kind != place.OfGuide {
		t.Fatal("main/wiki-guide is no guide here")
	}
	alice := AsUser("alice")
	noPrivate := alice.WithSpaces([]string{"main"})
	noPrivate.NoPrivate = true
	for what, c := range map[string]struct {
		who    Asker
		stores int
	}{"alice": {alice, 4}, "bob": {AsUser("bob"), 1}, "dana": {AsUser("dana"), 1}, "vera": {AsUser("vera"), 1}, "carol, disabled": {AsUser("carol"), 0},
		"a visitor": {AsUser(store.Visitor), 1}, "main alone": {noPrivate, 1}, "dev and private": {alice.WithSpaces([]string{"dev"}), 3}} {
		pages, err := ac.SeenPagesStrict(c.who, "")
		if err != nil || len(pages) != c.stores*len(names) {
			t.Errorf("%s: %d pages, %v; want the %d of %d stores", what, len(pages), err, c.stores*len(names), c.stores)
		}
		for _, p := range pages {
			if !ac.CanFind(c.who, p.Slug) {
				t.Errorf("%s: %s is in the scope and not found", what, p.Slug)
			}
		}
	}
}
