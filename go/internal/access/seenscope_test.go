package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// What the grep is told to read (SeenScope) holds no file user may not
// see: with users, the pages at the wiki's top that are no one's (a page
// named spaces; one named private or groups is the main space's) are left
// out of the top, as the folders of places they don't see are never
// named; before naming the same.
func TestGrepReadsNoPageAtTheTopNoOneSees(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"index": "# I\n", "private": "# P\n", "Groups": "# G\n", "spaces": "# S\n",
		place.OneStore.UserFolder("alice") + "/x": "# X\n", place.OneStore.UserFolder("bob") + "/y": "# Y\n", "notes/a": "# A\n"})
	if in, err := ac.SeenScope(AsUser("alice")); err != nil || in.Covers("spaces") || !in.Covers("index") {
		t.Errorf("not named yet: %v", err)
	}
	withUsers(t, ac, "alice", "bob")
	in, err := ac.SeenScope(AsUser("alice"))
	if err != nil {
		t.Fatal(err)
	}
	// A page named private or groups is the main space's, as index is.
	for rel, want := range map[string]bool{"index": true, "private": true, "Groups": true, "notes/a": true, place.OneStore.UserFolder("alice") + "/x": true,
		"spaces": false, place.OneStore.UserFolder("bob") + "/y": false, place.OneStore.SpaceFolder("x"): false} {
		if in.Covers(rel) != want {
			t.Errorf("%s: covered %v, want %v", rel, !want, want)
		}
	}
}

// Under SpaceStores the places whose pages user sees are the stores at
// the top they see (main, dev) and their own below ~ (SeenFolders), and
// the pages listed for them (SeenPagesStrict) are those of these alone,
// each store's top pages too: never attic's, nor ghost's; for a
// connection given only the main space, main's alone.
func TestSeenPagesStrictOnSpaceStores(t *testing.T) {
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
	pages, err := ac.SeenPagesStrict(alice)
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
	if pages, err := ac.SeenPagesStrict(narrowed); err != nil || len(pages) != 1 || pages[0].Slug != "main/page" {
		t.Errorf("for a connection given main alone: %v, %v", pages, err)
	}
}
