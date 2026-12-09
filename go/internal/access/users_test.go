package access

import (
	"testing"
	"zonewiki/internal/people"
)

func TestAuthenticate(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Settings().Users = map[string]*people.User{"alice": {Name: "alice", PasswordHash: people.HashPassword("pw")}}
	if u, right := ac.Settings().Authenticate(" Alice ", "pw"); u == nil || u.Name != "alice" || !right {
		t.Error("alice")
	}
	for _, c := range [][2]string{{"alice", "nope"}, {"bob", "pw"}, {"", ""}} {
		if _, right := ac.Settings().Authenticate(c[0], c[1]); right {
			t.Errorf("%q let in", c)
		}
	}
}
