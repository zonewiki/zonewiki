package web

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// formsNotAsked: the POST routes that don't answer a garbled form with a 400
// of its reading, by why a field read as left out does no harm there.
var formsNotAsked = map[string][]string{
	"reads no form": {"POST /assistant/connections/{id}/revoke", "POST /email/resend", "POST /email/confirm/{token}", "POST /groups/{group}/leave",
		"POST /spaces/{space}/ask", "POST /spaces/{space}/leave", "POST /spaces/{space}/links/{id}/revoke", "POST /api/page-hash/{slug...}", "POST /api/preview"},
	"asks formRead once the connection is found":                  {"POST /assistant/connections/{id}/change"},
	"an empty name, id or path is refused":                        {"POST /import/cancel", "POST /api/commit-file"},
	"asks ParseForm, its 404 the page's; no one named, none told": {"POST /tell/{slug...}"},
	"its one field is where it goes back to":                      {"POST /watch/read"},
	"off here; reads its parts itself and answers one it can't":   {"POST /api/report"},
}

// Every route a signed-in browser posts to refuses a garbled form (formRead,
// writesPages, or as no JSON), or is in formsNotAsked: a new one fails until it does.
func TestEveryPostRouteAsksItsForm(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\nrole = admin\n")
	wikitest.Set(t, &wk.Store.Cfg.Mail.Spool, true) // for the mail routes
	wk.Store.Cfg.ShareLinks = true                  // for the routes that make and revoke them
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice")
	var takes, listed []string
	for _, pattern := range pageUserWrites(t) {
		if method, target := pageUserAsks(pattern); method == "POST" {
			w := formBodyPost(h, cookie, target, strings.NewReader("x=%zz"), true)
			if said := w.Body.String(); w.Code != 400 || said != "Bad Request\n" && !strings.Contains(said, string(wiki.MsgTaskBodyNotObject)) {
				takes = append(takes, pattern)
			}
		}
	}
	for _, patterns := range formsNotAsked {
		listed = append(listed, patterns...)
	}
	slices.Sort(takes)
	slices.Sort(listed)
	if !slices.Equal(takes, listed) {
		t.Errorf("a garbled form is taken by\n%q\nand formsNotAsked says\n%q\n(a new route: ask formRead before anything is decided)", takes, listed)
	}
}
