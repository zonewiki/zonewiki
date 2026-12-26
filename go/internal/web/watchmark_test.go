package web

import "testing"

// The 👁 after "Changed …" follows the page menu's watch state (watchMarkOf): the
// page itself before its folder, as the menu's Unwatch and Watched with
// folder/ say it; nothing where the reader may not watch, without a menu,
// or in the editor.
func TestWatchMarkOfFollowsTheMenu(t *testing.T) {
	t.Parallel()
	menu := func(watches, watching bool, by string) *pageMenuView {
		return &pageMenuView{Watches: watches, Watching: watching, WatchedBy: by}
	}
	for _, c := range []struct {
		name    string
		menu    *pageMenuView
		editing bool
		want    *watchMark
	}{
		{"the page", menu(true, true, ""), false, &watchMark{Slug: "p/x"}},
		{"the page, in a watched folder too", menu(true, true, "p"), false, &watchMark{Slug: "p/x"}},
		{"its folder", menu(true, false, "p"), false, &watchMark{Slug: "p/x", Folder: "p"}},
		{"not watched", menu(true, false, ""), false, nil},
		{"may not watch", menu(false, true, "p"), false, nil},
		{"no menu", nil, false, nil},
		{"the editor", menu(true, true, ""), true, nil},
	} {
		got := watchMarkOf(pageFrame{Slug: "p/x", Menu: c.menu, Editing: c.editing})
		if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}
