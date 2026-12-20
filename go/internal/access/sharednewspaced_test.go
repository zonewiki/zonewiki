package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A new page opened from a link on a page of dev is offered at the shared
// page's name in dev's folder: "ideas" in spaces/dev under OneStore, and
// under SpaceStores main/ideas's name in main, dev/ideas, never
// dev/main/ideas. A rel that isn't main's by its exact clean names (the
// top, another case, an unclean one) is offered nothing.
func TestSharedNewOfferSpacedNamesInMain(t *testing.T) {
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store")
	}
	t.Parallel()
	one := spacesWiki(t)
	alice := AsUser("alice")
	if target, group := one.SharedNewOffer(alice, "ideas", "group:dev"); target != "spaces/dev/ideas" || group != "dev" {
		t.Errorf("OneStore: offered %q for %q", target, group)
	}
	ac := spacesWiki(t)
	for _, dir := range []string{"main", "dev", "~/alice/home"} { // each store's folder there
		mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, filepath.FromSlash(dir)), 0o777))
	}
	ac.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev", "~/alice/home"})
	if target, group := ac.SharedNewOffer(alice, "main/ideas", "group:dev"); target != "dev/ideas" || group != "dev" {
		t.Errorf("SpaceStores: offered %q for %q", target, group)
	}
	if target, _ := ac.SharedNewOffer(alice, "main/notes/ideas", "group:dev"); target != "dev/notes/ideas" {
		t.Errorf("SpaceStores: offered %q for main/notes/ideas", target)
	}
	for _, slug := range []string{"ideas", "Main/ideas", "MAIN/ideas", "main//ideas", "dev/../main/ideas", "main", "dev/ideas"} {
		if target, _ := ac.SharedNewOffer(alice, slug, "group:dev"); target != "" {
			t.Errorf("SpaceStores: offered %q for %q", target, slug)
		}
	}
}
