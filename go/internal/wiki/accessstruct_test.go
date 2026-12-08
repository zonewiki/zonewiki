package wiki

import "testing"

// The access layer works on the wiki's own store, never a second one or a
// copy: the store's locks, settings and drafts are one per wiki (NewWiki,
// newAccess).
func TestTheAccessLayerHasTheWikisStore(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		if wk.Access == nil || wk.Access.Store != wk.Store {
			t.Errorf("%s: the access layer's store isn't the wiki's", when)
		}
		if wk.TaskFiles == nil || wk.AuthCodes.ByHash == nil {
			t.Errorf("%s: newAccess left the task store or the codes' map unmade", when)
		}
	}
}
