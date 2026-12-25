package said

import "testing"

// Every list and space a text names is hidden, in a text among its values
// too; each other value stays in its place.
func TestUnlistedHidesTheListsAndSpacesAlone(t *testing.T) {
	s := Message("%s isn't in the space %s: a task of its list #%s, not #%s, for %s, 100%%, %s").
		With("bob #1", SpaceName("dev"), "layoffs", "cuts", "alice", Message("%s of #%s, not %s").With(SpaceName("dev"), "cuts", "zeta"))
	if got, want := s.Unlisted().String(), "bob #1 isn't in the space (hidden): a task of its list (hidden), not (hidden), for alice, 100%, (hidden) of (hidden), not zeta"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := s.String(), "bob #1 isn't in the space dev: a task of its list #layoffs, not #cuts, for alice, 100%, dev of #cuts, not zeta"; got != want {
		t.Errorf("the text itself: %q, want %q", got, want)
	}
}
