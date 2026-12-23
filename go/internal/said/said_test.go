package said

import "testing"

// Every list a text names is hidden, each other value stays in its place.
func TestUnlistedHidesTheListsAlone(t *testing.T) {
	s := Message("%s isn't in %s: a task of its list #%s, not #%s, 100%%").With("bob #1", "dev", "layoffs", "cuts")
	if got, want := s.Unlisted().String(), "bob #1 isn't in dev: a task of its list (hidden), not (hidden), 100%"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := s.String(), "bob #1 isn't in dev: a task of its list #layoffs, not #cuts, 100%"; got != want {
		t.Errorf("the text itself: %q, want %q", got, want)
	}
}
