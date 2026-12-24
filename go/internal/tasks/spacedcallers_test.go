package tasks

import "testing"

// R7f: the task files' folders and paths as the wiki's layout files
// them.

func TestSpacedCallersTaskFilesTouched(t *testing.T) {
	for _, c := range []struct {
		path string
		want bool
	}{
		{"_tasks/tasks.json", false},
		{"main/_tasks/tasks.json", true},
		{"spaces/~/alice/_tasks/tasks.json", false},
		{"~/alice/home/_tasks/tasks.json", true},
		{"spaces/dev/_tasks/tasks.json", false},
		{"spaces/dev/_tasks/files/t1/_assets/a.png", false},
		{"dev/_tasks/tasks.json", true},
		{"~/alice/journal/_tasks/tasks.json", true},
		{"dev/notes/x.md", false},
		{"spaces/dev/notes/x.md", false},
		{"Main/_tasks/tasks.json", false},
		{"main/x.md", false},
	} {
		if got := taskFilesTouched([]string{c.path}); got != c.want {
			t.Errorf("taskFilesTouched(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}
