package wiki

import "testing"

// A wiki's news is made on the wiki's own Content, NewWiki's and
// NewWikiIn's alike, so news reads the store NewWikiIn swaps in, and with
// the channel its mails' loop is kicked by: a nil one would drop every
// kick unseen (a send on nil in a select with a default); two kicks
// wait as one.
func TestAWikisNewsIsOnItsContent(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		if wk.News == nil {
			t.Fatalf("%s: the wiki has no news", when)
		}
		wk.News.KickDigests()
		wk.News.KickDigests()
		for what, wrong := range map[string]bool{
			"on the wiki's Content":      wk.News.Content != wk.Content,
			"on the wiki's Store":        wk.News.Store != wk.Content.Store,
			"kicked by a channel of one": !wk.News.Kicked() || wk.News.Kicked(),
		} {
			if wrong {
				t.Errorf("%s: the wiki's news isn't %s", when, what)
			}
		}
	}
}
