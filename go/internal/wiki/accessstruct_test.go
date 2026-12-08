package wiki

import (
	"testing"
	"zonewiki/internal/taskfiles"
)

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

// A task store without its catch-up or carry would read the missing one as
// nothing to catch up or carry (package taskfiles' own nil guards): newAccess
// refuses to make one, as store.New refuses a nil hook.
func TestTheAccessLayerRefusesANilTaskStoreHook(t *testing.T) {
	st := NewWiki().Store
	catchUp, carry := func([]string) {}, func([]taskfiles.Moved) []string { return nil }
	for when, call := range map[string]func(){
		"no catch-up": func() { newAccess(st, nil, carry) },
		"no carry":    func() { newAccess(st, catchUp, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: newAccess made an access layer", when)
				}
			}()
			call()
		}()
	}
}
