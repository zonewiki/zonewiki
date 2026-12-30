package shared

import (
	"slices"
	"strings"
	"testing"
)

// The first change of the pins finds those ticked as pins; once the user has
// chosen, be it none or only what they no longer have, it finds the pins alone.
// An order puts those known in the order wanted and leaves the others where
// they are.
func TestPinsBeginWithWhatIsTickedUntilChosen(t *testing.T) {
	t.Parallel()
	known := func(key string) string {
		if key = strings.ToLower(key); len(key) == 1 {
			return key
		}
		return ""
	}
	for _, c := range []struct {
		pins                      string
		chosen                    bool
		shown, begun, wanted, now string
	}{
		{"", false, "a B gone a", "a b", "b a", "b a"},
		{"", true, "a b", "", "a", ""},
		{"left", true, "a b", "left", "b", "left"},
		{"c", true, "a b", "c", "", "c"},
		{"c left A", true, "", "c left A", "a c b gone", "a left c"},
		{"a b a", true, "", "a b a", "b", "b a"},
		{"", false, "", "", "a", ""},
	} {
		begun := PinsBegun(strings.Fields(c.pins), c.chosen, strings.Fields(c.shown), known)
		if got := strings.Join(begun, " "); got != c.begun {
			t.Errorf("%q (chosen: %v) with %q ticked: %q, want %q", c.pins, c.chosen, c.shown, got, c.begun)
		}
		now, changed := PinsReordered(begun, strings.Fields(c.wanted), known)
		if got := strings.Join(now, " "); got != c.now {
			t.Errorf("%q in the order %q: %q, want %q", c.begun, c.wanted, got, c.now)
		}
		if _, again := PinsReordered(now, strings.Fields(c.wanted), known); again || changed == slices.Equal(begun, now) && c.pins != "a b a" {
			t.Errorf("%q in the order %q: changed %v, then %v", c.begun, c.wanted, changed, again)
		}
	}
}
