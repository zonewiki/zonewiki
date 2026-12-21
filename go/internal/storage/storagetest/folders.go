// The Folders contract's cases of what a folder holds (B6.2b3): a file
// deep in an uploads' or a hand-made "_" or "." folder holds something, in
// a space's folder and in a user's (each at the wiki's top), so both stores list the same spaces
// and users (settled point 4 of the B6.2 design: a folder holding only
// empty folders holds nothing, which the git store's own tests pin, as
// SQLite keeps no folder).

package storagetest

import (
	"context"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// contractFoldersHeld: Folders of the top and of the users' folder lists
// each folder whose only file lies deep in an _assets, _x or .x folder,
// or in a .git folder of its own (a repository a person put there).
func contractFoldersHeld(t *testing.T, ctx context.Context, make Maker) {
	sp := place.SpaceStores.SpaceFolder
	carol := place.SpaceStores.UserFolder("carol")
	st := make(t, Rules(), map[string]string{sp("up") + "/_assets/sub/a.png": "png", sp("hand") + "/_x/h.pdf": "pdf", sp("dot") + "/.x/y": "y",
		sp("repo") + "/.git/HEAD": "ref", carol + "/_assets/scan.png": "png"})
	for under, want := range map[string][]string{"": {sp("dot"), sp("hand"), sp("repo"), sp("up"), place.UserMark}, place.UserMark: {"~/carol"}, "~/carol": {carol}} {
		got, err := st.Folders(ctx, under)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
}
