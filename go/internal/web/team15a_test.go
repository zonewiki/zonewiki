package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// team15aGet: what wk's handler answers user (signed in) asking for target.
func team15aGet(t *testing.T, wk *wiki.Wiki, user, target string) *httptest.ResponseRecorder {
	t.Helper()
	cookie := gateSession(t, wk, user)
	req := httptest.NewRequest("GET", target, nil)
	req.Host = "localhost"
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, req)
	return w
}

// team: someone besides me uses the wiki; one who is disabled or waits for
// approval is no one, a viewer is someone. Never for a visitor or no name.
func TestTeamIsSomeoneElseInUse(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	sv := web(wk)
	wikitest.WithUsers(t, wk, "alice")
	s := wk.Store.Settings()
	if sv.team(s, "alice") {
		t.Error("alice alone is a team")
	}
	for name, u := range map[string]*wiki.User{
		"disabled": {Name: "bob", Disabled: true},
		"pending":  {Name: "bob", Pending: true, Disabled: true},
	} {
		s.Users["bob"] = u
		if sv.team(s, "alice") {
			t.Errorf("alice with a %s bob is a team", name)
		}
	}
	s.Users["bob"] = &wiki.User{Name: "bob", Role: people.RoleViewer}
	if !sv.team(s, "alice") || !sv.team(s, "bob") {
		t.Error("alice with a viewer bob is no team")
	}
	for _, me := range []string{"", store.Visitor} {
		if sv.team(s, me) {
			t.Errorf("%q is in a team", me)
		}
	}
	if sv.team(&wiki.Settings{}, "alice") {
		t.Error("a wiki without users is a team")
	}
}

// The page says team (data-team) once a second user is there; the menu's
// button is the user's initial, never three lines, and the keys of the
// team's doors are in the ? dialog only for a team, a: Assign only where
// there is someone to assign to (not beside only a viewer).
func TestTeamShowsOnThePage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	alone := team15aGet(t, wk, "alice", "/help").Body.String()
	if strings.Contains(alone, `data-team=`) || strings.Contains(alone, `<dd>Assign</dd>`) {
		t.Error("alice alone has the team's doors")
	}
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob"}
	team := team15aGet(t, wk, "alice", "/help").Body.String()
	if !strings.Contains(team, `data-team="1"`) || !strings.Contains(team, `<dd>Assign</dd>`) {
		t.Error("alice with bob lacks the team's doors")
	}
	wk.Store.Settings().Users["bob"].Role = people.RoleViewer
	if beside := team15aGet(t, wk, "alice", "/help").Body.String(); !strings.Contains(beside, `data-team="1"`) ||
		strings.Contains(beside, `<dd>Assign</dd>`) || strings.Contains(beside, "In Tags, Assignee") {
		t.Error("alice beside only a viewer is offered Assign, or no team")
	}
	for _, body := range []string{alone, team} {
		if strings.Contains(body, "top-menu") || strings.Contains(body, `aria-label="Menu"`) || !strings.Contains(body, `aria-label="alice: account menu"`) {
			t.Error("the menu's button isn't alice's initial")
		}
	}
}

// The Changes' By filter is a team's: hidden for a user alone.
func TestTeamChangesByFilter(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	storetest.GitOn(t, wk.Store)
	if w := team15aGet(t, wk, "alice", "/changes"); w.Code != http.StatusOK || strings.Contains(w.Body.String(), `name="user"`) {
		t.Errorf("alice alone: %d, By filter %v", w.Code, strings.Contains(w.Body.String(), `name="user"`))
	}
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob"}
	if w := team15aGet(t, wk, "alice", "/changes"); !strings.Contains(w.Body.String(), `name="user"`) {
		t.Error("alice with bob has no By filter")
	}
}

// Before the naming the login asks for the wiki's password alone (no user
// name), and the setup page, signed in with it, has its Sign out.
func TestTeamWikiPasswordPagesKeepTheirForms(t *testing.T) {
	t.Parallel()
	_, _, h, cookie := gateWikiPassword(t)
	login := gatesDo(t, h, "GET", "localhost", "/login", nil, nil)
	if login.Code != http.StatusOK || strings.Contains(login.Body.String(), `name="username"`) {
		t.Errorf("/login before the naming: %d, asks for a name %v", login.Code, strings.Contains(login.Body.String(), `name="username"`))
	}
	req := httptest.NewRequest("GET", "/setup", nil)
	req.Host = "localhost"
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `class="signout-form"`) {
		t.Errorf("/setup signed in with the wiki's password: %d, no Sign out", w.Code)
	}
}

// Nothing writes a password for no name, the wiki's: not even a request
// that got past the gate on a wiki not named yet.
func TestTeamNoNamesPasswordIsNeverWritten(t *testing.T) {
	t.Parallel()
	wk, sv, _, _ := gateWikiPassword(t)
	form := url.Values{"current": {"wiki-pw-1"}, "password": {"new-pw-123"}, "again": {"new-pw-123"}}
	req := httptest.NewRequest("POST", "/password", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	sv.passwordRoute(w, req)
	if w.Code == http.StatusSeeOther || !people.CheckPassword("wiki-pw-1", wk.Store.Settings().PasswordHash) {
		t.Errorf("the wiki's password changed: %d", w.Code)
	}
}

// Usage is an admin's: no one else sees it, on a wiki without users and
// without a login neither.
func TestTeamUsageIsAnAdmins(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	sv := web(wk)
	rq := sv.newReq(httptest.NewRequest("GET", "/usage", nil))
	if sv.seesUsage(rq) {
		t.Error("no one, on a wiki without users, sees usage")
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	if w := team15aGet(t, wk, "bob", "/usage"); w.Code != http.StatusNotFound {
		t.Errorf("bob, no admin: %d", w.Code)
	}
	if w := team15aGet(t, wk, "alice", "/usage"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Last active") {
		t.Errorf("alice, an admin: %d", w.Code)
	}
}

// A link found on a wiki not named yet meets the first-run gate.
func TestTeamWelcomeLinkBeforeNaming(t *testing.T) {
	t.Parallel()
	_, _, h, _ := gateWikiPassword(t)
	if w := gatesDo(t, h, "GET", "localhost", "/welcome/sometoken", nil, nil); !gateHeld(w) {
		t.Errorf("/welcome before the naming: %d to %q", w.Code, w.Header().Get("Location"))
	}
}

// The password's write itself refuses no name, whatever passwordOwner let
// through: here settings that, wrongly, have a user called "".
func TestTeamPasswordWriteRefusesNoName(t *testing.T) {
	t.Parallel()
	wk, sv, _, _ := gateWikiPassword(t)
	wk.Store.Settings().Users = map[string]*wiki.User{"": {PasswordHash: people.HashPassword("wiki-pw-1")}}
	form := url.Values{"current": {"wiki-pw-1"}, "password": {"new-pw-123"}, "again": {"new-pw-123"}}
	req := httptest.NewRequest("POST", "/password", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	sv.passwordRoute(w, req)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "no user is signed in") ||
		!people.CheckPassword("wiki-pw-1", wk.Store.Settings().PasswordHash) {
		t.Errorf("a write for no name: %d", w.Code)
	}
}

// The Change password link follows /password's own check: a session of
// the old wiki password before the naming has no user's password, so the
// setup page's shortcuts dialog offers no link that answers 404.
func TestT18bNoPasswordLinkWithoutAUsersPassword(t *testing.T) {
	t.Parallel()
	_, _, h, cookie := gateWikiPassword(t)
	req := httptest.NewRequest("GET", "/setup", nil)
	req.Host = "localhost"
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), `href="/password"`) {
		t.Errorf("/setup signed in with the wiki's password: %d, links to /password %v", w.Code, strings.Contains(w.Body.String(), `href="/password"`))
	}
}

// The filter field's tooltip names is:updated wherever there is news for
// whoever looks (Updates: any name), and is:following where Follow is
// offered (team): beside only a viewer too, who can be told but is no one
// to assign to.
func TestT18bFilterTooltipFollowsItsDoors(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	tip := func() string {
		body := team15aGet(t, wk, "alice", "/tasks").Body.String()
		i := strings.Index(body, `id="task-filter-search`)
		if i < 0 {
			t.Fatal("no filter field on /tasks")
		}
		return body[i : i+strings.Index(body[i:], ">")]
	}
	if s := tip(); !strings.Contains(s, "is:updated") || strings.Contains(s, "is:following") {
		t.Errorf("alice alone: %s", s)
	}
	wk.Store.Settings().Users["bob"] = &wiki.User{Name: "bob", Role: people.RoleViewer}
	if s := tip(); !strings.Contains(s, "is:updated") || !strings.Contains(s, "is:following") {
		t.Errorf("alice beside a viewer: %s", s)
	}
}
