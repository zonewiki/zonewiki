package web

import (
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The page menu's Discuss… is a user's who may make tasks, whatever the
// settings' list of users: here they list none, and alice is still
// offered it on a page others read. Not a nameless asker, a visitor, or
// sharing mode.
func TestDiscussIsTheAskersWhateverTheSettingsList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"p": "# P\n"})
	if wk.Settings().Users != nil {
		t.Fatal("the settings list users")
	}
	sv := web(wk)
	cases := map[string]struct {
		rq   *wiki.Req
		want bool
	}{
		"alice":    {&wiki.Req{User: asker.User("alice")}, true},
		"nameless": {&wiki.Req{}, false},
		"visitor":  {&wiki.Req{User: asker.User(wiki.Visitor)}, false},
		"sharing":  {&wiki.Req{User: asker.User("alice"), Sharing: true}, false},
	}
	for name, c := range cases {
		if got := sv.mayDiscuss(c.rq, "p"); got != c.want {
			t.Errorf("%s: Discuss offered %v", name, got)
		}
	}
}
