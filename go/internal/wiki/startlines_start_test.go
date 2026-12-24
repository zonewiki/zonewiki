package wiki_test

import (
	"os"
	"strings"
	"testing"

	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The start's warnings of the folders no space keeps (SpacesStartLines) before
// naming too: a wiki not named yet lists what lies there, which no one
// sees then or after, but says nothing of the main space's file, which the
// naming writes; a fresh one says nothing at all. Once named, a main space
// with no file is said.
func TestSpacesStartLinesBeforeNaming(t *testing.T) { spacesStartLinesBeforeNaming(t, "git") }

// TestSpacesStartLinesBeforeNaming on SQLite.
func TestSQLiteSpacesStartLinesBeforeNaming(t *testing.T) { spacesStartLinesBeforeNaming(t, "SQLite") }

// spacesStartLinesBeforeNaming: TestSpacesStartLinesBeforeNaming on the
// store called on (spacesAwayOn).
func spacesStartLinesBeforeNaming(t *testing.T, on string) {
	spacesAwayOn(t, on)
	text := "# P\n"
	old := wikitest.New(t, map[string]string{"main/notes/a": "# A\n"})
	wikitest.ByHand(t, old, layouttest.Space("x", "p.md"), &text) // a folder no space's file makes
	_ = os.Remove(old.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	old.Access.TakeSpacesNow()
	lines := strings.Join(old.Spaces.SpacesStartLines(), "\n")
	if !strings.Contains(lines, layouttest.Space("x")) || strings.Contains(lines, "isn't there") {
		t.Errorf("not named yet, with x: %q", lines)
	}
	// What to do with x as the store can do it: on git no space is made on it.
	if takes := storetest.KeptWhole(); strings.Contains(lines, "--existing-folder") != takes || strings.Contains(lines, "zonewiki space adopt") == takes {
		t.Errorf("x, with --existing-folder working: %v: %q", takes, lines)
	}
	fresh := wikitest.New(t, nil)
	_ = os.Remove(fresh.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile))
	fresh.Access.TakeSpacesNow()
	if lines := fresh.Spaces.SpacesStartLines(); len(lines) != 0 {
		t.Errorf("a fresh wiki warns: %q", lines)
	}
	wikitest.WithUsers(t, fresh, "alice")
	if lines := strings.Join(fresh.Spaces.SpacesStartLines(), "\n"); !strings.Contains(lines, "isn't there") {
		t.Errorf("named, no main file isn't said: %q", lines)
	}
}
