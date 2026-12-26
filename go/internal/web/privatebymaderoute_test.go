package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// The routes of a made space, POST /spaces/{space}/…, reach no private
// space by its file's name written as one ("~alice%2Fjournal" comes decoded
// as {space}): 404 for each, as for a name nobody has, to its user, to an
// admin and in sharing mode, open or closed, the file as it was.
func TestAMadeSpacesRoutesReachNoPrivateSpace(t *testing.T) {
	t.Parallel()
	const secret = "Quillwort"
	pw := "password = " + people.HashPassword("a") + "\n"
	for _, text := range []string{"title = " + secret + "\n", "title = " + secret + "\nended = yes\n"} {
		wk, _ := wikitest.ConfigWikiSpaces(t, "[user alice]\n"+pw+"[user dana]\nrole = admin\n"+pw, map[string]string{"~alice/journal": text})
		mux := http.NewServeMux()
		web(wk).spacesRoutes(mux)
		post := func(who, space, step string, sharing bool) *httptest.ResponseRecorder {
			form := url.Values{"members": {"alice:owns"}, "was": {""}, "title": {"Sneaked"}, "listed": {"yes"}}
			r := httptest.NewRequest("POST", "http://wiki.local/spaces/"+space+"/"+step, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if sharing {
				r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
			}
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, withUser(r, who))
			return w
		}
		for _, step := range []string{"end", "restore", "members", "title", "listed", "archive", "ask", "leave"} {
			for _, who := range []string{"alice", "dana"} {
				for _, sharing := range []bool{false, true} {
					w, none := post(who, "~alice%2Fjournal", step, sharing), post(who, "~alice%2Fnosuch", step, sharing)
					if w.Code != http.StatusNotFound || none.Code != w.Code || strings.Contains(w.Body.String(), secret) || w.Body.String() != none.Body.String() {
						t.Errorf("%s, %s, sharing %v: %d, a name nobody has %d: %.200s", step, who, sharing, w.Code, none.Code, w.Body)
					}
				}
			}
		}
		if b, err := os.ReadFile(wk.Store.StatePath(people.SpaceFilesDir, "~alice", "journal")); err != nil || string(b) != text {
			t.Errorf("the file: %q, %v", b, err)
		}
	}
}
