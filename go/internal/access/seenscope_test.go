package access

import (
	"slices"
	"testing"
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
