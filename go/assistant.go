// Connect an assistant (/assistant, docs/spec/mcp.md): whoever is signed
// in makes their MCP token in the browser, as zonewiki user token (with
// users: their own) or zonewiki config token (without: the wiki's) does on
// the host, and revokes it. The token is shown once, with what to give an
// MCP client; Zonewiki keeps its hash. Making one asks for the password again
// (where there is one): a token outlasts the session it was made in, so a
// session someone else got hold of mustn't be enough to make one.
// Beside it there is a second token of the same owner that only reads
// (mcp-read-token; the forms' kind=read), made and revoked the same way.
//
// With OAuth (oauth.go) an assistant needs no token copied: it is given
// the address and its user allows it in the browser. The page lists those
// connections (grants.go), each to be changed (what it may do and see, the
// choices Allow offered) or ended on its own.
package main

import (
	"errors"
	"html/template"
	"net/http"
	"slices"
	"time"
	"zonewiki/internal/settingsfile"
)

func (wk *Wiki) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /assistant", wk.assistantPage)
	mux.HandleFunc("POST /assistant/token", wk.assistantTokenRoute)
	mux.HandleFunc("POST /assistant/revoke", wk.assistantRevokeRoute)
	mux.HandleFunc("POST /assistant/connections/{id}/revoke", wk.assistantDisconnectRoute)
	mux.HandleFunc("POST /assistant/connections/{id}/change", wk.assistantChangeRoute)
}

// assistantView: the page (assistant.html).
type assistantView struct {
	view
	BreadcrumbHTML template.HTML
	URL            string // /mcp's address, as a client is given it
	User           string // whose token it is; "": the wiki's (no users)
	Has            bool   // a token is set
	HasRead        bool   // a token that only reads is set
	Shared         bool   // a shared account's token: not made or revoked here (sharedAccount)
	AskPassword    bool   // making one asks for the password (there is a login)
	Viewer         bool   // their assistant reads, and changes nothing
	Token          string // a token just made, shown once
	TokenReads     bool   // it is the one that only reads
	Done, Error    string // what the last change did, or why it wasn't made
	OAuth          bool   // assistants can sign in through the browser (oauth.go)
	Connections    []grantRow
	Changes        string // where what assistants changed is listed (changes.go); "" without git
}

// grantRow: a connection as Connect an assistant lists it.
type grantRow struct {
	ID, Client, Redirect, Made, Used string
	ReadOnly                         bool
	Sees                             string // what it sees, when that is less than its user does ("": all of it; less.sees)
	had                              less   // what it was given less than its user has
	Reach                            reach  // Change…'s choices (assistantData)
	Open                             bool   // Change… comes back open: a change was refused (Error)
	Error                            string // why
	Changes                          string // what it changed, on Changes (assistantData); "" without git
}

// grantsOf: user's connections, for the page, newest first.
func (wk *Wiki) grantsOf(user string) []grantRow {
	grants, err := wk.readGrants()
	if err != nil {
		logf("%v", err)
	}
	var rows []grantRow
	for _, g := range slices.Backward(grants) {
		if g.User == user {
			used := g.Used
			if day, err := time.Parse("2006-01-02", g.Used); err == nil {
				used = day.Format("2 Jan 2006")
			}
			rows = append(rows, grantRow{ID: g.ID, Client: g.Client, Redirect: g.Redirect,
				Made: g.Made.In(wk.zone()).Format("2 Jan 2006"), Used: used, ReadOnly: g.ReadOnly, Sees: g.sees(), had: g.less})
		}
	}
	return rows
}

// siteURL: path as an address to copy: on base (the base-url setting), or
// on the address the request came in on (r nil: the path alone).
func siteURL(base string, r *http.Request, path string) string {
	if base != "" {
		return base + path
	}
	if r == nil {
		return path
	}
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}

// tokenOwner: whose token the request's is about, as the latest settings
// have them: the user signed in, or with no users the wiki ("", s's own
// token). ok false: the user is no longer there.
func (wk *Wiki) tokenOwner(r *http.Request) (s *Settings, name, kept string, ok bool) {
	s, name, kept, _, ok = wk.tokensOwner(r)
	return s, name, kept, ok
}

// tokensOwner: tokenOwner, with the owner's token that only reads too.
func (wk *Wiki) tokensOwner(r *http.Request) (s *Settings, name, kept, keptRead string, ok bool) {
	s = wk.latestSettings()
	if s.Users == nil {
		return s, "", s.MCPToken, s.MCPReadToken, true
	}
	u := s.Users[userOf(r).Name]
	if u == nil {
		return s, "", "", "", false
	}
	return s, u.Name, u.MCPToken, u.MCPReadToken, true
}

// readKind: the form is about the token that only reads (kind=read).
func readKind(r *http.Request) bool { return r.PostFormValue("kind") == "read" }

func (wk *Wiki) assistantData(r *http.Request) *assistantView {
	s, name, kept, keptRead, _ := wk.tokensOwner(r)
	v := &assistantView{URL: siteURL(s.BaseURL, r, "/mcp"), User: name, Has: kept != "", HasRead: keptRead != "",
		Shared:      s.sharedAccount(name),
		AskPassword: s.authOn(), Viewer: s.isViewer(wk, name), OAuth: oauthOn(s), Connections: wk.grantsOf(name),
		BreadcrumbHTML: wk.breadcrumb(newReq(r), wk.settingsCrumb(newReq(r), "Assistant"), "", false, "", "")}
	for i := range v.Connections {
		c := &v.Connections[i]
		c.Reach, _ = wk.chooseReach(s, userOf(r), c.had, nil)
		c.Reach.Change = true
		if wk.cfg.GitEnabled {
			c.Changes = changesURL(changesOf{By: name, Via: clientName(c.Client)}, 0)
		}
	}
	if wk.cfg.GitEnabled {
		v.Changes = changesURL(changesOf{By: name, Assistant: true}, 0)
	}
	return v
}

func (wk *Wiki) showAssistant(w http.ResponseWriter, r *http.Request, status int, v *assistantView) {
	// The page may hold a token: no cache keeps it.
	w.Header().Set("Cache-Control", "no-store")
	wk.page(w, newReq(r), status, "assistant.html", "Connect an assistant", shell{settings: "assistant"}, v)
}

// assistantPage: GET /assistant. ?done=revoke (revoke-read) says so, from a fixed set
// (a link can't make the page say anything else).
func (wk *Wiki) assistantPage(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := wk.tokenOwner(r); !ok {
		http.NotFound(w, r)
		return
	}
	v := wk.assistantData(r)
	switch done := r.URL.Query().Get("done"); {
	case done == "revoke" && !v.Has:
		v.Done = "Revoked the token: an assistant using it is refused from now on."
	case done == "revoke-read" && !v.HasRead:
		v.Done = "Revoked the token that only reads: an assistant using it is refused from now on."
	case done == "disconnect":
		v.Done = "Ended the connection: that assistant is refused from now on."
	case done == "change":
		v.Done = "Changed what that assistant may do and see, from its next call on."
	}
	wk.showAssistant(w, r, http.StatusOK, v)
}

// passwordAgain: the form's password is the user name's (with no users
// the wiki's), as making a token, allowing an assistant and giving a
// connection more ask: each outlasts the session, so a session someone
// else got hold of mustn't be enough. A wrong one counts against the
// client like a wrong login, so these pages guess a password no faster
// than the login page does; wait > 0: it must wait first (right false).
func (wk *Wiki) passwordAgain(r *http.Request, s *Settings, name string) (right bool, wait time.Duration) {
	hash := s.PasswordHash
	if s.Users != nil {
		hash = ""
		if u := s.Users[name]; u != nil {
			hash = u.PasswordHash
		}
	}
	return wk.loginThrottle.try(wk, wk.clientKey(r), name, func() bool {
		return checkPassword(r.PostFormValue("password"), hash)
	})
}

// sharedTokenMsg: why a shared account's token isn't made or revoked in
// the browser.
func sharedTokenMsg(name string) string {
	return name + " is an account several people sign in to: its token is set by whoever runs this wiki, not here."
}

// refusedShared answers a change to a shared account's token (403, the
// page saying why), before any password is looked at; false: not shared.
func (wk *Wiki) refusedShared(w http.ResponseWriter, r *http.Request, s *Settings, name string) bool {
	if !s.sharedAccount(name) {
		return false
	}
	v := wk.assistantData(r)
	v.Error = sharedTokenMsg(name)
	wk.showAssistant(w, r, http.StatusForbidden, v)
	return true
}

// setToken writes the owner's token (hash; "": none) to the settings
// file: the one that reads and changes, or (read) the one that only reads.
func (wk *Wiki) setToken(r *http.Request, name, hash string, read bool) error {
	return wk.changeSettings(userOf(r).Name, func(f *settingsfile.File) error {
		if name != "" && f.User(name) != nil && truthy(f.User(name).Values["shared"].Value) {
			return errors.New(sharedTokenMsg(name)) // made shared meanwhile
		}
		if hash == "" {
			f.Unset(name, tokenKey(read))
		} else {
			f.Set(name, tokenKey(read), hash)
		}
		return nil
	})
}

// assistantTokenRoute: POST /assistant/token makes a new token, replacing
// the one before, and shows it, once; with kind=read the token that only
// reads, replacing that one. With a login it takes the password
// again; a wrong one counts against the client like a wrong login, so the
// page guesses a password no faster than the login page does.
func (wk *Wiki) assistantTokenRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := wk.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if wk.refusedShared(w, r, s, name) {
		return
	}
	if s.authOn() {
		right, wait := wk.passwordAgain(r, s, name)
		if wait > 0 || !right {
			v, status := wk.assistantData(r), http.StatusForbidden
			v.Error = "Incorrect password: no token was made."
			if wait > 0 {
				v.Error, status = waitMessage(wait), http.StatusTooManyRequests
			}
			wk.showAssistant(w, r, status, v)
			return
		}
	}
	token := newToken()
	if err := wk.setToken(r, name, hashToken(token), readKind(r)); err != nil {
		v := wk.assistantData(r)
		v.Error = err.Error()
		wk.showAssistant(w, r, http.StatusConflict, v)
		return
	}
	v := wk.assistantData(r)
	v.Token, v.TokenReads = token, readKind(r)
	wk.showAssistant(w, r, http.StatusOK, v)
}

// assistantRevokeRoute: POST /assistant/revoke takes the token away (with
// kind=read the one that only reads). No password: it only ends access.
func (wk *Wiki) assistantRevokeRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := wk.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if wk.refusedShared(w, r, s, name) {
		return
	}
	if err := wk.setToken(r, name, "", readKind(r)); err != nil {
		v := wk.assistantData(r)
		v.Error = err.Error()
		wk.showAssistant(w, r, http.StatusConflict, v)
		return
	}
	if readKind(r) {
		http.Redirect(w, r, "/assistant?done=revoke-read", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/assistant?done=revoke", http.StatusSeeOther)
}

// assistantDisconnectRoute: POST /assistant/connections/{id}/revoke ends
// one of the owner's connections (no other's: 404). No password: it only
// ends access.
func (wk *Wiki) assistantDisconnectRoute(w http.ResponseWriter, r *http.Request) {
	_, name, _, ok := wk.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	n, err := wk.revokeGrants(func(g grant) bool { return g.ID == id && g.User == name })
	if err != nil {
		serverError(w, r, err)
		return
	}
	if n == 0 {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/assistant?done=disconnect", http.StatusSeeOther)
}

// assistantChangeRoute: POST /assistant/connections/{id}/change sets what
// one of the owner's connections may do and see (no other's: 404), from
// the choices Allow offered (chooseReach), which go no further than the
// user. What only takes away needs no password; what gives anything back
// or more, a mixed change too, takes it again, as Allow does (refused: the
// page with the form open as chosen, and why). Its tokens stay, and the
// next call with them is asked with what was chosen.
func (wk *Wiki) assistantChangeRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := wk.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	g, found := wk.userGrant(name, id)
	if !found {
		http.NotFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "The form can't be read.", http.StatusBadRequest)
		return
	}
	chosen, to := wk.chooseReach(s, userOf(r), g.less, r.PostForm)
	chosen.Change = true
	// refuse: the page, with the connection's form open and why (kept: as
	// chosen, else as it is now).
	refuse := func(status int, why string, kept bool) {
		v := wk.assistantData(r)
		for i := range v.Connections {
			if c := &v.Connections[i]; c.ID == id {
				c.Open, c.Error = true, why
				if kept {
					c.Reach = chosen
				}
			}
		}
		wk.showAssistant(w, r, status, v)
	}
	if to.beyond(g.less) {
		if r.PostFormValue("password") == "" { // no guess: not counted
			refuse(http.StatusForbidden, "That gives it more than it has: enter your password. Nothing was changed.", true)
			return
		}
		if right, wait := wk.passwordAgain(r, s, name); wait > 0 {
			refuse(http.StatusTooManyRequests, waitMessage(wait), true)
			return
		} else if !right {
			refuse(http.StatusForbidden, "Incorrect password: nothing was changed.", true)
			return
		}
	}
	found, err := wk.reachGrant(name, id, g.less, to)
	switch {
	case errors.Is(err, errGrantChanged):
		refuse(http.StatusConflict, err.Error(), false)
		return
	case err != nil:
		serverError(w, r, err)
		return
	case !found:
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/assistant?done=change", http.StatusSeeOther)
}
