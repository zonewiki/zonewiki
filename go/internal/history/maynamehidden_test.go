package history

import (
	"testing"
	"zonewiki/internal/place"
)

// TestMayNameHiddenLayout: a message may name a hidden path where it holds
// any path, every space's folder lying at the top beside main's, or a list.
func TestMayNameHiddenLayout(t *testing.T) {
	for _, c := range []struct {
		msg  string
		want bool
	}{
		{"Edit spaces/~/alice/journal/plan", true},
		{"Edit ~/alice/journal/plan", true},
		{"Edit dev/notes", true},
		{"Edit the plan", false},
		{"Change list #shop", true},
	} {
		if got := MayNameHidden(place.SpaceStores, c.msg); got != c.want {
			t.Errorf("MayNameHidden(%q) = %v, want %v", c.msg, got, c.want)
		}
	}
}
