// Connect an assistant (/assistant, docs/spec/mcp.md): whoever is signed
// in makes their MCP token in the browser, as zonewiki user token NAME
// does on the host, and revokes it. The token is shown once, with what to
// give an MCP client; Zonewiki keeps its hash. Making one asks for the
// password again: a token outlasts the session it was made in, so a
// session someone else got hold of mustn't be enough to make one.
// Beside it there is a second token of the same owner that only reads
// (mcp-read-token; the forms' kind=read), made and revoked the same way.
//
// With OAuth (oauth.go) an assistant needs no token copied: it is given
// the address and its user allows it in the browser. The page lists those
// connections (grants.go), each to be changed (what it may do and see, the
// choices Allow offered) or ended on its own.

package web

import (
	"errors"
	"html/template"
	"net/http"
	"slices"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

func (sv *Server) assistantRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /assistant", sv.assistantPage)
	mux.HandleFunc("POST /assistant/token", sv.assistantTokenRoute)
	mux.HandleFunc("POST /assistant/revoke", sv.assistantRevokeRoute)
	mux.HandleFunc("POST /assistant/connections/{id}/revoke", sv.assistantDisconnectRoute)
	mux.HandleFunc("POST /assistant/connections/{id}/change", sv.assistantChangeRoute)
}

// assistantView: the page (assistant.html).
type assistantView struct {
	view
	BreadcrumbHTML template.HTML
	URL            string // /mcp's address, as a client is given it
	User           string // whose token it is
	Has            bool   // a token is set
	HasRead        bool   // a token that only reads is set
	Shared         bool   // a shared account's token: not made or revoked here (SharedAccount)
	Viewer         bool   // their assistant reads, and changes nothing
	Token          string // a token just made, shown once
	TokenReads     bool   // it is the one that only reads
	Done, Error    string // what the last change did, or why it wasn't made
	TokenError     string // why the token's form was refused: its row comes back open
	ReadError      string // the same for the token that only reads
	OAuth          bool   // assistants can sign in through the browser (oauth.go)
	Connections    []grantRow
	Unreadable     bool // the connections can't be read: none are listed, though some may work
	// Guide: the wiki's guide, which their assistants follow; nil where there is none.
	Guide   *news.WikiGuideNow
	Changes string // where what assistants changed is listed (changes.go); "" without git
}

// grantRow: a connection as Connect an assistant lists it.
type grantRow struct {
	ID, Client, Redirect, Made, Used string
	ReadOnly                         bool
	Sees                             string      // what it sees, when that is less than its user does ("": all of it; ReachSaid)
	had                              access.Less // what it was given less than its user has
	Reach                            reach       // Change…'s choices (assistantData)
	Open                             bool        // Change… comes back open: a change was refused (Error)
	Error                            string      // why
	Changed                          bool        // just changed: its row says so
	Changes                          string      // what it changed, on Changes (assistantData); "" without git
}

// grantsOf: user's connections, for the page, newest first; err: the
// list can't be read (logged), so none are listed though some may work.
func (sv *Server) grantsOf(user access.Asker) (rows []grantRow, err error) {
	grants, err := sv.wk.Access.ReadGrants()
	if err != nil {
		oplog.Logf("%v", err)
	}
	for _, g := range slices.Backward(grants) {
		if g.User == user.Name {
			used := g.Used
			if day, err := time.Parse("2006-01-02", g.Used); err == nil {
				used = day.Format("2 Jan 2006")
			}
			rows = append(rows, grantRow{ID: g.ID, Client: g.Client, Redirect: g.Redirect,
				Made: g.Made.In(sv.wk.Store.Zone()).Format("2 Jan 2006"), Used: used, ReadOnly: g.ReadOnly, Sees: sv.wk.Access.ReachSaid(user, g.Less), had: g.Less})
		}
	}
	return rows, err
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

// tokenOwner: whose token the request's is about, as the settings in effect
// have them: the user signed in. ok false: the user is no longer there,
// or no user is signed in (a token is always a user's).
func (sv *Server) tokenOwner(r *http.Request) (s *wiki.Settings, name, kept string, ok bool) {
	s, name, kept, _, ok = sv.tokensOwner(r)
	return s, name, kept, ok
}

// tokensOwner: tokenOwner, with the owner's token that only reads too.
func (sv *Server) tokensOwner(r *http.Request) (s *wiki.Settings, name, kept, keptRead string, ok bool) {
	s = sv.wk.Store.Settings()
	u := s.Users[userOf(r).Name]
	if u == nil {
		return s, "", "", "", false
	}
	return s, u.Name, u.MCPToken, u.MCPReadToken, true
}

// readKind: the form is about the token that only reads (kind=read).
func readKind(r *http.Request) bool { return r.PostFormValue("kind") == "read" }

func (sv *Server) assistantData(r *http.Request) *assistantView {
	s, name, kept, keptRead, _ := sv.tokensOwner(r)
	rq := sv.newReq(r)
	v := &assistantView{URL: siteURL(s.BaseURL, r, "/mcp"), User: name, Has: kept != "", HasRead: keptRead != "",
		Shared: s.SharedAccount(name),
		Viewer: sv.wk.Access.IsViewer(s, name), OAuth: oauthOn(s),
		BreadcrumbHTML: sv.breadcrumb(rq, sv.settingsCrumb(rq, "Assistant"), "", false, "", ""),
		Guide:          sv.wk.News.WikiGuideFor(rq)}
	var err error
	v.Connections, err = sv.grantsOf(userOf(r))
	v.Unreadable = err != nil
	for i := range v.Connections {
		c := &v.Connections[i]
		c.Reach, _, _ = sv.chooseReach(s, userOf(r), c.had, nil)
		c.Reach.Change = true
		if sv.wk.Store.Cfg.Caps.History {
			c.Changes = changesURL(wiki.ChangesOf{By: name, Via: history.ClientName(c.Client)}, 0)
		}
	}
	if sv.wk.Store.Cfg.Caps.History {
		v.Changes = changesURL(wiki.ChangesOf{By: name, Assistant: true}, 0)
	}
	return v
}

// tokenRefused: the page, the form's token's row open with why; at the top
// for an account made shared meanwhile, whose row has no form.
func (sv *Server) tokenRefused(w http.ResponseWriter, r *http.Request, status int, why string) {
	v := sv.assistantData(r)
	switch {
	case v.Shared:
		v.Error = why
	case readKind(r):
		v.ReadError = why
	default:
		v.TokenError = why
	}
	sv.showAssistant(w, r, status, v)
}

func (sv *Server) showAssistant(w http.ResponseWriter, r *http.Request, status int, v *assistantView) {
	// The page may hold a token: no cache keeps it.
	w.Header().Set("Cache-Control", "no-store")
	sv.page(w, sv.newReq(r), status, "assistant.html", "Connect an assistant", shell{settings: "assistant"}, v)
}

// assistantPage: GET /assistant. ?done=revoke (revoke-read) says so, from a fixed set
// (a link can't make the page say anything else).
func (sv *Server) assistantPage(w http.ResponseWriter, r *http.Request) {
	if _, _, _, ok := sv.tokenOwner(r); !ok {
		http.NotFound(w, r)
		return
	}
	v := sv.assistantData(r)
	switch done := r.URL.Query().Get("done"); {
	case done == "revoke" && !v.Has:
		v.Done = "Revoked the token: an assistant using it is refused from now on."
	case done == "revoke-read" && !v.HasRead:
		v.Done = "Revoked the token that only reads: an assistant using it is refused from now on."
	case done == "disconnect":
		v.Done = "Ended the connection: that assistant is refused from now on."
	case done == "change":
		for i := range v.Connections { // said at its row
			c := &v.Connections[i]
			c.Changed = c.ID == r.URL.Query().Get("connection")
		}
	}
	sv.showAssistant(w, r, http.StatusOK, v)
}

// widerWrong: a connection isn't given more, for the password.
const widerWrong = "Incorrect password: nothing was changed."

// widerRefused: why the form doesn't give a connection of name's more, for
// the password it brings, and the status; "" where it does.
func (sv *Server) widerRefused(r *http.Request, s *wiki.Settings, name string) (status int, why string) {
	if r.PostFormValue("password") == "" { // no guess: not counted
		return http.StatusForbidden, "That gives it more than it has: enter your password. Nothing was changed."
	}
	switch right, wait := sv.passwordAgain(r, s, name); {
	case wait > 0:
		return http.StatusTooManyRequests, waitMessage(wait)
	case !right:
		return http.StatusForbidden, widerWrong
	}
	return 0, ""
}

// passwordAgain: the form's password is the user name's, as making a token, allowing an assistant and giving a
// connection more ask: each outlasts the session, so a session someone
// else got hold of mustn't be enough. A wrong one counts against the
// client like a wrong login, so these pages guess a password no faster
// than the login page does; wait > 0: it must wait first (right false).
func (sv *Server) passwordAgain(r *http.Request, s *wiki.Settings, name string) (right bool, wait time.Duration) {
	hash := "" // no user: no password is right
	if u := s.Users[name]; u != nil {
		hash = u.PasswordHash
	}
	return sv.loginThrottle.Try(sv.wk.Store, sv.clientKey(r), name, func() bool {
		return people.CheckPassword(r.PostFormValue("password"), hash)
	})
}

// sharedTokenMsg: why a shared account's token isn't made or revoked in
// the browser.
func sharedTokenMsg(name string) string {
	return name + " is an account several people sign in to: its token is set by whoever runs this wiki, not here."
}

// refusedShared answers a change to a shared account's token (403, the
// page saying why), before any password is looked at; false: not shared.
func (sv *Server) refusedShared(w http.ResponseWriter, r *http.Request, s *wiki.Settings, name string) bool {
	if !s.SharedAccount(name) {
		return false
	}
	sv.tokenRefused(w, r, http.StatusForbidden, sharedTokenMsg(name))
	return true
}

// setToken writes the owner's token (hash; "": none) to the settings
// file: the one that reads and changes, or (read) the one that only reads.
// name is no user in the file (removed meanwhile, or ""): nothing is
// written, else it made a section without a password, or a top-level token.
// A token made asks passwordStill of the password checked for it (its
// hash); taking one away asks for none. Said done only where it is in
// effect (TookEffect): the token made is the one that works, the one taken
// away works no more (another may have come right after).
func (sv *Server) setToken(r *http.Request, name, checked, hash string, read bool) error {
	was := ""
	err := sv.wk.Spaces.ChangeSettings(userOf(r).Name, func(f *settingsfile.File) error {
		if name == "" || f.User(name) == nil {
			return errors.New("That account is no user of this wiki any more: no token was changed.")
		}
		if people.Truthy(f.User(name).Values["shared"].Value) {
			return errors.New(sharedTokenMsg(name)) // made shared meanwhile
		}
		if hash == "" {
			was = f.User(name).Values[people.TokenKey(read)].Value
			f.Unset(name, people.TokenKey(read))
			return nil
		}
		if err := passwordStill(f, name, checked, sharedTokenMsg(name), "Incorrect password: no token was made."); err != nil {
			return err
		}
		f.Set(name, people.TokenKey(read), hash)
		return nil
	})
	if err != nil {
		return err
	}
	return sv.wk.Spaces.TookEffect(name, "token", func(now *wiki.User) bool {
		if now == nil {
			return hash == "" // no user, no token
		}
		kept := now.MCPToken
		if read {
			kept = now.MCPReadToken
		}
		if hash == "" {
			return was == "" || kept != was
		}
		return kept == hash
	})
}

// assistantTokenRoute: POST /assistant/token makes a new token, replacing
// the one before, and shows it, once; with kind=read the token that only
// reads, replacing that one. It takes the password again; a wrong one counts against the client like a wrong login, so the
// page guesses a password no faster than the login page does.
func (sv *Server) assistantTokenRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := sv.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if sv.refusedShared(w, r, s, name) || !formRead(w, r) {
		return
	}
	right, wait := sv.passwordAgain(r, s, name)
	switch {
	case wait > 0:
		sv.tokenRefused(w, r, http.StatusTooManyRequests, waitMessage(wait))
		return
	case !right:
		sv.tokenRefused(w, r, http.StatusForbidden, "Incorrect password: no token was made.")
		return
	}
	token := store.NewToken()
	if err := sv.setToken(r, name, s.Users[name].PasswordHash, people.HashToken(token), readKind(r)); err != nil {
		sv.tokenRefused(w, r, refusedStatus(err), sv.withoutDataPath(err))
		return
	}
	v := sv.assistantData(r)
	v.Token, v.TokenReads = token, readKind(r)
	sv.showAssistant(w, r, http.StatusOK, v)
}

// assistantRevokeRoute: POST /assistant/revoke takes the token away (with
// kind=read the one that only reads). No password: it only ends access.
func (sv *Server) assistantRevokeRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := sv.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if sv.refusedShared(w, r, s, name) || !formRead(w, r) {
		return
	}
	if err := sv.setToken(r, name, "", "", readKind(r)); err != nil {
		sv.tokenRefused(w, r, http.StatusConflict, sv.withoutDataPath(err))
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
func (sv *Server) assistantDisconnectRoute(w http.ResponseWriter, r *http.Request) {
	_, name, _, ok := sv.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	n, err := sv.wk.Access.RevokeGrants(func(g access.Grant) bool { return g.ID == id && g.User == name })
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
func (sv *Server) assistantChangeRoute(w http.ResponseWriter, r *http.Request) {
	s, name, _, ok := sv.tokenOwner(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id := r.PathValue("id")
	g, found := sv.wk.Access.UserGrant(name, id)
	if !found {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r, "see-spaces") { // always sent; without it, what it sees isn't said
		return
	}
	chosen, to, yours := sv.chooseReach(s, userOf(r), g.Less, r.PostForm)
	chosen.Change = true
	// refuse: the page, with the connection's form open and why (kept: as
	// chosen, else as it is now).
	refuse := func(status int, why string, kept bool) {
		v := sv.assistantData(r)
		for i := range v.Connections {
			if c := &v.Connections[i]; c.ID == id {
				c.Open, c.Error = true, why
				if kept {
					c.Reach = chosen
				}
			}
		}
		sv.showAssistant(w, r, status, v)
	}
	if !yours {
		refuse(http.StatusForbidden, notYourSpace+" Nothing was changed.", true)
		return
	}
	// back: the page, at the connection's row.
	back := func(done string) {
		http.Redirect(w, r, "/assistant"+done+"#connection-"+id, http.StatusSeeOther)
	}
	if to.Same(g.Less) { // as it is: nothing changed, and none is said to be
		back("")
		return
	}
	if to.Beyond(g.Less) {
		if status, why := sv.widerRefused(r, s, name); why != "" {
			refuse(status, why, true)
			return
		}
	}
	found, err := sv.wk.Access.ReachGrant(name, id, g.Less, to, func() error { return sv.passwordStands(s, name, widerWrong) })
	switch {
	case errors.As(err, new(oldPassword)):
		refuse(refusedStatus(err), err.Error(), true)
		return
	case errors.Is(err, access.ErrGrantChanged):
		refuse(http.StatusConflict, err.Error(), false)
		return
	case err != nil:
		serverError(w, r, err)
		return
	case !found:
		http.NotFound(w, r)
		return
	}
	back("?done=change&connection=" + id)
}
