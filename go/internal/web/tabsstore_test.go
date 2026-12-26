package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki/wikitest"
)

// A set of tabs is saved alone: a body that has set, page, index or was
// too, or isn't one of mine, inbox, all, all with own, list and list with own,
// or whose tabs are no list of tabs, is refused and reaches no write; one
// that is reaches SetTabs, or SetListTabs and SetOwnListTabs for a list.
func TestTabsBodyGoesAlone(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	alice := access.AsUser("alice")
	path := wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, alice, "work", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	shared := wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner())
	sharedBefore := suiteStoreText(t, wk, shared)
	set := `[{"name": "Open", "open": "1"}, {"name": "Soon", "filter": "by:+2"}]`
	own := `[{"name": "Mine", "filter": "#mine"}]`
	for _, bad := range []string{
		`{"mine": true, "tabs": ` + set + `, "set": {"limit": "3"}}`,
		`{"mine": true, "tabs": ` + set + `, "list": "work"}`,
		`{"mine": true, "tabs": ` + set + `, "page": "plans"}`,
		`{"mine": true, "all": true, "tabs": ` + set + `}`,
		`{"inbox": true, "mine": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"inbox": true, "all": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"inbox": true, "own": true, "tabs": ` + set + `, "was_tabs": []}`,
		`{"inbox": true, "tabs": ` + set + `, "was_tabs": [], "set": {"view": "open"}}`,
		`{"inbox": true, "tabs": ` + set + `}`,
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
		if err := sv.setTabsOp(alice, body); !wikitest.RefusedWith(err, refusal.RefusedInvalid) || suiteStoreText(t, wk, path) != "" ||
			suiteStoreText(t, wk, shared) != sharedBefore {
			t.Errorf("%s: %v", bad, err)
		}
	}
	was := string(tasksyntax.EncodeTabs(tasksyntax.TabsIn(wk.Access.TaskFiles.ReadLists(taskmodel.UserOwner("alice")), tasksyntax.MineTabs, ""), 4))
	var body tasksSettingsBody
	if err := json.Unmarshal([]byte(`{"mine": true, "tabs": `+set+`, "was_tabs": `+was+`}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(suiteStoreText(t, wk, path), `{"name": "Soon", "filter": "by:+2"}`) {
		t.Errorf("saved: %v\n%s", err, suiteStoreText(t, wk, path))
	}
	listWas := string(tasksyntax.EncodeTabs(tasksyntax.ListTabsOf(wk.Tasks.TaskLists(alice)["work"]), 4))
	body = tasksSettingsBody{}
	if err := json.Unmarshal([]byte(`{"list": "work", "tabs": `+set+`, "was_tabs": `+listWas+`}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(suiteStoreText(t, wk, shared), `{"name": "Soon", "filter": "by:+2"}`) {
		t.Errorf("the list's saved: %v\n%s", err, suiteStoreText(t, wk, shared))
	}
	sharedBefore = suiteStoreText(t, wk, shared)
	body = tasksSettingsBody{}
	if err := json.Unmarshal([]byte(`{"list": "work", "own": true, "tabs": `+own+`, "was_tabs": []}`), &body); err != nil {
		t.Fatal(err)
	}
	if err := sv.setTabsOp(alice, body); err != nil || !strings.Contains(suiteStoreText(t, wk, path), `{"name": "Mine", "filter": "#mine"}`) ||
		suiteStoreText(t, wk, shared) != sharedBefore {
		t.Errorf("her own of the list saved: %v\n%s", err, suiteStoreText(t, wk, path))
	}
}

// Through the route, a body with own goes to setTabsOp even without tabs:
// {list, own, set} is refused (400) and never reaches the list's settings,
// which its manager could otherwise change by it.
func TestTabsBodyOwnNeverSetsTheList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "work", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	shared := wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner())
	before := suiteStoreText(t, wk, shared)
	w := httptest.NewRecorder()
	sv := web(wk)
	underPagesLock(sv, tasksRouteHeld(sv.tasksSettingsRoute))(w, withUser(httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(`{"list": "work", "own": true, "set": {"limit": "3"}}`)), "alice"))
	if w.Code != http.StatusBadRequest || suiteStoreText(t, wk, shared) != before {
		t.Errorf("%d %s\n%s", w.Code, w.Body.String(), suiteStoreText(t, wk, shared))
	}
}

// tabsStoreInboxPost: body posted to the settings route as user, its
// status.
func tabsStoreInboxPost(sv *Server, user, body string) int {
	w := httptest.NewRecorder()
	underPagesLock(sv, tasksRouteHeld(sv.tasksSettingsRoute))(w, withUser(httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(body)), user))
	return w.Code
}

// The Inbox's tabs ({inbox: true, was_tabs, tabs}) and settings ({inbox:
// true, was, set}) are saved through the route into the asker's own
// registry alone: bob's save never reaches alice's, a viewer's is refused,
// and its dialog writes there (embedSettingsFor's Inbox).
func TestTabsStoreInboxThroughTheRoute(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "vera")
	wk.Store.Settings().Users["vera"].Role = people.RoleViewer
	sv := web(wk)
	alices, bobs := wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))
	set := `[{"name": "Open", "open": "1", "limit": "20"}, {"name": "Soon", "filter": "by:+7"}]`
	def := `[{"name": "Open", "open": "1"}]`
	if code := tabsStoreInboxPost(sv, "alice", `{"inbox": true, "was_tabs": `+def+`, "tabs": `+set+`}`); code != http.StatusOK ||
		!strings.Contains(suiteStoreText(t, wk, alices), "\"inbox_tabs\": [\n    {\"name\": \"Open\", \"open\": \"1\", \"limit\": \"20\"},") {
		t.Errorf("alice's tabs: %d\n%s", code, suiteStoreText(t, wk, alices))
	}
	if code := tabsStoreInboxPost(sv, "alice", `{"inbox": true, "was": "", "set": {"view": "Soon", "group": "day"}}`); code != http.StatusOK ||
		!strings.Contains(suiteStoreText(t, wk, alices), `"inbox": {"view": "Soon", "group": "day"}`) {
		t.Errorf("alice's settings: %d\n%s", code, suiteStoreText(t, wk, alices))
	}
	alice := access.AsUser("alice")
	h := appViewDrawn(sv, &shared.Req{User: alice}, wk.Tasks.InboxParams(alice))
	limit, _ := tabsViewAttr(h, "data-init-limit")
	if got := strings.Join(tabsViewButtons(h), ","); got != "Open|open,Soon|by:+7" || limit != "20" {
		t.Errorf("alice's Inbox draws %q, limit %q", got, limit)
	}
	if text := suiteStoreText(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner())); strings.Contains(text, "inbox") {
		t.Errorf("in the shared registry:\n%s", text)
	}
	before := suiteStoreText(t, wk, alices)
	if code := tabsStoreInboxPost(sv, "bob", `{"inbox": true, "was_tabs": `+def+`, "tabs": `+set+`}`); code != http.StatusOK ||
		!strings.Contains(suiteStoreText(t, wk, bobs), "inbox_tabs") || suiteStoreText(t, wk, alices) != before {
		t.Errorf("bob's tabs: %d", code)
	}
	if code := tabsStoreInboxPost(sv, "bob", `{"inbox": true, "was": "view=Soon group=day", "set": {"view": "open"}}`); code != http.StatusConflict || suiteStoreText(t, wk, alices) != before {
		t.Errorf("bob's save from alice's settings: %d", code)
	}
	for _, body := range []string{`{"inbox": true, "was_tabs": ` + def + `, "tabs": ` + set + `}`, `{"inbox": true, "was": "", "set": {"view": "open"}}`} {
		if code := tabsStoreInboxPost(sv, "vera", body); code != http.StatusForbidden || suiteStoreText(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("vera"))) != "" {
			t.Errorf("a viewer's %s: %d", body, code)
		}
	}
	for _, body := range []string{`{"inbox": true, "was": "", "set": {"limit": "5"}}`, `{"inbox": true, "was": "", "set": {"labels": "In"}}`,
		`{"inbox": true, "was": "", "set": {"new": "x"}}`} {
		if code := tabsStoreInboxPost(sv, "bob", body); code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, code)
		}
	}
	if at := sv.embedSettingsFor(alice, sv.appViewOf(&shared.Req{User: alice}, wk.Tasks.InboxParams(alice), "", "")); at == nil || !at.Inbox || at.Mine || at.Raw != "view=Soon group=day" {
		t.Errorf("the Inbox's dialog: %+v", at)
	}
}

// A settings body names one place: {inbox, all}, {mine, list} and the like
// are refused (400) and write nothing, neither the asker's registry nor
// the shared one, as a body of tabs naming two sets is (namesOneTabSet).
func TestSettingsBodyNamesOnePlace(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "work", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	sv := web(wk)
	own, shared := wk.Access.TaskFiles.ListsPath(taskmodel.UserOwner("alice")), wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner())
	ownBefore, sharedBefore := suiteStoreText(t, wk, own), suiteStoreText(t, wk, shared)
	for _, bad := range []string{
		`{"inbox": true, "all": true, "was": "", "set": {"view": "closed"}}`,
		`{"mine": true, "all": true, "was": "", "set": {"view": "closed"}}`,
		`{"mine": true, "inbox": true, "was": "", "set": {"view": "closed"}}`,
		`{"list": "work", "all": true, "set": {"view": "closed"}}`,
		`{"list": "work", "mine": true, "set": {"view": "closed"}}`,
		`{"page": "plans", "all": true, "was": "", "set": {"view": "closed"}}`,
		`{"page": "plans", "list": "work", "set": {"view": "closed"}}`,
	} {
		if code := tabsStoreInboxPost(sv, "alice", bad); code != http.StatusBadRequest ||
			suiteStoreText(t, wk, own) != ownBefore || suiteStoreText(t, wk, shared) != sharedBefore {
			t.Errorf("%s: %d\n%s\n%s", bad, code, suiteStoreText(t, wk, own), suiteStoreText(t, wk, shared))
		}
	}
	if code := tabsStoreInboxPost(sv, "alice", `{"all": true, "was": "", "set": {"view": "closed"}}`); code != http.StatusOK {
		t.Errorf("All tasks alone: %d", code)
	}
}

// A tabs save from another set says tabs_changed; another 409 of the route doesn't.
func TestTabsChangedIsSaid(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	post := func(body string) (int, string) {
		w := httptest.NewRecorder()
		underPagesLock(sv, tasksRouteHeld(sv.tasksSettingsRoute))(w, withUser(httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(body)), "alice"))
		return w.Code, w.Body.String()
	}
	if code, said := post(`{"mine": true, "was_tabs": [{"name": "Other", "filter": "#x"}], "tabs": [{"name": "Open", "open": "1"}]}`); code != http.StatusConflict || !strings.Contains(said, `"tabs_changed": true`) && !strings.Contains(said, `"tabs_changed":true`) {
		t.Errorf("another set: %d %s", code, said)
	}
	if code, said := post(`{"mine": true, "was": "view=Soon", "set": {"view": "open"}}`); code != http.StatusConflict || strings.Contains(said, "tabs_changed") {
		t.Errorf("other settings: %d %s", code, said)
	}
}
