package content

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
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

// versionAtMain: the versions shas (bare ids, as accesstest.Head and accesstest.Land
// give them) of the store accesstest.MainHistory reads (the main space's on a wiki
// kept in a repository per space, "" on one kept whole), as an undo's
// door hands them on: id@main, or the id alone.
func versionAtMain(t *testing.T, cn *Content, shas ...string) []storage.VersionAt {
	t.Helper()
	return versionAtOf(t, cn, place.MainSpaceName+"/x.md", shas...)
}

// versionAtOf: the versions shas of the store that keeps rel, as an
// undo's door hands them on (versionAtText).
func versionAtOf(t *testing.T, cn *Content, rel string, shas ...string) []storage.VersionAt {
	t.Helper()
	texts := make([]string, len(shas))
	for i, sha := range shas {
		texts[i] = versionAtText(t, cn, rel, sha)
	}
	return undoVersionsAt(t, texts...)
}

// versionAtText: the version sha of the store that keeps rel as a list
// door takes it: id@store on a wiki kept in a repository per space, the
// id alone on one kept whole.
func versionAtText(t testing.TB, cn *Content, rel, sha string) string {
	t.Helper()
	if !slices.Contains(cn.HistoryKeys(), place.MainSpaceName) { // one store keeps the wiki whole (SQLite)
		return sha
	}
	key, _ := r5StoreOf(t, cn, rel)
	return sha + "@" + key
}

// versionAtHead: the last version of the store that keeps rel, a bare id
// (accesstest.Head of main's store and of one that keeps the wiki whole, git's
// HEAD in any other).
func versionAtHead(t testing.TB, cn *Content, rel string) string {
	t.Helper()
	key, _ := r5StoreOf(t, cn, rel)
	if key == place.MainSpaceName || !slices.Contains(cn.HistoryKeys(), place.MainSpaceName) {
		return accesstest.Head(t, cn.Access)
	}
	r := storetest.GitIn(t, cn.Store, key, "rev-parse", "HEAD")
	if r.Code != 0 {
		t.Fatalf("the head of %s: %s", key, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}
