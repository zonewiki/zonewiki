package content

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// undoVersionsAt: texts as an undo's door hands them on, each read as a
// version of the form alone (storage.ParseVersionAt: whether a store has
// it is the undo's to say); fails the test for one that isn't.
func undoVersionsAt(t *testing.T, texts ...string) []storage.VersionAt {
	t.Helper()
	out := make([]storage.VersionAt, len(texts))
	for i, text := range texts {
		v, ok := storage.ParseVersionAt(text)
		if !ok {
			t.Fatalf("%q: no version's form", text)
		}
		out[i] = v
	}
	return out
}

// versionAtMain: the versions shas (bare ids, as storeHead and storeLand
// give them) of the store r5History reads (the main space's on a wiki
// kept in a repository per space, "" on one kept whole), as an undo's
// door hands them on: id@main, or the id alone.
func versionAtMain(t *testing.T, cn *Content, shas ...string) []storage.VersionAt {
	t.Helper()
	texts := slices.Clone(shas)
	if cn.Layout() == place.SpaceStores {
		for i := range texts {
			texts[i] += "@" + place.MainSpaceName
		}
	}
	return undoVersionsAt(t, texts...)
}
