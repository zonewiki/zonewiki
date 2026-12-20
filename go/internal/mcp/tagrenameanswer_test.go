package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/pages"
)

// rename_task_tag says one commit only where it made one, the commits
// per space where it made several, and a rename made in some spaces only
// as that.
func TestTagRenameAnswerSaysItsCommits(t *testing.T) {
	t.Parallel()
	if got := tagRenameAnswer("Renamed tag #a to #b", 1, nil, 1, ""); got != "Renamed tag #a to #b, in one commit: 1 task." {
		t.Errorf("one store: %q", got)
	}
	got := tagRenameAnswer("Renamed tag #a to #b", 2, []string{"x", "y"}, 2, "later")
	if !strings.HasPrefix(got, "Renamed tag #a to #b, in 2 commits, one per space kept apart: 2 tasks, 2 pages (x, y). ") || !strings.Contains(got, pages.TagRenamedInPartSaid("later")) {
		t.Errorf("two stores, made in part: %q", got)
	}
}
