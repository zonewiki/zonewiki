package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// A group's row on Groups is its name and how many people; who they are, its
// owners and the spaces unfold: under Manage… for who manages it, for a
// member under the number, with no field. Who is in none sees no group.
func TestAGroupsRowUnfoldsWhoIsInIt(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice:pair", "bob:pair", "carol")
	d.wk.Store.Settings().Owners = map[string][]string{"pair": {"alice"}}
	for user, c := range map[string]struct{ in, folded string }{
		"alice": {`Manage…</summary>`, `2 people</span><span class="space-role"> · you own it</span></span>`},
		"bob":   {`<details class="space-who">`, `2 people</span></summary>`},
	} {
		page := html.UnescapeString(d.do(user, "GET", "/groups", nil).Body.String())
		_, row, _ := strings.Cut(page, `<li data-group="pair">`)
		row, _, _ = strings.Cut(row, "</li>")
		short, facts, unfolds := strings.Cut(row, `<p class="users-help space-facts">`)
		facts, _, _ = strings.Cut(facts, "</p>")
		if !unfolds || !strings.Contains(short, c.in) || !strings.Contains(short, c.folded) || strings.Contains(short, "bob") {
			t.Errorf("%s's row before it unfolds: %s", user, short)
		}
		if !strings.Contains(facts, "alice, bob</span>") || !strings.Contains(facts, "owned by alice</span>") {
			t.Errorf("%s's row unfolds %s", user, facts)
		}
		if manages := strings.Contains(row, `action="/groups/pair/people"`); manages != (user == "alice") {
			t.Errorf("%s has the fields: %v", user, manages)
		}
	}
	if page := d.do("carol", "GET", "/groups", nil).Body.String(); strings.Contains(page, `data-group="pair"`) {
		t.Error("carol, in no group, sees pair")
	}
}

// New group is folded, and comes back open after a refusal, with the reason
// in it once and the fields as sent, for a group and a group of groups; the
// refusal of another change stands on the page, and leaves it folded.
func TestARefusedNewGroupComesBackOpen(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice:dev", "bob")
	d.wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	if page := d.do("alice", "GET", "/groups", nil).Body.String(); !strings.Contains(page, `<details class="settings-new">`) {
		t.Error("New group isn't folded")
	}
	for _, c := range []struct {
		target string
		form   url.Values
		open   bool
		kept   string
	}{
		{"/groups", url.Values{"name": {"dev"}, "people": {"bob"}}, true, `name="people" value="bob" placeholder`},
		{"/groups/includes", url.Values{"new": {"1"}, "group": {"dev"}, "includes": {"dev"}}, true, `name="includes" value="dev" placeholder="everyone in`},
		{"/groups/includes", url.Values{"group": {"dev"}, "includes": {"nothere"}}, false, ""},
	} {
		w := d.do("alice", "POST", c.target, c.form)
		page := w.Body.String()
		_, form, open := strings.Cut(page, `<details class="settings-new" open>`)
		form, _, _ = strings.Cut(form, "</details>")
		if w.Code < 400 || open != c.open || strings.Count(page, `role="alert"`) != 1 || strings.Contains(form, `role="alert"`) != c.open || !strings.Contains(form, c.kept) {
			t.Errorf("%s %v: %d, open %v: %s", c.target, c.form, w.Code, open, form)
		}
	}
}

// A new group refused is said on the page also where the asker may make
// none any more, so that there is no form to say it in.
func TestARefusedGroupIsSaidWithoutItsForm(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nrole = viewer\n")
	w := httptest.NewRecorder()
	web(wk).showGroups(w, withUser(httptest.NewRequest("POST", "/groups", nil), "alice"), http.StatusForbidden, "", "not made", "", "")
	page := w.Body.String()
	if strings.Contains(page, "settings-new") || strings.Count(page, `role="alert">not made<`) != 1 {
		t.Errorf("a viewer's page says the refusal %d times", strings.Count(page, "not made"))
	}
}
