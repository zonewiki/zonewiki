package mcp

import "testing"

// A write's answer names the links it pointed into the page's space in
// one line, and says nothing where it pointed none.
func TestPointedNoteNamesThePagesPointedAt(t *testing.T) {
	t.Parallel()
	if got := pointedNote(nil); got != "" {
		t.Errorf("none: %q", got)
	}
	want := "\nLinks to missing pages now point into their page's space: spaces/dev/a, spaces/dev/b (write [[/name]] for a page of the shared wiki)."
	if got := pointedNote([]string{"spaces/dev/a", "spaces/dev/b"}); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
