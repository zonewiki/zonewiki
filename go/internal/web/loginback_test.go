package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

var (
	loginBackFormRE = regexp.MustCompile(`<form class="login-form" method="post" action="([^"]*)"`)
	loginBackLinkRE = regexp.MustCompile(`<a class="btn top-signin" href="([^"]*)"`)
)

// Signing in comes back to the address asked, with its query as it was
// sent: by the redirect to the login and by a visitor's Sign in link,
// through the form's own address. What isn't a GET comes back to its path
// alone, and whatever the address holds the way back stays in this wiki.
func TestSigningInComesBackWithTheQuery(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	h := web(wk).NewHandler()
	// signIn: where the login at href leads once alice has signed in.
	signIn := func(asked, href string) string {
		t.Helper()
		u, err := url.Parse(href)
		if err != nil || u.Path != "/login" || u.Host != "" || len(u.Query()) != 1 || u.Fragment != "" {
			t.Errorf("%s: the login's address %q", asked, href)
			return ""
		}
		form := loginBackFormRE.FindStringSubmatch(gatesDo(t, h, "GET", "localhost", href, nil, nil).Body.String())
		if form == nil {
			t.Errorf("%s: no form at %q", asked, href)
			return ""
		}
		w := gatesDo(t, h, "POST", "localhost", html.UnescapeString(form[1]), nil, url.Values{"username": {"alice"}, "password": {"alice-pw"}})
		if w.Code != http.StatusFound || w.Header().Get("Set-Cookie") == "" {
			t.Errorf("%s: signing in: %d", asked, w.Code)
		}
		return w.Header().Get("Location")
	}
	for _, c := range []struct{ method, asked, back string }{
		{"GET", "/tasks?list=dev/x", "/tasks?list=dev/x"},
		{"HEAD", "/tasks?list=dev/x", "/tasks?list=dev/x"},
		{"GET", "/search?q=a%26b%3Dc%23d+e%20f%2Bg%25&unlinked=1", "/search?q=a%26b%3Dc%23d+e%20f%2Bg%25&unlinked=1"},
		{"GET", "/page/main/new?on=main/p&next=//evil.example", "/page/main/new?on=main/p&next=//evil.example"},
		{"GET", "/page/main/why%3F%20%C3%BC?hl=x", "/page/main/why%3F%20%C3%BC?hl=x"}, // a "?" of the name's begins no query
		{"GET", `/search?q=a\b`, "/search?q=a%5Cb"},                                   // as a browser sends one typed in its address bar
		{"GET", "/search?q=%0D%0ASet-Cookie:x%5C", "/search?q=%0D%0ASet-Cookie:x%5C"},
		{"GET", "/tasks?", "/tasks"},
		{"POST", "/tasks?list=dev/x", "/tasks"},
		{"GET", "//evil.example/x?y=1", "/"},
		{"GET", "/%5Cevil.example?y=1", "/%5Cevil.example?y=1"}, // encoded, a browser reads no "\" in it
		{"GET", "/%2Fevil.example?y=1", "/%2Fevil.example?y=1"}, // nor a second "/"
	} {
		r := httptest.NewRequest(c.method, "/", nil)
		r.Host = "localhost"
		var err error
		if r.URL, err = url.ParseRequestURI(c.asked); err != nil { // as the server reads a request's line
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusFound {
			t.Errorf("%s %s: %d", c.method, c.asked, w.Code)
			continue
		}
		if back := signIn(c.asked, w.Header().Get("Location")); back != c.back {
			t.Errorf("%s %s comes back to %q, not %q", c.method, c.asked, back, c.back)
		}
	}
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	for _, asked := range []string{"/search?q=a%26b+c%22%3E", "/help?hl=a+b", "/help", "/page/nowhere/x?hl=a+b", "/folder/nowhere"} {
		link := loginBackLinkRE.FindStringSubmatch(gatesDo(t, h, "GET", "localhost", asked, nil, nil).Body.String())
		if link == nil {
			t.Errorf("%s: no Sign in for a visitor", asked)
			continue
		}
		if back := signIn(asked, html.UnescapeString(link[1])); back != asked {
			t.Errorf("a visitor's Sign in on %s comes back to %q", asked, back)
		}
	}
}
