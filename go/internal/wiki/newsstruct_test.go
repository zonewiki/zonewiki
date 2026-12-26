package wiki

import "testing"

// A wiki's news is made, NewWiki's and NewWikiIn's alike, with the
// channel its mails' loop is kicked by: a nil one would drop every
// kick unseen (a send on nil in a select with a default); two kicks
// wait as one. That it is on the wiki's Content:
// TestEveryLayerHoldsTheOneStore.
func TestAWikisNewsKicksWaitAsOne(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		if wk.News == nil {
			t.Fatalf("%s: the wiki has no news", when)
		}
		wk.newsHooks.KickDigests()
		wk.newsHooks.KickDigests()
		if !wk.newsHooks.Kicked() || wk.newsHooks.Kicked() {
			t.Errorf("%s: the wiki's news isn't kicked by a channel of one", when)
		}
	}
}
