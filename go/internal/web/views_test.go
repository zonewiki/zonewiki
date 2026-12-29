package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestInitialFunc(t *testing.T) {
	t.Parallel()
	initial := funcs["initial"].(func(string) string)
	for in, want := range map[string]string{"alice": "A", "émile": "É", "": ""} {
		if got := initial(in); got != want {
			t.Errorf("initial(%q) = %q, want %q", in, got, want)
		}
	}
}

// A page view walks the wiki's folders once, however many of its parts
// list the pages (backlinks, task lists, the Tasks home, wikilinks …).
func TestPageViewWalksOnce(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/index": "# Home\n", "main/a": "# A\n\n[[b]] [[missing]]\n\n[[tasks: list=work]]\n",
		"main/b": "# B\n\n[[a]]\n", "main/todo": "# Todo\n\n[[tasks: pin=1]]\n",
	})
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	before := wk.Access.PageWalks.Load()
	req, _ := http.NewRequest("GET", srv.URL+"/page/main/a", nil)
	req.Host = "localhost:5000" // the Host check's
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if n := wk.Access.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one page view", n)
	}
}

// The editor of a page not made yet never walks the whole wiki, every
// space's folder with it, for its crumbs: in a folder that holds pages,
// in one that doesn't and at the top, and in sharing mode with no page of
// the main space to show, where asking for the top ends at none. Not
// counted: the walk of the page's own folders, and of the main space's
// pages for the top (FoundFolder), which ends at the first one found.
func TestNewPageEditorWalksNone(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "---\ntags: [noshare]\n---\n# Home\n",
		"main/secret/soup": "# Soup\n", layouttest.Space("dev", "a"): "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	for _, at := range [][2]string{{"/edit/main/secret/new-page", ""}, {"/edit/main/secret/deep/new-page", ""}, {"/edit/main/nowhere/new-page", ""},
		{"/edit/main/new-page", ""}, {"/edit/main/nowhere/new-page", "1"}, {"/edit/main/new-page", "1"}} {
		path, sharing := at[0], at[1]
		before := wk.Access.PageWalks.Load()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(&http.Cookie{Name: sharingCookie, Value: sharing})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if !strings.Contains(string(body), `id="editor-textarea"`) {
			t.Fatalf("%s: no editor, status %d", path, resp.StatusCode)
		}
		if leads := strings.Contains(string(body), `<a href="/folder/main">`); leads != (sharing == "") {
			t.Errorf("%s, sharing %q: the main space's crumb is a link: %v", path, sharing, leads)
		}
		if n := wk.Access.PageWalks.Load() - before; n != 0 {
			t.Errorf("%s, sharing %q: %d walks of the wiki", path, sharing, n)
		}
	}
}

// The Spaces page walks the wiki's folders once and reads the spaces log
// once, however many spaces it lists: to an admin who sees every one as to
// a member of them all.
func TestSpacesPageReadsOnce(t *testing.T) {
	t.Parallel()
	user := func(n, role string) string {
		return "[user " + n + "]\npassword = " + people.HashPassword("p") + "\n" + role
	}
	wk, _ := wikitest.ConfigWiki(t, user("alice", "role = admin\n")+user("bob", ""))
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	for _, name := range []string{"garden", "shed", "barn", "attic", "cellar"} {
		e := []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceWrites}}
		if _, err := wk.Spaces.MakeSpaceOnHost(name, e); err != nil {
			t.Fatal(err)
		}
		notes := "# P\n" // landed, so the store Zonewiki made keeps it
		wikitest.LandTexts(t, wk, "alice", "notes", map[string]*string{layouttest.Space(name, "notes.md"): &notes})
	}
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	for _, who := range []string{"alice", "bob"} {
		w := httptest.NewRecorder()
		web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), who)
		req, _ := http.NewRequest("GET", srv.URL+"/spaces", nil)
		req.Host = "localhost:5000" // the Host check's
		req.AddCookie(w.Result().Cookies()[0])
		walks, reads := wk.Access.PageWalks.Load(), wk.Spaces.SpacesLogReads.Load()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", who, resp.StatusCode)
		}
		if n, m := wk.Access.PageWalks.Load()-walks, wk.Spaces.SpacesLogReads.Load()-reads; n != 1 || m != 1 {
			t.Errorf("%s: %d walks and %d reads of the log for the Spaces page", who, n, m)
		}
	}
}

// A search walks the wiki's folders once, though both its indexes (pages,
// sections) and its results' task lists list the pages: the browser's and
// search_wiki's alike.
func TestSearchWalksOnce(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/index": "# Home\n", "main/a": "# A\n\nApples here.\n\n## More\n\nApples there.\n\n[[tasks: list=work]]\n",
		"main/b": "# B\n\nPears and apples.\n",
	})
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	before := wk.Access.PageWalks.Load()
	req, _ := http.NewRequest("GET", srv.URL+"/api/search?q=apples", nil)
	req.Host = "localhost:5000" // the Host check's
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if n := wk.Access.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search", n)
	}
	before = wk.Access.PageWalks.Load()
	if hits := wk.Search.Retrieve(&shared.Req{}, "apples", 8, "", false); len(hits) == 0 {
		t.Error("search_wiki found nothing")
	}
	if n := wk.Access.PageWalks.Load() - before; n != 1 {
		t.Errorf("%d walks for one search_wiki", n)
	}
}

// A Req holds nothing of HTTP: newReq reads the request's host and path
// when it is made, and asks whether its session holds, and a cookie, when
// a view asks, each time anew; a Req made without a request asks nothing.
func TestAReqAsksItsRequestWhenAViewAsks(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	w := httptest.NewRecorder()
	web(wk).setSession(w, httptest.NewRequest("GET", "/", nil), "alice")
	r := httptest.NewRequest("GET", "http://wiki.example/updates", nil)
	r.AddCookie(w.Result().Cookies()[0])
	r.AddCookie(&http.Cookie{Name: tasksPlaceCookie, Value: "inbox"})
	rq := web(wk).newReq(r)
	if rq.Asked == nil || rq.Asked.Host != "wiki.example" || rq.Asked.Path != "/updates" || requestHost(rq) != "wiki.example" {
		t.Fatalf("what newReq read of the request: %+v", rq.Asked)
	}
	if value, ok := rq.Asked.Cookie(tasksPlaceCookie); !ok || value != "inbox" {
		t.Errorf("the Tasks links' cookie: %q, %v", value, ok)
	}
	if _, ok := rq.Asked.Cookie("nosuch"); ok {
		t.Error("a cookie the request doesn't have")
	}
	if !rq.SignedIn() {
		t.Error("not signed in with the session's cookie")
	}
	wk.SessionKey = []byte(strings.Repeat("o", 64)) // the session no longer holds
	if rq.SignedIn() {
		t.Error("signed in with a session that no longer holds: asked when the Req was made, not when a view asks")
	}
	none := &shared.Req{User: access.AsUser("alice")}
	module, _ := web(wk).currentPlace(none, "")
	if none.SignedIn() || requestHost(none) != "" || module != "" || web(wk).seesUsage(none) {
		t.Error("a Req made without a request answers as if it had one")
	}
}

// The preference cookies (sharing mode, the Tasks links' view, the recent
// spaces) are named for the scheme, as the session is: over https
// __Host-<name>, set with Secure, Path=/ and no Domain, which a page on
// http:// of the host or a sibling subdomain can't plant; over http the
// plain name. Each scheme reads only its own name, but for sharing mode:
// over https with no __Host- cookie, a plain one at 1 (any of them) still
// turns it on, so a planted cookie can only turn sharing on, never off.
// The page names the cookie for the browser's script (data-sharing-cookie,
// and data-nav-cookie, the collapsed sidebar's).
func TestPreferenceCookiesAreNamedForTheScheme(t *testing.T) {
	t.Parallel()
	ask := func(https bool, cookies string) *http.Request {
		r := httptest.NewRequest("GET", "/tasks", nil)
		if https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		if cookies != "" {
			r.Header.Set("Cookie", cookies)
		}
		return r
	}
	for _, c := range []struct {
		https   bool
		cookies string
		on      bool
	}{
		{true, "zone-sharing=0; __Host-zone-sharing=1", true},
		{true, "zone-sharing=1; __Host-zone-sharing=0", false},
		{true, "__Host-zone-sharing=0; zone-sharing=1", false},
		{true, "zone-sharing=1", true},
		{true, "zone-sharing=0; zone-sharing=1", true},
		{true, "zone-sharing=0", false},
		{true, "", false},
		{false, "zone-sharing=1", true},
		{false, "__Host-zone-sharing=1", false},
		{false, "zone-sharing=0", false},
		{false, "zone-sharing=0; zone-sharing=1", true},
	} {
		if got := sharingOn(ask(c.https, c.cookies)); got != c.on {
			t.Errorf("https %v, %q: sharing %v, want %v", c.https, c.cookies, got, c.on)
		}
	}

	user := "[user alice]\npassword = " + people.HashPassword("p") + "\nrole = admin\n"
	wk, _ := wikitest.ConfigWiki(t, user)
	if _, err := wk.Spaces.MakeSpaceOnHost("garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	notes := "# P\n" // landed, so the store Zonewiki made keeps it
	wikitest.LandTexts(t, wk, "alice", "notes", map[string]*string{layouttest.Space("garden", "notes.md"): &notes})
	garden, ok := wk.Access.PlaceAt(place.SpaceFolder("garden"))
	if !ok {
		t.Fatal("no place of the space garden")
	}
	sv := web(wk)
	for _, https := range []bool{true, false} {
		prefix := map[bool]string{true: "__Host-", false: ""}[https]
		w := httptest.NewRecorder()
		rememberTasksPlace(w, ask(https, ""), "all")
		sv.rememberSpace(w, ask(https, ""), access.AsUser("alice"), garden)
		set := w.Result().Cookies()
		if len(set) != 2 {
			t.Fatalf("https %v: cookies set %v", https, set)
		}
		for i, name := range []string{tasksPlaceCookie, recentSpacesCookie} {
			if c := set[i]; c.Name != prefix+name || c.Secure != https || c.Path != "/" || c.Domain != "" {
				t.Errorf("https %v: %s set as %q, Secure %v, Path %q, Domain %q", https, name, c.Name, c.Secure, c.Path, c.Domain)
			}
		}
		if place, recent := set[0].MaxAge, set[1].MaxAge; place != 0 || recent != 365*24*3600 {
			t.Errorf("https %v: the Tasks links' view kept %d seconds, the recent spaces %d; want the browser's session and a year", https, place, recent)
		}
		// The other scheme's name doesn't steer the Tasks links.
		other := map[bool]string{true: "", false: "__Host-"}[https]
		asked := sv.newReq(ask(https, other+tasksPlaceCookie+"=all; "+prefix+recentSpacesCookie+"=garden")).Asked
		if v, ok := asked.Cookie(tasksPlaceCookie); ok {
			t.Errorf("https %v: the Tasks links' cookie of the other scheme read: %q", https, v)
		}
		if v, ok := asked.Cookie(recentSpacesCookie); !ok || v != "garden" {
			t.Errorf("https %v: the recent spaces' cookie: %q, %v", https, v, ok)
		}
		// Signing in or out clears this scheme's names, and over https the
		// plain ones left from before as well; sharing mode and the sidebar,
		// which name no space, stay.
		w = httptest.NewRecorder()
		forgetRemembered(w, ask(https, "zone-tasks-place=all; __Host-zone-tasks-place=all; zone-recent-spaces=garden; __Host-zone-recent-spaces=garden; "+
			"zone-sharing=1; __Host-zone-sharing=1; zone-nav=1; __Host-zone-nav=1; zone-nav-folded=tasks; __Host-zone-nav-folded=tasks"))
		var cleared []string
		for _, c := range w.Result().Cookies() {
			cleared = append(cleared, c.Name)
		}
		want := []string{tasksPlaceCookie, recentSpacesCookie}
		if https {
			want = []string{prefix + tasksPlaceCookie, tasksPlaceCookie, prefix + recentSpacesCookie, recentSpacesCookie}
		}
		if strings.Join(cleared, " ") != strings.Join(want, " ") {
			t.Errorf("https %v: cleared %v, want %v", https, cleared, want)
		}
		// The page names the sharing cookie for the browser's script.
		session := gateSession(t, wk, "alice")
		session.Name = sessionCookieName(ask(https, ""))
		r := ask(https, "")
		r.URL.Path, r.Host = "/page/garden/notes", "localhost:5000"
		r.AddCookie(session)
		w = httptest.NewRecorder()
		sv.NewHandler().ServeHTTP(w, r)
		if attr := `data-sharing-cookie="` + prefix + sharingCookie + `"`; w.Code != http.StatusOK || !strings.Contains(w.Body.String(), attr) {
			t.Errorf("https %v: status %d, page without %s", https, w.Code, attr)
		}
		if attr := `data-nav-cookie="` + prefix + navCookie + `"`; !strings.Contains(w.Body.String(), attr) {
			t.Errorf("https %v: page without %s", https, attr)
		}
		// Only the answer to a posted form says that it is one, for the
		// script to reload no such page (js/unsaved.js).
		if strings.Contains(w.Body.String(), "data-posted") {
			t.Errorf("https %v: a page that was asked for says it was posted", https)
		}
		r = httptest.NewRequest("POST", "/login", strings.NewReader("username=alice&password=wrong"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Host = "localhost:5000"
		w = httptest.NewRecorder()
		sv.NewHandler().ServeHTTP(w, r)
		if !strings.Contains(w.Body.String(), " data-posted") {
			t.Errorf("https %v: status %d, a refused form's answer doesn't say it was posted", https, w.Code)
		}
		// Sharing mode on from a plain cookie alone is carried over to the
		// __Host- one over https, for the script to turn off; nothing to
		// carry where the request has it, nor over http (under neither
		// name), nor where sharing is off: no cookie, a plain one at 0, or
		// __Host-zone-sharing=0 (a plain =1 beside it must not turn it back
		// on).
		for _, cookies := range []string{"zone-sharing=1", prefix + "zone-sharing=1", "__Host-zone-sharing=0; zone-sharing=1", "zone-sharing=0", ""} {
			r := ask(https, cookies)
			r.URL.Path, r.Host = "/page/garden/notes", "localhost:5000"
			r.AddCookie(session)
			w = httptest.NewRecorder()
			sv.NewHandler().ServeHTTP(w, r)
			var carried []*http.Cookie
			for _, c := range w.Result().Cookies() {
				if c.Name == sharingCookie || c.Name == "__Host-"+sharingCookie {
					carried = append(carried, c)
				}
			}
			want := https && cookies == "zone-sharing=1"
			if len(carried) != map[bool]int{false: 0, true: 1}[want] || want && (carried[0].Name != "__Host-"+sharingCookie ||
				carried[0].Value != "1" || !carried[0].Secure || carried[0].HttpOnly || carried[0].Path != "/" ||
				carried[0].Domain != "" || carried[0].MaxAge < 300*24*3600) {
				t.Errorf("https %v, %q: carried over as %+v, want one: %v", https, cookies, carried, want)
			}
		}
	}
}

// TestPasteLinkIsWrittenFromNowhere: the paste hint's link names the
// page's space, so it leads there wherever it is pasted; none for a rel no space's.
func TestPasteLinkIsWrittenFromNowhere(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		slug string
		want string
	}{
		{"dev/notes/x", "[[/dev/notes/x|X]]"},
		{"~/alice/home/x", "[[/~/alice/home/x|X]]"},
		{"index", ""},
		{"dev/../x", ""},
	} {
		if got := pasteLink(c.slug, "X"); got != c.want {
			t.Errorf("%q: %q, want %q", c.slug, got, c.want)
		}
	}
}

// The settings pages are in no module, but Spaces in its own: every tab an
// admin has, so a new one too.
func TestNoSettingsTabButSpacesIsInAModule(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	wikitest.Set(t, &wk.Store.Cfg.Mail, store.MailConfig{Spool: true})
	sv := web(wk)
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(gateSession(t, wk, "alice"))
	tabs := sv.settingsTabs(sv.newReq(withUser(r, "alice")))
	if len(tabs) < 7 {
		t.Fatalf("an admin's tabs: %v", tabs)
	}
	module := regexp.MustCompile(`<body[^>]* data-module="([^"]*)"`)
	current := regexp.MustCompile(`class="module-link" data-module="([^"]*)"[^>]* aria-current="page"`)
	for _, tab := range tabs {
		want := map[string]string{"spaces": "spaces"}[tab.Key]
		w := team15aGet(t, wk, "alice", tab.Href)
		body := w.Body.String()
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d", tab.Href, w.Code)
		}
		if m := module.FindStringSubmatch(body); (m == nil) != (want == "") || m != nil && m[1] != want {
			t.Errorf("%s is in the module %q, want %q", tab.Href, m, want)
		}
		if m := current.FindStringSubmatch(body); m != nil && m[1] != want {
			t.Errorf("%s marks the line %q as current", tab.Href, m[1])
		}
	}
}
