package web

import (
	"html"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// While nobody is in the main space, Spaces offers an admin, and no one
// else, to add it, in place of its row; its form asks first and the yes
// adds it, and anyone else's is refused.
func TestSpacesAddsTheMainSpace(t *testing.T) {
	wk, do := brokenPastWeb(t)
	wikitest.FileSettings(t, wk)
	const offer, main = `id="main-space"`, `data-space="main"`
	const saved, done = "Saved who is in Wiki.", "/spaces?done=members&space=main"
	show := func(who string) string { return do(who, "GET", "/spaces", nil).Body.String() }
	if page := show("dana"); strings.Contains(page, offer) || !strings.Contains(page, main) {
		t.Error("offered with everyone in it")
	}
	gitDoorSpaceFile(t, wk, "main", "members = \n")
	line := `{"at":"2027-01-01T08:00:00Z","by":"alice","space":"main","removed":["bob"]}` + "\n"
	if err := os.WriteFile(wk.Store.StatePath(people.SpacesLogName), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	page := show("dana")
	if !strings.Contains(page, offer) || strings.Contains(page, main) {
		t.Errorf("dana isn't offered it alone: %s", page)
	}
	for _, list := range []string{"everyone:writes, admins:owns", "dana:owns"} {
		if !strings.Contains(page, `name="members" value="`+list+`"`) || !strings.Contains(page, `action="/spaces/main/members" class="group-form">
      <input type="hidden" name="was" value="">`) {
			t.Errorf("the form has no %q, or another list it was opened on", list)
		}
	}
	if !strings.Contains(page, "<strong>alice</strong> took out bob") {
		t.Errorf("dana isn't told who took the last one out: %s", page)
	}
	form := url.Values{"members": {"everyone:writes, admins:owns"}, "was": {""}}
	for _, who := range []string{"bob", "alice"} {
		if page := show(who); strings.Contains(page, offer) || strings.Contains(page, "Add the main space") {
			t.Errorf("%s is told of it", who)
		}
		if page := do(who, "GET", done, nil).Body.String(); strings.Contains(page, saved) {
			t.Errorf("a link tells %s, who isn't in it, that it was saved", who)
		}
		if res := do(who, "POST", "/spaces/main/members", form); res.Code != http.StatusNotFound {
			t.Errorf("%s adds it: %d", who, res.Code)
		}
	}
	asked := do("dana", "POST", "/spaces/main/members", form)
	question := html.UnescapeString(asked.Body.String())
	yes := regexp.MustCompile(`name="confirmed" value="([^"]+)"`).FindStringSubmatch(question)
	if asked.Code != http.StatusOK || !strings.Contains(question, "alice, bob, dana will see Wiki: its 3 pages, lists and history") || yes == nil {
		t.Fatalf("dana isn't asked: %d %s", asked.Code, question)
	}
	if !wk.Store.Settings().NobodyInMain() {
		t.Fatal("added before the yes")
	}
	form.Set("confirmed", yes[1])
	if res := do("dana", "POST", "/spaces/main/members", form); res.Code != http.StatusSeeOther {
		t.Fatalf("the yes: %d %s", res.Code, res.Body)
	}
	if page := show("dana"); strings.Contains(page, offer) || !strings.Contains(page, main) {
		t.Error("offered still, or without its row")
	}
	if page := do("dana", "GET", done, nil).Body.String(); !strings.Contains(page, saved) {
		t.Error("dana isn't told that it was saved")
	}
	if page := do("dana", "GET", "/spaces?done=restored&space=main", nil).Body.String(); strings.Contains(page, "Reopened Wiki") {
		t.Error("a link tells dana that the main space was reopened, which it never is")
	}
	if res := do("bob", "GET", "/page/main/p", nil); res.Code != http.StatusOK {
		t.Errorf("bob doesn't read its pages: %d", res.Code)
	}
}
