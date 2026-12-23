package mdtext

import "testing"

// A wikilink's page part names a task's embed in any case, and a page
// whose name only starts like one stays a page.
func TestTaskEmbed(t *testing.T) {
	for page, want := range map[string]bool{
		"task:12":     true,
		"Tasks: shop": true,
		"tasks":       false,
		"tasklist":    false,
		"notes/task:": false,
		"":            false,
	} {
		if got := TaskEmbed(page); got != want {
			t.Errorf("TaskEmbed(%q) = %v, want %v", page, got, want)
		}
	}
}
