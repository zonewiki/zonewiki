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
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestOAuthClientID(t *testing.T) {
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
	for uri, want := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback":        true,
		"http://localhost:3118/callback":                 true,
		"http://127.0.0.1/callback":                      true,
		"http://[::1]:8080/cb":                           true,
		"http://claude.ai/cb":                            false,
		"http://localhost.evil.example/cb":               false,
		"https://claude.ai/cb#x":                         false,
		"https://user@claude.ai/cb":                      false,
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
		"https://claude.ai:444/cb":              false, // only this computer's port is free
		"https://claude.ai/cb?x=1":              false,
		"http://localhost:3118/callback?x=1":    true,
		"http://localhost:60000/callback?x=1":   true,
		"http://localhost/callback?x=1":         true,
		"http://localhost:60000/callback":       false,
		"http://localhost:60000/other?x=1":      false,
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
	wk := wiki.NewWiki()
	at := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Clock, func() time.Time { return at })
	code := web(wk).newCode(wiki.AuthCode{User: "alice"})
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
	other := web(wk).newCode(wiki.AuthCode{User: "alice"})
	web(wk).takeCode(other)
	if !web(wk).spendCode(other, "g2") {
		t.Error("a code used once is told as copied")
	}
	at = at.Add(codeLifetime)
	if _, ok, copied := web(wk).takeCode(other); ok || copied != "g2" {
		t.Errorf("a code used again gives %q", copied)
	}
	late := web(wk).newCode(wiki.AuthCode{User: "alice"})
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
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol")
	wk.Settings().Users["carol"].Role = people.RoleViewer
	alice := wiki.AsUser("alice")
	spaces := func(g ...string) *[]string {
		g = append([]string{}, g...)
		return &g
	}
	form := func(may string, see ...string) url.Values {
		return url.Values{"may": {may}, "choose": {"1"}, "see": see}
	}
	everything := wiki.Less{}
	for _, c := range []struct {
		name string
		had  wiki.Less
		form url.Values
		want wiki.Less
	}{
		{"nothing posted: as it is", wiki.Less{ReadOnly: true, Spaces: spaces("dev")}, nil, wiki.Less{ReadOnly: true, Spaces: spaces("dev")}},
		{"all ticked on Allow: every space, also later", everything, form("write", "private", "space:main", "space:dev", "space:ops"), everything},
		{"one left out", everything, form("write", "private", "space:main", "space:dev"), wiki.Less{Spaces: spaces("main", "dev")}},
		{"the main space left out", everything, form("write", "private", "space:dev", "space:ops"), wiki.Less{Spaces: spaces("dev", "ops")}},
		{"the main space alone", everything, form("write", "space:main"), wiki.Less{NoPrivate: true, Spaces: spaces("main")}},
		{"none", everything, form("read"), wiki.Less{ReadOnly: true, NoPrivate: true, Spaces: spaces()}},
		{"the one it lacked ticked again: every space", wiki.Less{Spaces: spaces("main", "dev")}, form("write", "private", "space:main", "space:dev", "space:ops"), everything},
		// It had all of hers (and one she has left): all ticked, nothing
		// new, so it isn't handed the spaces she joins later.
		{"all ticked, none new", wiki.Less{Spaces: spaces("main", "dev", "ops", "qa")}, form("write", "private", "space:main", "space:dev", "space:ops"), wiki.Less{Spaces: spaces("main", "dev", "ops")}},
	} {
		_, got, ok := web(wk).chooseReach(wk.Settings(), alice, c.had, c.form)
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v (ok %v), want %+v", c.name, got, ok, c.want)
		}
	}
	// What she doesn't have is refused, the same for a space she isn't in
	// (hr, made for carol), one that isn't (qa), a group's name and a
	// choice that is none.
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol:hr")
	wk.Settings().Users["carol"].Role = people.RoleViewer
	for _, see := range [][]string{{"space:hr"}, {"space:qa"}, {"group:dev"}, {"space:"}, {"everything"}, {"space:main", "space:dev", "space:ops", "space:hr"}} {
		if _, _, ok := web(wk).chooseReach(wk.Settings(), alice, everything, form("write", append([]string{"private"}, see...)...)); ok {
			t.Errorf("%v: taken", see)
		}
	}
	// The form offers the main space first, by its title, then hers A–Z.
	f, _, _ := web(wk).chooseReach(wk.Settings(), alice, wiki.Less{Spaces: spaces("dev")}, nil)
	var offered []string
	for _, sp := range f.Spaces {
		offered = append(offered, fmt.Sprintf("%s %s %v %v %v", sp.Name, sp.Title, sp.Main, sp.Given, sp.Had))
	}
	if want := []string{"main Wiki true false false", "dev dev false true true", "ops ops false false false"}; !slices.Equal(offered, want) {
		t.Errorf("offered: %q, want %q", offered, want)
	}
	// A user who isn't in the main space isn't offered it, and can't give
	// it; a space is offered by its title, with its name.
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, ".zone/spaces/main"), []byte("members = carol:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := wk.SetSpaceTitle("", "dev", "Developers"); err != nil { // takes the main space's file up too
		t.Fatal(err)
	}
	if f, _, _ := web(wk).chooseReach(wk.Settings(), alice, everything, nil); len(f.Spaces) != 2 || f.Spaces[0].Title != "Developers (dev)" {
		t.Errorf("outside the main space, offered: %+v", f.Spaces)
	}
	if _, _, ok := web(wk).chooseReach(wk.Settings(), alice, everything, form("write", "space:main", "space:dev")); ok {
		t.Error("the main space given by who isn't in it")
	}
	// A viewer's only reads, whatever the form says.
	if f, got, _ := web(wk).chooseReach(wk.Settings(), wiki.AsUser("carol"), everything, form("write", "private")); !got.ReadOnly || !f.Viewer || !f.ReadOnly {
		t.Errorf("a viewer's connection: %+v", got)
	}
	// Without users only what it may do is asked.
	wk.Settings().Users = nil
	if f, got, _ := web(wk).chooseReach(wk.Settings(), asker.Asker{}, everything, url.Values{"may": {"read"}, "see": {"private"}}); f.Users || got != (wiki.Less{ReadOnly: true}) {
		t.Errorf("without users: %+v %+v", f, got)
	}

	for _, c := range []struct {
		name    string
		had, to wiki.Less
		gives   bool
	}{
		{"the same", wiki.Less{Spaces: spaces("dev")}, wiki.Less{Spaces: spaces("dev")}, false},
		{"to only read", everything, wiki.Less{ReadOnly: true}, false},
		{"read and change again", wiki.Less{ReadOnly: true}, everything, true},
		{"without the private place", everything, wiki.Less{NoPrivate: true}, false},
		{"the private place again", wiki.Less{NoPrivate: true}, everything, true},
		{"fewer spaces", everything, wiki.Less{Spaces: spaces("dev")}, false},
		{"no space", wiki.Less{Spaces: spaces("dev")}, wiki.Less{Spaces: spaces()}, false},
		{"a space it hadn't", wiki.Less{Spaces: spaces("dev")}, wiki.Less{Spaces: spaces("dev", "ops")}, true},
		{"the main space, which it hadn't", wiki.Less{Spaces: spaces("dev")}, wiki.Less{Spaces: spaces("dev", "main")}, true},
		{"the main space taken away", wiki.Less{Spaces: spaces("dev", "main")}, wiki.Less{Spaces: spaces("dev")}, false},
		{"the main space for a made one", wiki.Less{Spaces: spaces("dev")}, wiki.Less{Spaces: spaces("main")}, true},
		{"every space, where it had some", wiki.Less{Spaces: spaces("dev", "ops")}, everything, true},
		{"mixed: only read, with the private place", wiki.Less{NoPrivate: true}, wiki.Less{ReadOnly: true}, true},
	} {
		if got := c.to.Beyond(c.had); got != c.gives {
			t.Errorf("%s: beyond %v, want %v", c.name, got, c.gives)
		}
	}
}

// A code exchanged as its user is removed: the connection made under the
// old set doesn't work under the new; nor once the name is a new user's.
func TestACodeExchangedAsItsUserGoesMakesNoConnection(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	cb := "https://client.example/cb"
	clientID := oauthClient{Name: "C", Redirects: []string{cb}}.id(sv)
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	code := sv.newCode(wiki.AuthCode{User: "alice", Client: "C", ClientHash: people.HashToken(clientID), RedirectURI: cb,
		RedirectHost: "client.example", Challenge: base64.RawURLEncoding.EncodeToString(sum[:])})
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {cb}, "code_verifier": {verifier}}.Encode()
	req := httptest.NewRequest("POST", "/oauth/token", nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: func() {
		// What the admin page's removal does: the user out, their connections ended.
		change(t, wk, func(f *settingsfile.File) { f.RemoveUser("alice") })()
		wk.RevokeGrantsOf("alice")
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
	if _, _, _, ok := sv.connectionUser(wk.Settings(), tokens.Access); ok {
		t.Error("a connection made for a removed user works")
	}
	// A new user named alice, by an admin: not the one who allowed it.
	change(t, wk, func(f *settingsfile.File) { f.Set("alice", "password", people.HashPassword("other-pw")) })()
	if _, _, _, ok := sv.connectionUser(wk.Settings(), tokens.Access); ok {
		t.Error("a connection made for a removed user works for the new user of that name")
	}
}

// A user taken out of the settings file by hand loses their connections
// with the reload, as one the admin page removes does: else they came
// alive again for a user later made under that name.
func TestAUserRemovedByHandLosesTheirConnections(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+bob)
	yes := func(string) bool { return true }
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.NewGrant(user, "C", people.HashToken("c"), "client.example", wiki.Less{}, yes); err != nil {
			t.Fatal(err)
		}
	}
	wikitest.Rewrite(t, path, bob)
	wk.ReloadSettings()
	if wk.Settings().Users["alice"] != nil {
		t.Fatal("alice wasn't removed")
	}
	grants, _ := wk.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}

// A code exchanged as its user is disabled makes no connection: one made
// under the set the request began with came alive again once they were
// enabled.
func TestACodeExchangedAsItsUserIsDisabledMakesNoConnection(t *testing.T) {
	wk := raceWiki(t)
	sv := web(wk)
	cb := "https://client.example/cb"
	clientID := oauthClient{Name: "C", Redirects: []string{cb}}.id(sv)
	verifier := strings.Repeat("a", 43)
	sum := sha256.Sum256([]byte(verifier))
	code := sv.newCode(wiki.AuthCode{User: "alice", Client: "C", ClientHash: people.HashToken(clientID), RedirectURI: cb,
		RedirectHost: "client.example", Challenge: base64.RawURLEncoding.EncodeToString(sum[:])})
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "client_id": {clientID},
		"redirect_uri": {cb}, "code_verifier": {verifier}}.Encode()
	req := httptest.NewRequest("POST", "/oauth/token", nil)
	req.Body = &swapBody{r: strings.NewReader(form), swap: change(t, wk, func(f *settingsfile.File) { f.Set("alice", "disabled", "yes") })}
	req.ContentLength = int64(len(form))
	req.Host = "localhost:5000"
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sv.NewHandler().ServeHTTP(httptest.NewRecorder(), req)
	if grants, _ := wk.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections made: %+v", grants)
	}
}
