package wiki

import "testing"

// A wiki's search is made on the wiki's own Content, NewWiki's and
// NewWikiIn's alike, so search reads the store NewWikiIn swaps in, and
// with its two indexes' file names: an IndexCache without one would keep
// its places' indexes in memory only.
func TestAWikisSearchIsOnItsContent(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		for what, wrong := range map[string]bool{
			"made":                    wk.Search == nil,
			"on the wiki's Content":   wk.Search.Content != wk.Content,
			"on the wiki's Store":     wk.Search.Store != wk.Content.Store,
			"SearchIndexCache's File": wk.Search.SearchIndexCache.File != "pages.idx",
			"ChunkIndexCache's File":  wk.Search.ChunkIndexCache.File != "sections.idx",
		} {
			if wrong {
				t.Errorf("%s: the wiki's search isn't %s", when, what)
			}
		}
	}
}
