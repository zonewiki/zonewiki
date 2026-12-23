package wiki

import (
	"reflect"
	"testing"
)

// TestEveryLayerHoldsTheOneStore: a wiki of NewWikiIn holds one store,
// NewIn's of its folder, and every layer reaches that one (assemble):
// content's shared part and its access layer, pages and tasks on that
// shared part, and search, news and spaces on that content; Wiki's
// fields Store, Shared, Access, Pages and Tasks are content's (Store and
// Access its shared part's; Store checked first, as the rest reads
// through it), and spaces holds the wiki's News
// (its unexported field news, read by reflection), no second one.
func TestEveryLayerHoldsTheOneStore(t *testing.T) {
	dir := t.TempDir()
	wk, err := NewWikiIn(dir, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	if err := wk.Store.StartFolder(wk.Store.Settings()); err != nil {
		t.Fatal(err)
	}
	st := wk.Content.Shared.Store
	if wk.Store != st {
		t.Fatalf("the wiki's field Store is %p, not the store its layers hold (%p): assemble sets it first", wk.Store, st)
	}
	if wk.Store.Cfg.Data != dir {
		t.Fatalf("the wiki's store is of %q, want NewIn's of %q", wk.Store.Cfg.Data, dir)
	}
	for name, same := range map[string]bool{
		"Store":          wk.Store == st,
		"Access":         wk.Content.Shared.Access.Store == st && wk.Access == wk.Shared.Access,
		"Shared":         wk.Shared == wk.Content.Shared && wk.Pages.Shared == wk.Shared && wk.Tasks.Shared == wk.Shared,
		"Pages":          wk.Pages.Shared.Store == st && wk.Pages == wk.Content.Pages,
		"Tasks":          wk.Tasks.Shared.Store == st && wk.Tasks == wk.Content.Tasks,
		"Search":         wk.Search.Content == wk.Content,
		"News":           wk.News.Content == wk.Content,
		"Spaces":         wk.Spaces.Content == wk.Content,
		"Spaces' News":   reflect.ValueOf(wk.Spaces).Elem().FieldByName("news").Pointer() == reflect.ValueOf(wk.News).Pointer(),
		"task files dir": wk.Access.TaskFiles.Root() == dir,
	} {
		if !same {
			t.Errorf("%s doesn't hold the wiki's one store, or isn't the wiki's own layer", name)
		}
	}
}
