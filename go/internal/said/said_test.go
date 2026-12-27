package said

import "testing"

// Each value of a text is said in its place, a text among them too.
func TestATextSaysItsValuesInTheirPlace(t *testing.T) {
	s := Message("%s isn't in the space %s: a task of its list #%s, 100%%, %s").
		With("bob #1", "dev", "layoffs", Message("%s of #%s").With("dev", "cuts"))
	if got, want := s.String(), "bob #1 isn't in the space dev: a task of its list #layoffs, 100%, dev of #cuts"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
