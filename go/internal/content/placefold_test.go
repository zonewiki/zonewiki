package content

// What content folds of a space's or user's folder name, as PlaceOf reads
// it (place.FoldName, B6.8f): a noshare folder and the folders a watch
// names take every spelling PlaceOf takes for theirs.

import (
	"path/filepath"
	"testing"
)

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
		nameHistoryWriteText(t, filepath.Join(cn.WatchDir(), "bob.json"), text)
		if got := cn.WatchesUnder("spaces/shed", "shed#"); got != under {
			t.Errorf("%s: %v, want %v", text, got, under)
		}
	}
}
