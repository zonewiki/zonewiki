package mcp

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/taskmodel"
)

// A comment written into the task file by hand may have no time, and no one
// who wrote it: its line says what it has.
func TestTaskCommentsTextWithoutATime(t *testing.T) {
	t.Parallel()
	got := taskCommentsText(&access.Task{Comments: []taskmodel.Comment{
		{At: "2026-01-01T10:00", By: "anna", Text: "Called"}, {By: "anna", Text: "Waiting"}, {Text: "Sent\nand paid"}}})
	if want := "\n\nComments:\n- 2026-01-01 10:00 (anna): Called\n- (anna): Waiting\n- Sent\n  and paid"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
