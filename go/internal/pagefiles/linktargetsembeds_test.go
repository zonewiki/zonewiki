package pagefiles

import (
	"maps"
	"regexp"
	"slices"
	"testing"

	"zonewiki/internal/embeds"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"
)

// linkTargetsEmbedsKind: a kind of the tasks' patterns (the tasks' own
// kinds are above pagefiles).
type linkTargetsEmbedsKind struct{ re *regexp.Regexp }

func (k linkTargetsEmbedsKind) Name() string                            { return k.re.String() }
func (k linkTargetsEmbedsKind) Pattern() *regexp.Regexp                 { return k.re }
func (linkTargetsEmbedsKind) Refs(string) []embeds.Ref                  { return nil }
func (linkTargetsEmbedsKind) Rewrite(text string, _ embeds.Move) string { return text }
func (linkTargetsEmbedsKind) Words(_ embeds.Site, text string) string   { return text }
func (linkTargetsEmbedsKind) ForReaders() bool                          { return false }
func (linkTargetsEmbedsKind) Inline() bool                              { return false }

// An embed of the kinds names no page, so a page's targets hold no rel of
// it, under either layout. A link that only looks like one
// ([[task:abc]], [[ Tasks: …]], [[TASK: d]]) renders as a link, and is
// listed.
func TestPageLinkTargetsLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	ks := embeds.Of(linkTargetsEmbedsKind{tasksyntax.TasksRE}, linkTargetsEmbedsKind{tasksyntax.TaskRefRE})
	text := "[[tasks: list=todo]] [[task:abcd1234]] [[task:abc]] [[ Tasks: x |y]] [[TASK: d]] [[plan]]"
	for _, c := range []struct {
		layout place.StoreLayout
		page   string
		want   []string
	}{
		{place.OneStore, "notes/p", []string{"plan", "task-abc", "task-d", "tasks-x"}},
		{place.SpaceStores, "dev/p", []string{"dev/TASK: d", "dev/Tasks: x", "dev/plan", "dev/task-abc", "dev/task-d", "dev/task:abc", "dev/tasks-x"}},
	} {
		f, _ := place.FromPage(c.layout, c.page)
		if got := slices.Sorted(maps.Keys(PageLinkTargets(text, f, ks))); !slices.Equal(got, c.want) {
			t.Errorf("from %s: %q; want %q", c.page, got, c.want)
		}
	}
}
