// The Folders contract's cases of what a folder holds (B6.2b3): a file
// deep in an uploads' or a hand-made "_" or "." folder holds something, in
// a space's folder and in a user's, so both stores list the same spaces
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

// contractFoldersHeld: Folders under spaces and the users' folder lists
// each folder whose only file lies deep in an _assets, _x or .x folder,
// or in a .git folder of its own (a repository a person put there).
func contractFoldersHeld(t *testing.T, ctx context.Context, make Maker) {
	st := make(t, Rules(), map[string]string{place.OneStore.SpaceFolder("up") + "/_assets/sub/a.png": "png", place.OneStore.SpaceFolder("hand") + "/_x/h.pdf": "pdf", place.OneStore.SpaceFolder("dot") + "/.x/y": "y",
		place.OneStore.SpaceFolder("repo") + "/.git/HEAD": "ref", place.OneStore.UserFolder("carol") + "/_assets/scan.png": "png"})
	for under, want := range map[string][]string{place.SpacesDir: {place.OneStore.SpaceFolder("dot"), place.OneStore.SpaceFolder("hand"), place.OneStore.SpaceFolder("repo"), place.OneStore.SpaceFolder("up"), place.UsersDir}, place.UsersDir: {place.OneStore.UserFolder("carol")}} {
		got, err := st.Folders(ctx, under)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
}
