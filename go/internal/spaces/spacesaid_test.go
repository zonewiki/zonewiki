package spaces

import (
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
)

// A space's name in a commit of its end is said as its store's key is
// spelled (spaceSaid), so the store-words rule reads it as the space's
// own store, never another's (OtherStoresWords): a private space
// "~alice/journal" as "~/alice/journal" (read as is, "alice/journal"
// would be the store "alice"'s); a made space as its folder.
func TestSpaceSaidInItsStoresSpelling(t *testing.T) {
	wk := testSpaces(t, map[string]string{"main/a": "# A\n"})
	for name, key := range map[string]string{"dev": "dev", "~alice/journal": "~/alice/journal"} {
		msg := commitwords.SpacePagesMovedOut.Say(wk.Spaces.spaceSaid(name))
		if other := place.SpaceStores.OtherStoresWords(msg, key); len(other) > 0 {
			t.Errorf("%q: %q names %v of other stores, want only %q's own", name, msg, other, key)
		}
	}
}
