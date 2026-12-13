package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A set of tabs is saved alone: a body that has set, page, index or was
// too, or isn't one of mine, all, all with own, list and list with own,
// or whose tabs are no list of tabs, is refused and reaches no write; one
// that is reaches SetTabs, or SetListTabs and SetOwnListTabs for a list.
func TestTabsBodyGoesAlone(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	alice := wiki.AsUser("alice")
	path := wk.TaskFiles.ListsPath("alice")
	if _, err := wk.CreateListOp(alice, "work", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	shared := wk.TaskFiles.ListsPath("")
	sharedBefore := wikitest.FileText(t, shared)
	set := `[{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+2"}]`
	own := `[{"name": "Mine", "filter": "#mine"}]`
	for _, bad := range []string{
		`{"mine": true, "tabs": ` + set + `, "set": {"limit": "3"}}`,
		`{"mine": true, "tabs": ` + set + `, "list": "work"}`,
		`{"mine": true, "tabs": ` + set + `, "page": "plans"}`,
		`{"mine": true, "all": true, "tabs": ` + set + `}`,
		`{"tabs": ` + set + `}`,
		`{"mine": true, "own": true, "tabs": ` + set + `}`,
		`{"all": true, "own": true, "set": {"view": "open"}}`,
		`{"all": true, "own": true}`,
		`{"mine": true, "was_tabs": []}`,
		`{"mine": true, "tabs": null}`,
		`{"mine": true, "tabs": {"name": "x"}}`,
		`{"mine": true, "tabs": ` + set + `, "was_tabs": "Open"}`,
		`{"mine": true, "tabs": ` + set + `}`,
		`{"list": "work", "mine": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"list": "work", "all": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"list": "work", "own": true, "mine": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"list": "work", "own": true, "all": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"list": "work", "own": true, "tabs": ` + own + `}`,
		`{"list": "work", "own": true, "was_tabs": []}`,
		`{"own": true, "tabs": ` + own + `, "was_tabs": []}`,
		`{"list": "work", "own": true, "tabs": ` + own + `, "was_tabs": [], "set": {"limit": "3"}}`,
		`{"list": "work", "own": true, "tabs": ` + own + `, "was_tabs": [], "page": "plans"}`,
		`{"list": "work", "own": true, "tabs": ` + own + `, "was_tabs": [], "index": 1}`,
		`{"list": "work", "own": true, "tabs": ` + own + `, "was_tabs": [], "was": "list=work"}`,
		`{"list": "work", "own": true, "tabs": "Soon", "was_tabs": []}`,
		`{"list": "work", "tabs": ` + set + `, "was_tabs": [], "set": {"limit": "3"}}`,
		`{"list": "work", "tabs": ` + set + `, "was_tabs": [], "index": 1}`,
		`{"list": "work", "tabs": ` + set + `, "was_tabs": [], "was": "list=work"}`,
		`{"list": "work", "tabs": ` + set + `}`,
		`{"list": "work", "own": true}`,
	} {
		var body tasksSettingsBody
		if err := json.Unmarshal([]byte(bad), &body); err != nil {
			t.Fatal(err)
		}
		if err := sv.setTabsOp(alice, body); !wikitest.RefusedWith(err, refusal.RefusedInvalid) || wikitest.FileText(t, path) != "" ||
			wikitest.FileText(t, shared) != sharedBefore {
			t.Errorf("%s: %v", bad, err)
		}
	}
	was := string(tasksyntax.EncodeTabs(tasksyntax.TabsIn(wk.TaskFiles.ReadLists("alice"), tasksyntax.MineTabs, ""), 4))
	var body tasksSettingsBody
	if err := json.Unmarshal([]byte(`{"mine": true, "tabs": `+set+`, "was_tabs": `+was+`}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(wikitest.FileText(t, path), `{"name": "Soon", "filter": "by:+2"}`) {
		t.Errorf("saved: %v\n%s", err, wikitest.FileText(t, path))
	}
	listWas := string(tasksyntax.EncodeTabs(tasksyntax.ListTabsOf(wk.TaskLists(alice)["work"]), 4))
	body = tasksSettingsBody{}
	if err := json.Unmarshal([]byte(`{"list": "work", "tabs": `+set+`, "was_tabs": `+listWas+`}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(wikitest.FileText(t, shared), `{"name": "Soon", "filter": "by:+2"}`) {
		t.Errorf("the list's saved: %v\n%s", err, wikitest.FileText(t, shared))
	}
	sharedBefore = wikitest.FileText(t, shared)
	body = tasksSettingsBody{}
	if err := json.Unmarshal([]byte(`{"list": "work", "own": true, "tabs": `+own+`, "was_tabs": []}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(wikitest.FileText(t, path), `{"name": "Mine", "filter": "#mine"}`) ||
		wikitest.FileText(t, shared) != sharedBefore {
		t.Errorf("her own of the list saved: %v\n%s", err, wikitest.FileText(t, path))
	}
}

// Through the route, a body with own goes to setTabsOp even without tabs:
// {list, own, set} is refused (400) and never reaches the list's settings,
// which its manager could otherwise change by it.
func TestTabsBodyOwnNeverSetsTheList(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	if _, err := wk.CreateListOp(wiki.AsUser("alice"), "work", false, false, "", ""); err != nil {
		t.Fatal(err)
	}
	shared := wk.TaskFiles.ListsPath("")
	before := wikitest.FileText(t, shared)
	w := httptest.NewRecorder()
	web(wk).tasksSettingsRoute(w, withUser(httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(`{"list": "work", "own": true, "set": {"limit": "3"}}`)), "alice"))
	if w.Code != http.StatusBadRequest || wikitest.FileText(t, shared) != before {
		t.Errorf("%d %s\n%s", w.Code, w.Body.String(), wikitest.FileText(t, shared))
	}
}
