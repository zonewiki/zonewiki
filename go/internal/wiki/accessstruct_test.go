package wiki

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// The access layer works on the wiki's own store, never a second one or a
// copy: the store's locks, settings and drafts are one per wiki (NewWiki,
// NewAccess).
func TestTheAccessLayerHasTheWikisStore(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
		if wk.Access == nil || wk.Access.Store != wk.Store {
			t.Errorf("%s: the access layer's store isn't the wiki's", when)
		}
		if wk.Access.TaskFiles == nil || wk.Access.AuthCodes.ByHash == nil {
			t.Errorf("%s: NewAccess left the task store or the codes' map unmade", when)
		}
	}
}

// A task store without its catch-up or carry would read the missing one as
// nothing to catch up or carry (package taskfiles' own nil guards): NewAccess
// refuses to make one, as store.New refuses a nil hook.
func TestTheAccessLayerRefusesANilTaskStoreHook(t *testing.T) {
	st := NewWiki().Store
	catchUp, carry := func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, nil }
	for when, call := range map[string]func(){
		"no catch-up": func() { access.NewAccess(st, nil, carry) },
		"no carry":    func() { access.NewAccess(st, catchUp, nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: NewAccess made an access layer", when)
				}
			}()
			call()
		}()
	}
}
