package content

// What content folds of a space's or user's folder name, as PlaceOf reads
// it (place.FoldName, B6.8f): a noshare folder and the folders a watch
// names take every spelling PlaceOf takes for theirs.

import (
	"path/filepath"
	"testing"
)

// A noshare folder hides each page PlaceOf reads as in it: spelt in
// another case, with the long s or the Kelvin sign too; and each that
// strings.ToLower reads as in it (the dotted capital I, spaces/kİln), as
// it did before: a name that is part of another stays out of it.
func TestNoshareFolderHidesEverySpellingPlaceOfReadsAsIt(t *testing.T) {
	cn := testContent(t, nil)
	cn.Settings().NoshareFolder = []string{"spaces/~/sam/", "spaces/kiln/"}
	for slug, in := range map[string]bool{"spaces/~/sam/x": true, "spaces/~/SAM/x": true, "spaces/~/ſam/x": true, "ſpaces/~/sam/x": true,
		"spaces/Kiln/x": true, "spaces/~/samuel/x": false, "spaces/~/ſamuel/x": false, "spaces/kİln/x": true} {
		if got := cn.inNoshareFolder(slug); got != in {
			t.Errorf("%s: in a noshare folder %v, want %v", slug, got, in)
		}
	}
}

// A watch names a folder in each spelling PlaceOf reads as it.
func TestWatchesUnderTakesEverySpellingPlaceOfReadsAsTheFolder(t *testing.T) {
	cn := testContent(t, nil)
	for text, under := range map[string]bool{
		`{"watch":{"spaces/ſhed/plan":1}}`:    true,
		`{"watch":{"ſpaces/shed":1}}`:         true,
		`{"seen":{"spaces/SHED/a":{"at":1}}}`: true,
		`{"watch":{"spaces/ſheds/plan":1}}`:   false,
		`{"watch":{"spaces/shİd/plan":1}}`:    false,
	} {
		nameHistoryWriteText(t, filepath.Join(cn.watchDir(), "bob.json"), text)
		if got := cn.WatchesUnder("spaces/shed", "shed#"); got != under {
			t.Errorf("%s: %v, want %v", text, got, under)
		}
	}
}
