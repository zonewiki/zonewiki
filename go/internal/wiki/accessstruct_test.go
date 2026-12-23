package wiki

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// NewAccess makes the access layer's task store and the codes' map, for
// NewWiki's and NewWikiIn's wiki alike. That it works on the wiki's own
// store: TestEveryLayerHoldsTheOneStore.
func TestTheAccessLayerIsMadeWhole(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		wk := made()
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
