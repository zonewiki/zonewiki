package mcp

import (
	"testing"

	"zonewiki/internal/layouttest"
)

// A write's answer names the links it pointed into the page's space in
// one line, and says nothing where it pointed none.
func TestPointedNoteNamesThePagesPointedAt(t *testing.T) {
	t.Parallel()
	if got := pointedNote(nil); got != "" {
		t.Errorf("none: %q", got)
	}
	want := "\nLinks to missing pages now point into their page's space: spaces/dev/a, spaces/dev/b (write [[/name]] for a page of the shared wiki)."
	if got := pointedNote([]string{layouttest.Space("dev", "a"), layouttest.Space("dev", "b")}); got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
