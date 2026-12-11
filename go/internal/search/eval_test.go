package search_test

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/pagefiles"
)

// The semantic index is read from the wiki's cache, written elsewhere.
func TestEvalNeverWritesTheWikisCache(t *testing.T) {
	t.Parallel()
	wk := searchEvalWiki(t)
	x := searchSemanticIndex(t, wk)
	live := x.CachePath
	dir := t.TempDir()
	x.CachePath = filepath.Join(dir, "embeddings.json")
	x.Sync()
	if pagefiles.Exists(live) || !pagefiles.Exists(x.CachePath) {
		t.Error("the wiki's cache was written")
	}
}
