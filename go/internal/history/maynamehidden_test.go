package history

import (
	"testing"
	"zonewiki/internal/place"
)

// TestMayNameHiddenLayout: a message may name a hidden path by the
// layout it is asked under: under OneStore only spaces/ and _tasks/ paths
// (and lists) as before; under SpaceStores any path, every space's folder
// lying at the top beside main's.
func TestMayNameHiddenLayout(t *testing.T) {
	for _, c := range []struct {
		msg        string
		one, split bool
	}{
		{"Edit spaces/~/alice/journal/plan", true, true},
		{"Edit ~/alice/journal/plan", false, true},
		{"Edit dev/notes", false, true},
		{"Edit the plan", false, false},
		{"Change list #shop", true, true},
	} {
		if got := MayNameHidden(place.OneStore, c.msg); got != c.one {
			t.Errorf("OneStore: MayNameHidden(%q) = %v, want %v", c.msg, got, c.one)
		}
		if got := MayNameHidden(place.SpaceStores, c.msg); got != c.split {
			t.Errorf("SpaceStores: MayNameHidden(%q) = %v, want %v", c.msg, got, c.split)
		}
	}
}
