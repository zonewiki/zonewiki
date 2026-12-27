package web

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestOAuthClientID(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	old := wk.SessionKey
	wk.SessionKey = []byte("a key for the test")
	defer func() { wk.SessionKey = old }()
	c := oauthClient{Name: "Claude", Redirects: []string{"https://claude.ai/api/mcp/auth_callback"}}
	id := c.id(web(wk))
	got, ok := web(wk).clientOf(id)
	if !ok || got.Name != c.Name || len(got.Redirects) != 1 || got.Redirects[0] != c.Redirects[0] {
		t.Fatalf("clientOf(%q) = %+v, %v", id, got, ok)
	}
	evil := oauthClient{Name: "Claude", Redirects: []string{"https://evil.example/cb"}}.id(web(wk))
	forged := evil[:strings.LastIndex(evil, ".")] + id[strings.LastIndex(id, "."):]
	for _, bad := range []string{"", "zc1.", "zc1.x.y", id[:len(id)-1], forged, strings.TrimPrefix(id, clientIDPrefix)} {
		if _, ok := web(wk).clientOf(bad); ok {
			t.Errorf("clientOf(%q) is a client", bad)
		}
	}
	wk.SessionKey = []byte("another wiki's key")
	if _, ok := web(wk).clientOf(id); ok {
		t.Error("a client id signed with another key is a client")
	}
}

func TestOAuthRedirects(t *testing.T) {
	t.Parallel()
	for uri, want := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback":        true,
		"http://localhost:3118/callback":                 true,
		"http://127.0.0.1/callback":                      true,
		"http://[::1]:8080/cb":                           true,
		"http://claude.ai/cb":                            false,
		"http://localhost.evil.example/cb":               false,
		"https://claude.ai/cb#x":                         false,
		"https://user@claude.ai/cb":                      false,
		"https://user:pw@claude.ai/cb":                   false,
		"https://cl\u0430ude.ai/cb":                      false, // a look-alike name (a Cyrillic а)
		"https://cl%D0%B0ude.ai/cb":                      false, // and escaped
		"cursor://x/cb":                                  false,
		"javascript:alert(1)":                            false,
		"https:///cb":                                    false,
		"":                                               false,
		"https://a.example/" + strings.Repeat("x", 1000): false,
	} {
		if got := validRedirect(uri); got != want {
			t.Errorf("validRedirect(%q) = %v, want %v", uri, got, want)
		}
	}
	c := oauthClient{Redirects: []string{"https://claude.ai/cb", "http://localhost:3118/callback?x=1"}}
	for uri, want := range map[string]bool{
		"https://claude.ai/cb":                  true,
		"https://claude.ai/cb/":                 false,
		"https://claude.ai/CB":                  false,
		"https://claude.ai:444/cb":              false, // only this computer's port is free
		"https://claude.ai/cb?x=1":              false,
		"http://localhost:3118/callback?x=1":    true,
		"http://localhost:60000/callback?x=1":   true,
		"http://localhost/callback?x=1":         true,
		"http://localhost:60000/callback":       false,
		"http://localhost:60000/other?x=1":      false,
		"http://localhost:60000/callback/o?x=1": false,
		"http://127.0.0.1:3118/callback?x=1":    false,
		"https://localhost:3118/callback?x=1":   false,
		"http://localhost:3118/callback?x=1#f":  false,
		"http://evil.example:3118/callback?x=1": false,
	} {
		if got := c.allows(uri); got != want {
			t.Errorf("allows(%q) = %v, want %v", uri, got, want)
		}
	}
}

// The answer's address: the redirect URI's own query kept, the answer
// set over it, state only when the request had one, iss always.
func TestOAuthAnswerAt(t *testing.T) {
	t.Parallel()
	to, _ := url.Parse("http://127.0.0.1:3000/cb?app=x&code=old")
	got, _ := url.Parse(answerAt(to, "s-1", "https://wiki.example.org", "code", "c-1"))
	if want := (url.Values{"app": {"x"}, "code": {"c-1"}, "state": {"s-1"}, "iss": {"https://wiki.example.org"}}); got.Host != "127.0.0.1:3000" ||
		got.Path != "/cb" || !reflect.DeepEqual(got.Query(), want) {
		t.Errorf("%s", got)
	}
	got, _ = url.Parse(answerAt(to, "", "https://wiki.example.org", "error", "access_denied"))
	if q := got.Query(); q.Has("state") || q.Get("error") != "access_denied" || q.Get("code") != "old" {
		t.Errorf("without state: %s", got)
	}
	if to.RawQuery != "app=x&code=old" {
		t.Errorf("the redirect URI was changed: %s", to)
	}
}

func TestPKCE(t *testing.T) {
	t.Parallel()
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if !pkceMatches(verifier, challenge) {
		t.Error("the verifier doesn't match its challenge")
	}
	for _, bad := range []string{"", "short", strings.Repeat("b", 43), strings.Repeat("a", 129), challenge} {
		if pkceMatches(bad, challenge) {
			t.Errorf("pkceMatches(%q) is true", bad)
		}
	}
}

func TestAuthCodes(t *testing.T) {
	t.Parallel()
	wk := wiki.NewWiki()
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	code := web(wk).newCode(access.AuthCode{User: "alice"})
	if c, ok, _ := web(wk).takeCode(code); !ok || c.User != "alice" {
		t.Fatalf("takeCode = %+v, %v", c, ok)
	}
	// Used again while its connection is made: spendCode says so.
	if _, ok, copied := web(wk).takeCode(code); ok || copied != "" {
		t.Error("a code works twice")
	}
	if web(wk).spendCode(code, "g1") {
		t.Error("a code used again while its connection was made isn't told")
	}
	// Used again after: the connection made with it, for the caller to end,
	// also after the code's minute.
	other := web(wk).newCode(access.AuthCode{User: "alice"})
	web(wk).takeCode(other)
	if !web(wk).spendCode(other, "g2") {
		t.Error("a code used once is told as copied")
	}
	at = at.Add(codeLifetime)
	if _, ok, copied := web(wk).takeCode(other); ok || copied != "g2" {
		t.Errorf("a code used again gives %q", copied)
	}
	late := web(wk).newCode(access.AuthCode{User: "alice"})
	at = at.Add(codeLifetime)
	if _, ok, _ := web(wk).takeCode(late); ok {
		t.Error("a code works after a minute")
	}
	if _, ok, _ := web(wk).takeCode(""); ok {
		t.Error("no code is a code")
	}
}

// What a connection may do and see, as the form on Allow and Change… sets
// it (chooseReach), and which change gives it more (beyond): what its user
// may take away without the password and give only with it. The main
// space is a space of hers there like any other, by its name main; a space
// she isn't in, or one that isn't, is refused alike, and gives nothing.
func TestAConnectionsReach(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	alice := access.AsUser("alice")
	spaces := func(g ...string) *[]string {
		g = append([]string{}, g...)
		return &g
	}
	form := func(may string, see ...string) url.Values {
		return url.Values{"may": {may}, "see-spaces": {"some"}, "see": see}
	}
	all := func(may string, see ...string) url.Values {
		f := form(may, see...)
		f.Set("see-spaces", "all")
		return f
	}
	everything := access.Less{}
	for _, c := range []struct {
		name string
		had  access.Less
		form url.Values
		want access.Less
	}{
		{"nothing posted: as it is", access.Less{ReadOnly: true, Spaces: spaces("dev")}, nil, access.Less{ReadOnly: true, Spaces: spaces("dev")}},
		{"every space, also later", everything, all("write", "private", "space:main", "space:dev", "space:ops"), everything},
		{"every space, whatever is ticked under the other choice, one gone since too", everything, all("read", "space:dev", "space:qa"), access.Less{ReadOnly: true, NoPrivate: true}},
		{"every space, where it had some", access.Less{Spaces: spaces("dev")}, all("write", "private"), everything},
		{"all ticked: those by name, none she joins later", everything, form("write", "private", "space:main", "space:dev", "space:ops"), access.Less{Spaces: spaces("main", "dev", "ops")}},
		{"a form that doesn't say which", everything, url.Values{"may": {"write"}, "see": {"private", "space:main", "space:dev", "space:ops"}}, access.Less{Spaces: spaces("main", "dev", "ops")}},
		{"one that says neither", everything, url.Values{"may": {"write"}, "see-spaces": {"every"}, "see": {"private"}}, access.Less{Spaces: spaces()}},
		{"one left out", everything, form("write", "private", "space:main", "space:dev"), access.Less{Spaces: spaces("main", "dev")}},
		{"the main space left out", everything, form("write", "private", "space:dev", "space:ops"), access.Less{Spaces: spaces("dev", "ops")}},
		{"the main space alone", everything, form("write", "space:main"), access.Less{NoPrivate: true, Spaces: spaces("main")}},
		{"none", everything, form("read"), access.Less{ReadOnly: true, NoPrivate: true, Spaces: spaces()}},
		{"what it may do left out, as by the form a viewer had: only reads", everything, url.Values{"see-spaces": {"all"}, "see": {"private"}}, access.Less{ReadOnly: true}},
		{"the one it lacked ticked again", access.Less{Spaces: spaces("main", "dev")}, form("write", "private", "space:main", "space:dev", "space:ops"), access.Less{Spaces: spaces("main", "dev", "ops")}},
		{"it had no space, all ticked", access.Less{Spaces: spaces()}, form("write", "private", "space:main", "space:dev", "space:ops"), access.Less{Spaces: spaces("main", "dev", "ops")}},
		{"all ticked, none new", access.Less{Spaces: spaces("main", "dev", "ops", "qa")}, form("write", "private", "space:main", "space:dev", "space:ops"), access.Less{Spaces: spaces("main", "dev", "ops")}},
	} {
		_, got, ok := web(wk).chooseReach(wk.Store.Settings(), alice, c.had, c.form)
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v (ok %v), want %+v", c.name, got, ok, c.want)
		}
	}
	// What she doesn't have is refused, the same for a space she isn't in
	// (hr, made for carol), one that isn't (qa), a group's name and a
	// choice that is none.
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol:hr", "dave")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	for _, see := range [][]string{{"space:hr"}, {"space:qa"}, {"group:dev"}, {"space:"}, {"everything"}, {"space:main", "space:dev", "space:ops", "space:hr"}} {
		if _, _, ok := web(wk).chooseReach(wk.Store.Settings(), alice, everything, form("write", append([]string{"private"}, see...)...)); ok {
			t.Errorf("%v: taken", see)
		}
	}
	// The form offers the main space first, by its title, then hers A–Z.
	f, _, _ := web(wk).chooseReach(wk.Store.Settings(), alice, access.Less{Spaces: spaces("dev")}, nil)
	var offered []string
	for _, sp := range f.Spaces {
		offered = append(offered, fmt.Sprintf("%s %s %v %v %v", sp.Name, sp.Title, sp.Main, sp.Given, sp.Had))
	}
	if want := []string{"main Wiki true false false", "dev dev false true true", "ops ops false false false"}; !slices.Equal(offered, want) {
		t.Errorf("offered: %q, want %q", offered, want)
	}
	// Spaces it has that she isn't in are counted, not offered.
	for left, had := range map[int]access.Less{0: everything, 1: {Spaces: spaces("dev", "hr")}, 2: {Spaces: spaces("hr", "qa")}} {
		if f, _, _ := web(wk).chooseReach(wk.Store.Settings(), alice, had, nil); f.Left != left || len(f.Spaces) != 3 {
			t.Errorf("has %d she isn't in: said %d, offered %+v", left, f.Left, f.Spaces)
		}
	}
	// A user who isn't in the main space isn't offered it, and can't give
	// it; a space is offered by its title, with its name.
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, ".zone/spaces/main"), []byte("members = carol:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.Access.SetSpaceTitle("", "dev", "Developers", nil); err != nil { // takes the main space's file up too
		t.Fatal(err)
	}
	if f, _, _ := web(wk).chooseReach(wk.Store.Settings(), alice, everything, nil); len(f.Spaces) != 2 || f.Spaces[0].Title != "Developers (dev)" {
		t.Errorf("outside the main space, offered: %+v", f.Spaces)
	}
	if _, _, ok := web(wk).chooseReach(wk.Store.Settings(), alice, everything, form("write", "space:main", "space:dev")); ok {
		t.Error("the main space given by who isn't in it")
	}
	// In no space now, dave is offered none: only the choice of every space
	// gives him those he joins later.
	for _, c := range []struct {
		name string
		form url.Values
		want access.Less
	}{
		{"every space", all("write", "private"), everything},
		{"his private pages alone", form("write", "private"), access.Less{Spaces: spaces()}},
		{"nothing ticked", form("write"), access.Less{NoPrivate: true, Spaces: spaces()}},
	} {
		f, got, ok := web(wk).chooseReach(wk.Store.Settings(), access.AsUser("dave"), everything, c.form)
		if !ok || len(f.Spaces) != 0 || !reflect.DeepEqual(got, c.want) {
			t.Errorf("in no space, %s: %+v (ok %v, offered %+v), want %+v", c.name, got, ok, f.Spaces, c.want)
		}
	}
	// A viewer's only reads, whatever the form says.
	if f, got, _ := web(wk).chooseReach(wk.Store.Settings(), access.AsUser("carol"), everything, form("write", "private")); !got.ReadOnly || !f.Viewer || !f.ReadOnly {
		t.Errorf("a viewer's connection: %+v", got)
	}
	for _, c := range []struct {
		name    string
		had, to access.Less
		gives   bool
	}{
		{"the same", access.Less{Spaces: spaces("dev")}, access.Less{Spaces: spaces("dev")}, false},
		{"to only read", everything, access.Less{ReadOnly: true}, false},
		{"read and change again", access.Less{ReadOnly: true}, everything, true},
		{"without the private place", everything, access.Less{NoPrivate: true}, false},
		{"the private place again", access.Less{NoPrivate: true}, everything, true},
		{"fewer spaces", everything, access.Less{Spaces: spaces("dev")}, false},
		{"no space", access.Less{Spaces: spaces("dev")}, access.Less{Spaces: spaces()}, false},
		{"a space it hadn't", access.Less{Spaces: spaces("dev")}, access.Less{Spaces: spaces("dev", "ops")}, true},
		{"the main space, which it hadn't", access.Less{Spaces: spaces("dev")}, access.Less{Spaces: spaces("dev", "main")}, true},
		{"the main space taken away", access.Less{Spaces: spaces("dev", "main")}, access.Less{Spaces: spaces("dev")}, false},
		{"the main space for a made one", access.Less{Spaces: spaces("dev")}, access.Less{Spaces: spaces("main")}, true},
		{"every space, where it had some", access.Less{Spaces: spaces("dev", "ops")}, everything, true},
		{"mixed: only read, with the private place", access.Less{NoPrivate: true}, access.Less{ReadOnly: true}, true},
	} {
		if got := c.to.Beyond(c.had); got != c.gives {
			t.Errorf("%s: beyond %v, want %v", c.name, got, c.gives)
		}
	}
}

// A code exchanged as its user is removed: the connection made under the
// old set doesn't work under the new; nor once the name is a new user's.
func TestACodeExchangedAsItsUserGoesMakesNoConnection(t *testing.T) {
	t.Parallel()
	wk := raceWiki(t)
	sv := web(wk)
	cb := "https://client.example/cb"
	clientID := oauthClient{Name: "C", Redirects: []string{cb}}.id(sv)
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	code := sv.newCode(access.AuthCode{User: "alice", Client: "C", ClientHash: people.HashToken(clientID), RedirectURI: cb,
		RedirectHost: "client.example", Challenge: base64.RawURLEncoding.EncodeToString(sum[:])})
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {cb}, "code_verifier": {verifier}}.Encode()
	req := httptest.NewRequest("POST", "/oauth/token", nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		// What the admin page's removal does: the user out, their connections ended.
		change(t, wk, func(f *settingsfile.File) { f.RemoveUser("alice") })()
		wk.Access.RevokeGrantsOf("alice")
	}}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	sv.NewHandler().ServeHTTP(w, req)
	var tokens struct {
		Access string `json:"access_token"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &tokens)
	if tokens.Access == "" {
		t.Logf("no tokens: %d %s", w.Code, w.Body.String())
		return
	}
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), tokens.Access); ok {
		t.Error("a connection made for a removed user works")
	}
	// A new user named alice, by an admin: not the one who allowed it.
	change(t, wk, func(f *settingsfile.File) { f.Set("alice", "password", people.HashPassword("other-pw")) })()
	if _, _, _, ok := sv.connectionUser(wk.Store.Settings(), tokens.Access); ok {
		t.Error("a connection made for a removed user works for the new user of that name")
	}
}

// A code exchanged as its user is disabled makes no connection: one made
// under the set the request began with came alive again once they were
// enabled.
func TestACodeExchangedAsItsUserIsDisabledMakesNoConnection(t *testing.T) {
	t.Parallel()
	wk := raceWiki(t)
	sv := web(wk)
	cb := "https://client.example/cb"
	clientID := oauthClient{Name: "C", Redirects: []string{cb}}.id(sv)
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	code := sv.newCode(access.AuthCode{User: "alice", Client: "C", ClientHash: people.HashToken(clientID), RedirectURI: cb,
		RedirectHost: "client.example", Challenge: base64.RawURLEncoding.EncodeToString(sum[:])})
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {cb}, "code_verifier": {verifier}}.Encode()
	req := httptest.NewRequest("POST", "/oauth/token", nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: change(t, wk, func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") })}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sv.NewHandler().ServeHTTP(httptest.NewRecorder(), req)
	if grants, _ := wk.Access.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections made: %+v", grants)
	}
}
