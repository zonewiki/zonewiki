package said

import "testing"

// Every list and space a text names is hidden, each other value stays in its
// place.
func TestUnlistedHidesTheListsAndSpacesAlone(t *testing.T) {
	s := Message("%s isn't in the space %s: a task of its list #%s, not #%s, for %s, 100%%").With("bob #1", "dev", "layoffs", "cuts", "alice")
	if got, want := s.Unlisted().String(), "bob #1 isn't in the space (hidden): a task of its list (hidden), not (hidden), for alice, 100%"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := s.String(), "bob #1 isn't in the space dev: a task of its list #layoffs, not #cuts, for alice, 100%"; got != want {
		t.Errorf("the text itself: %q, want %q", got, want)
	}
}
