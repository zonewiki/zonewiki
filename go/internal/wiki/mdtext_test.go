package wiki_test

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/oplog"
	"zonewiki/internal/render"
	"zonewiki/internal/wiki"
)

// The Nth checkbox is the Nth task line, frontmatter and code aside.
// A checkbox line's key stays when it is ticked and unticked (stamps and
// all), and differs from another line's.
func TestTaskLineKeys(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ] c\n"
	keys := render.TaskLineKeys(text, oplog.Logf)
	if len(keys) != 3 || keys[0] == keys[1] || keys[1] == keys[2] || len(keys[0]) != 8 {
		t.Fatalf("%v", keys)
	}
	for i := range keys {
		ticked := render.TaskLineKeys(render.ToggleNthCheckbox(text, i, true, wk.Now(), oplog.Logf), oplog.Logf)
		if !slices.Equal(ticked, keys) {
			t.Errorf("toggling %d: %v, was %v", i, ticked, keys)
		}
	}
}

func TestToggleNthCheckbox(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	text := "---\n- [ ] not one\n---\n- [ ] a\n```\n- [ ] code\n```\n> - [x] b <!--t:2026-01-01T10:00:00 d:2026-01-02T10:00:00-->\n- [ ]\n"
	got := render.ToggleNthCheckbox(text, 1, true, wk.Now(), oplog.Logf)
	if !strings.Contains(got, "> - [ ] b <!--t:2026-01-01T10:00:00-->\n") {
		t.Errorf("untick: %q", got)
	}
	got = render.ToggleNthCheckbox(text, 0, true, wk.Now(), oplog.Logf)
	if !strings.Contains(got, "- [x] a <!--d:") || render.ToggleNthCheckbox(text, 2, true, wk.Now(), oplog.Logf) != text {
		t.Errorf("tick: %q", got)
	}
}
