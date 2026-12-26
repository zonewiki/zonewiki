package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
)

// A page opened by its name in sharing mode is judged by one set of
// settings: main/p, which the set bob is asked under hides by its folder
// and the one in effect by his disabled account, isn't opened by who may
// read it under the one and what is for sharing under the other. The same
// at the doors of its history (refuseFound).
func TestAPageOpenedAcrossASwapIsJudgedByOneSet(t *testing.T) {
	t.Parallel()
	wk, sv := draftNoteWiki(t, map[string]string{"main/p": "# P\n"})
	in, out := *wk.Store.Settings(), *wk.Store.Settings()
	in.NoshareFolder, out.NoshareFolder, out.NoshareTags = []string{"main/"}, nil, nil
	in.Users = map[string]*people.User{"bob": {Name: "bob", Role: people.RoleEditor}}
	out.Users = map[string]*people.User{"bob": {Name: "bob", Role: people.RoleEditor, Disabled: true}}
	wk.Store.Current.Store(&out)
	bob := asker.User("bob")
	bob.Under = &in
	rq := &shared.Req{User: bob, Sharing: true}
	for name, refuse := range map[string]func(http.ResponseWriter, *http.Request, *shared.Req, string) bool{"refusePage": sv.refusePage, "refuseFound": sv.refuseFound} {
		w := httptest.NewRecorder()
		if !refuse(w, httptest.NewRequest(http.MethodGet, "/main/p", nil), rq, "main/p") {
			t.Errorf("%s: p opened, which both sets hide", name)
		}
	}
}
