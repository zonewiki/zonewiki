package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// themeSheets: the stylesheets a page links, in their order, each with its
// media in brackets.
func themeSheets(body string) string {
	var out []string
	for _, m := range regexp.MustCompile(`<link rel="stylesheet" href="[^"]*/([^"/]+)"(?: media="([^"]*)")?>`).FindAllStringSubmatch(body, -1) {
		out = append(out, m[1]+"["+m[2]+"]")
	}
	return strings.Join(out, " ")
}

// What a browser chose under Settings, Appearance decides which of the light
// and the dark colours a page links, for the screen alone: paper is light
// whatever it chose. Only light and dark count, in the cookie named for the
// scheme; anything else is as the device. A page before a login follows too.
func TestThePageFollowsTheChosenTheme(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	bob := gateSession(t, wk, "bob")
	h := web(wk).NewHandler()
	const (
		auto = "github.min.css[print, (prefers-color-scheme: light)] github-dark.min.css[screen and (prefers-color-scheme: dark)] " +
			"style.css[] tasks.css[] dark.css[screen and (prefers-color-scheme: dark)]"
		dark  = "github.min.css[print] github-dark.min.css[screen] style.css[] tasks.css[] dark.css[screen]"
		light = "github.min.css[all] style.css[] tasks.css[]"
	)
	for _, c := range []struct {
		https                        bool
		cookies, path, theme, sheets string
	}{
		{false, "", "/page/main/p", "", auto},
		{false, "zone-theme=dark", "/page/main/p", "dark", dark},
		{false, "zone-theme=light", "/page/main/p", "light", light},
		{false, "zone-theme=dark", "/edit/main/p", "dark", dark},
		{false, "zone-theme=dark", "/login", "dark", dark},
		{false, "zone-theme=light", "/login", "light", light},
		{false, "zone-theme=planted", "/page/main/p", "", auto},
		{false, "zone-theme=Dark", "/page/main/p", "", auto},
		{false, "zone-theme=", "/page/main/p", "", auto},
		{false, "__Host-zone-theme=dark", "/page/main/p", "", auto},
		{true, "__Host-zone-theme=dark", "/page/main/p", "dark", dark},
		{true, "zone-theme=dark", "/page/main/p", "", auto},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Host = "localhost:5000"
		if c.https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		r.Header.Set("Cookie", c.cookies)
		if c.path != "/login" {
			session := *bob
			session.Name = sessionCookieName(r)
			r.AddCookie(&session)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		theme := ""
		if m := regexp.MustCompile(`<html[^>]* data-theme="([^"]*)"`).FindStringSubmatch(body); m != nil {
			theme = m[1]
		}
		if w.Code != http.StatusOK || theme != c.theme || themeSheets(body) != c.sheets {
			t.Errorf("https %v, %q, %s: status %d, theme %q, sheets\n%s\nwant %q\n%s", c.https, c.cookies, c.path, w.Code, theme, themeSheets(body), c.theme, c.sheets)
		}
		if strings.Contains(body, "planted") {
			t.Errorf("%q is on the page", c.cookies)
		}
		if got := w.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s is kept by the browser (%q): it would show the old choice", c.path, got)
		}
	}
}

// A public wiki's visitor, who can't open Appearance, sees its pages in what
// was chosen in this browser while signed in.
func TestAVisitorsPageFollowsTheChosenTheme(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Store.Cfg.Public = store.PublicView
	h := web(wk).NewHandler()
	w := gatesDo(t, h, "GET", "localhost:5000", "/page/main/p", http.Header{"Cookie": {"zone-theme=dark"}}, nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), ` data-theme="dark"`) || !strings.HasSuffix(themeSheets(w.Body.String()), "dark.css[screen]") {
		t.Errorf("a visitor's page: status %d, sheets %s", w.Code, themeSheets(w.Body.String()))
	}
	if w := do("", "GET", "/appearance", nil); w.Code == http.StatusOK {
		t.Error("a visitor opens Appearance")
	}
}

// Appearance keeps the choice in a cookie of the browser for a year;
// Automatic, and any value it doesn't know, clears it. A viewer may choose
// too, it writes nothing of the wiki; another site may not, nor who isn't
// signed in. Signing out leaves the choice.
func TestAppearanceKeepsTheChoiceInACookie(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	wk.Store.Settings().Users["alice"].Role = people.RoleViewer
	h := web(wk).NewHandler()
	ask := func(user, method, path, theme string, header ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(url.Values{"theme": {theme}}.Encode()))
		r.Host = "localhost:5000"
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		if user != "" {
			session := *gateSession(t, wk, user)
			session.Name = sessionCookieName(r)
			r.AddCookie(&session)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	kept := func(w *httptest.ResponseRecorder) string {
		for _, line := range w.Header().Values("Set-Cookie") {
			if strings.Contains(line, "zone-theme=") {
				return line
			}
		}
		return ""
	}
	const year = "; Path=/; Max-Age=31536000; HttpOnly"
	for _, c := range []struct {
		user, theme, cookie string
		header              []string
	}{
		{"bob", "dark", "zone-theme=dark" + year + "; SameSite=Lax", nil},
		{"bob", "light", "zone-theme=light" + year + "; SameSite=Lax", nil},
		{"alice", "dark", "zone-theme=dark" + year + "; SameSite=Lax", nil},
		{"bob", "dark", "__Host-zone-theme=dark" + year + "; Secure; SameSite=Lax", []string{"X-Forwarded-Proto", "https"}},
		{"bob", "", "zone-theme=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", nil},
		{"bob", "sepia", "zone-theme=; Path=/; Max-Age=0; HttpOnly; SameSite=Lax", nil},
	} {
		w := ask(c.user, "POST", "/appearance", c.theme, c.header...)
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/appearance" || kept(w) != c.cookie {
			t.Errorf("%s chooses %q: %d to %q, cookie %q, want %q", c.user, c.theme, w.Code, w.Header().Get("Location"), kept(w), c.cookie)
		}
	}
	if w := ask("bob", "POST", "/appearance", "dark", "Origin", "http://other.example"); w.Code != http.StatusForbidden || kept(w) != "" {
		t.Errorf("from another site: %d, cookie %q", w.Code, kept(w))
	}
	for _, method := range []string{"GET", "POST"} {
		if w := ask("", method, "/appearance", "dark"); w.Code == http.StatusOK || w.Code == http.StatusSeeOther || kept(w) != "" {
			t.Errorf("%s not signed in: %d, cookie %q", method, w.Code, kept(w))
		}
	}
	if w := ask("bob", "POST", "/logout", "", "Cookie", "zone-theme=dark"); kept(w) != "" {
		t.Errorf("signing out changes the theme: %q", kept(w))
	}
}

// The page marks the choice in effect, one of three.
func TestAppearanceMarksTheChoice(t *testing.T) {
	t.Parallel()
	wk, _ := brokenPastWeb(t)
	bob := gateSession(t, wk, "bob")
	h := web(wk).NewHandler()
	for cookie, label := range map[string]string{"": "Automatic", "zone-theme=light": "Light", "zone-theme=dark": "Dark", "zone-theme=x": "Automatic"} {
		r := httptest.NewRequest("GET", "/appearance", nil)
		r.Host = "localhost:5000"
		r.Header.Set("Cookie", cookie)
		r.AddCookie(bob)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		body := w.Body.String()
		pressed := regexp.MustCompile(`name="theme"[^>]* aria-pressed="true">([^<]+)<`).FindAllStringSubmatch(body, -1)
		if w.Code != http.StatusOK || strings.Count(body, `name="theme"`) != 3 || len(pressed) != 1 || pressed[0][1] != label {
			t.Errorf("%q: status %d, marked %v, want %s", cookie, w.Code, pressed, label)
		}
	}
}
