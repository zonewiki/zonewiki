package pagefiles

import (
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// A task embed ([[tasks: …]], [[task:…]], any case, spaced) names no
// page, so a page's targets hold no rel of it, under either layout: no
// page named "tasks list=todo" has the page among its backlinks.
func TestPageLinkTargetsLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	text := "[[tasks: list=todo]] [[task:abc]] [[ Tasks: List=Todo |x]] [[TASK: d]] [[plan]]"
	for _, c := range []struct {
		layout place.StoreLayout
		page   string
		want   []string
	}{
		{place.OneStore, "notes/p", []string{"plan"}},
		{place.SpaceStores, "dev/p", []string{"dev/plan"}},
	} {
		f, _ := place.FromPage(c.layout, c.page)
		if got := slices.Sorted(maps.Keys(PageLinkTargets(text, f))); !slices.Equal(got, c.want) {
			t.Errorf("from %s: %q; want %q", c.page, got, c.want)
		}
	}
}
