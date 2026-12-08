package wiki_test

import (
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestAuthenticate(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice", PasswordHash: people.HashPassword("pw")}}
	if u, right := wk.Settings().Authenticate(" Alice ", "pw"); u == nil || u.Name != "alice" || !right {
		t.Error("alice")
	}
	for _, c := range [][2]string{{"alice", "nope"}, {"bob", "pw"}, {"", ""}} {
		if _, right := wk.Settings().Authenticate(c[0], c[1]); right {
			t.Errorf("%q let in", c)
		}
	}
}
