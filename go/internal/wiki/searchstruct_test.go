package wiki

import "testing"

// A wiki's search is made, NewWiki's and NewWikiIn's alike, with its two
// indexes' file names: an IndexCache without one would keep its places'
// indexes in memory only. That it is on the wiki's Content:
// TestEveryLayerHoldsTheOneStore.
func TestAWikisSearchNamesItsIndexFiles(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		for what, wrong := range map[string]bool{
			"made":                    wk.Search == nil,
			"SearchIndexCache's File": wk.Search.SearchIndexCache.File != "pages.idx",
			"ChunkIndexCache's File":  wk.Search.ChunkIndexCache.File != "sections.idx",
		} {
			if wrong {
				t.Errorf("%s: the wiki's search isn't %s", when, what)
			}
		}
	}
}
