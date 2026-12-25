// OAuth for /mcp (docs/spec/mcp.md, Connecting with OAuth): an MCP client
// is given only the address of /mcp; its user signs in to Zonewiki in a
// browser and allows it, and the client gets tokens of its own (a
// connection, grants.go). Zonewiki is its own authorization server, as the MCP
// authorization spec (2025-11-25) has it: the metadata under /.well-known/
// (RFC 9728, RFC 8414), client registration that keeps nothing (RFC 7591),
// the authorization code with PKCE (S256), refresh tokens replaced at
// every use. Only on a named wiki (someone has to sign in and allow, and a
// connection is always one user's), and not with mcp-oauth = no.

package web

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

func (sv *Server) oauthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", sv.oauthResourceMeta)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", sv.oauthResourceMeta)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", sv.oauthServerMeta)
	mux.HandleFunc("POST /oauth/register", sv.oauthRegister)
	mux.HandleFunc("GET /oauth/authorize", sv.oauthAuthorize)
	mux.HandleFunc("POST /oauth/authorize", sv.oauthAuthorize)
	mux.HandleFunc("POST /oauth/token", sv.oauthToken)
	mux.HandleFunc("POST /oauth/revoke", sv.oauthRevoke)
}

// oauthOn: clients may connect through OAuth: the wiki has users (a
// connection is always one user's), and the settings don't turn it off.
// Before the naming the gate answers first (a GET 302 to /setup, else
// 403: needsSetup), so the Users term is only a guard that fails closed.
func oauthOn(s *wiki.Settings) bool { return s.Users != nil && !s.NoOAuth }

// oauthOpen: the OAuth routes a client's server calls with no session and
// from any origin: they act on nothing a cookie gives (a code and its
// verifier, a refresh token, a token to end, or nothing). OpenID's
// configuration is none of Zonewiki's: a client that looks for it there
// (as the MCP spec has it, after the OAuth metadata) gets a 404, not the
// login page.
func oauthOpen(path string) bool {
	return path == "/oauth/token" || path == "/oauth/revoke" || path == "/oauth/register" ||
		strings.HasPrefix(path, "/.well-known/oauth-") || path == "/.well-known/openid-configuration"
}

// oauthScope: the one scope. What an assistant may do is its user's role.
const oauthScope = "mcp"

// oauthOff answers 404 where OAuth is off; true if it did.
func (sv *Server) oauthOff(s *wiki.Settings, w http.ResponseWriter, r *http.Request) bool {
	if oauthOn(s) {
		return false
	}
	http.NotFound(w, r)
	return true
}

// mcpResource: /mcp's address as a client names it (the resource of RFC
// 8707), and the issuer: Zonewiki's own address.
func mcpResource(s *wiki.Settings, r *http.Request) string { return siteURL(s.BaseURL, r, "/mcp") }
func oauthIssuer(s *wiki.Settings, r *http.Request) string { return siteURL(s.BaseURL, r, "") }

// resourceMetaURL: where the 401 of /mcp points a client.
func resourceMetaURL(s *wiki.Settings, r *http.Request) string {
	return siteURL(s.BaseURL, r, "/.well-known/oauth-protected-resource/mcp")
}

// oauthResourceMeta: the protected resource metadata (RFC 9728).
func (sv *Server) oauthResourceMeta(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if sv.oauthOff(s, w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 mcpResource(s, r),
		"authorization_servers":    []string{oauthIssuer(s, r)},
		"scopes_supported":         []string{oauthScope},
		"bearer_methods_supported": []string{"header"},
		"resource_name":            store.AppName,
	})
}

// oauthServerMeta: the authorization server metadata (RFC 8414).
func (sv *Server) oauthServerMeta(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if sv.oauthOff(s, w, r) {
		return
	}
	at := func(path string) string { return siteURL(s.BaseURL, r, path) }
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         oauthIssuer(s, r),
		"authorization_endpoint":                         at("/oauth/authorize"),
		"token_endpoint":                                 at("/oauth/token"),
		"registration_endpoint":                          at("/oauth/register"),
		"revocation_endpoint":                            at("/oauth/revoke"),
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"scopes_supported":                               []string{oauthScope},
		"authorization_response_iss_parameter_supported": true,
	})
}

// oauthError answers a client's call with an OAuth error (RFC 6749, 5.2).
func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": code, "error_description": description})
}

// oauthFormUnread: formRead's refusal of a client's form, whose reading failed
// with err, before a code is taken or a try counted.
func oauthFormUnread(w http.ResponseWriter, err error) {
	if tooLarge(err) {
		oauthError(w, http.StatusRequestEntityTooLarge, "invalid_request", "Too large: at most "+store.FormatSize(bodyMax)+".")
		return
	}
	oauthError(w, http.StatusBadRequest, "invalid_request", "The form can't be read whole.")
}

// ── Clients ──────────────────────────────────────────────────────────────────

// oauthClient: what a client registered: its name and where its answers
// may go. Zonewiki keeps none of it: the client id is this, signed with Zonewiki's
// key (sign), so a stranger's registrations leave nothing behind.
type oauthClient struct {
	Name      string   `json:"n"`
	Redirects []string `json:"r"`
}

const clientIDPrefix = "zc1."

func (c oauthClient) id(sv *Server) string {
	raw, _ := json.Marshal(c)
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return clientIDPrefix + payload + "." + sv.sign("oauth-client:"+payload)
}

// clientOf: the client a client id names, if Zonewiki signed it.
func (sv *Server) clientOf(id string) (c oauthClient, ok bool) {
	rest, found := strings.CutPrefix(id, clientIDPrefix)
	payload, sig, cut := strings.Cut(rest, ".")
	if !found || !cut || !hmac.Equal([]byte(sig), []byte(sv.sign("oauth-client:"+payload))) {
		return c, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil || json.Unmarshal(raw, &c) != nil || len(c.Redirects) == 0 {
		return c, false
	}
	return c, true
}

// Where an answer may go: an https address, or http on this machine (a
// native client listening on a port of its own choosing, RFC 8252).
func loopbackHost(name string) bool {
	return name == "localhost" || name == "127.0.0.1" || name == "::1"
}

// The host is ASCII (an international name as its punycode, xn--…), as the
// question and Connect an assistant show it: a name in other letters that
// look like Latin ones ("clаude.ai" with a Cyrillic а) can't pass there for
// the name it copies.
func validRedirect(uri string) bool {
	u, err := url.Parse(uri)
	if err != nil || len(uri) > 1000 || u.Fragment != "" || u.User != nil || u.Hostname() == "" ||
		strings.IndexFunc(u.Host, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && loopbackHost(u.Hostname())
}

// allows: uri is one the client registered. A loopback address matches
// whatever its port (the client picks one as it starts).
func (c oauthClient) allows(uri string) bool {
	if slices.Contains(c.Redirects, uri) {
		return validRedirect(uri)
	}
	u, err := url.Parse(uri)
	if err != nil || !validRedirect(uri) || u.Scheme != "http" {
		return false
	}
	for _, registered := range c.Redirects {
		reg, err := url.Parse(registered)
		if err == nil && reg.Scheme == "http" && loopbackHost(reg.Hostname()) && reg.Hostname() == u.Hostname() &&
			reg.Path == u.Path && reg.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// oauthRegister: POST /oauth/register (RFC 7591), for public clients:
// the name and redirect URIs come back with a client id that holds them.
func (sv *Server) oauthRegister(w http.ResponseWriter, r *http.Request) {
	if sv.oauthOff(sv.wk.Store.Settings(), w, r) {
		return
	}
	var req struct {
		Name      string   `json:"client_name"`
		Redirects []string `json:"redirect_uris"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil || json.Unmarshal(body, &req) != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "The body isn't a JSON object of client metadata.")
		return
	}
	if len(req.Redirects) == 0 || len(req.Redirects) > 10 || !allOf(req.Redirects, validRedirect) {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri",
			"Give one to ten redirect_uris, each https, or http on localhost or 127.0.0.1, its host in ASCII (punycode for an international name).")
		return
	}
	c := oauthClient{Name: history.ClientName(req.Name), Redirects: req.Redirects}
	oauthLogNote(w, c.Name, "")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.id(sv),
		"client_id_issued_at":        sv.wk.Store.Now().Unix(),
		"client_name":                c.Name,
		"redirect_uris":              c.Redirects,
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"scope":                      oauthScope,
	})
}

func allOf[T any](items []T, ok func(T) bool) bool {
	for _, item := range items {
		if !ok(item) {
			return false
		}
	}
	return true
}

// ── Allowing a client ────────────────────────────────────────────────────────

// authRequest: what a client asks /oauth/authorize, and the page's form
// sends again.
type authRequest struct {
	ClientID, RedirectURI, State, Challenge, Resource string
	client                                            oauthClient
}

// consentView: the page (oauth.html): the question, or what is wrong
// with it, or where the answer goes.
type consentView struct {
	view
	Req      *authRequest
	User     string // who allows
	Client   string // the client's name, as it gave it
	Host     string // where the answer goes
	Loopback bool   // to this machine: any program on it can ask
	Reach    reach  // what it may do and see, as chosen
	Sees     string // after Allow: what it sees, when that is less than the user does
	Error    string // the password was wrong
	Problem  string // the request can't be answered
	Back     string // the address the answer goes to (after Allow or Deny, or with a problem the client can be told)
	Allowed  bool
}

// refusal: why the page allows nothing, for the OAuth log; "" for the
// question and after Allow.
func (v *consentView) refusal() string {
	if why := cmp.Or(v.Problem, v.Error); why != "" || v.Back == "" || v.Allowed {
		return why
	}
	return "The user answered Deny."
}

// reach: what a connection may do and see, as the question on Allow and
// Change… on Connect an assistant offer it (partials/reach.html, one
// template for both): the choices, ticked as chosen, and on Change… what
// the connection has now, so the page knows which choice gives it more.
type reach struct {
	Viewer   bool // its user is a viewer: it only reads, which isn't asked
	ReadOnly bool // chosen: it reads and changes nothing
	Private  bool // chosen: the user's private place
	Spaces   []reachSpace
	Offered  []string // the spaces it offers, as posted (space:<name>; offeredNow)
	Change   bool     // Change…: the Had fields say what it has now
	HadWrite bool     // it reads and changes now
	HadOwn   bool     // it has the user's private place now
}

// reachSpace: one of the user's spaces on the form, the main space among
// them: its name (what is posted) and title, whether it is chosen, and
// whether the connection has it now.
type reachSpace struct {
	Name, Title string
	Main        bool // the main space
	Given, Had  bool
}

// notYourSpace: what is said of a form's choices that name a space that
// isn't one of the user's, or none at all: the same either way, and
// nothing is given.
const notYourSpace = "That names a space that isn't one of yours."

// reachableSpaces: the spaces a connection of user's can be given, by name
// and as offered (SpaceLabel: a made space's title with its name, so two of
// one title are told apart): the main space first where they are in it,
// then the made spaces they are in, A–Z.
func (sv *Server) reachableSpaces(user asker.Asker) (names, titles []string) {
	if main := sv.wk.Access.SpaceTitleTo(place.Everyone(), user); main != "" {
		names, titles = append(names, place.MainSpaceName), append(titles, main)
	}
	in := sv.wk.Access.SpacesFor(user)
	labels := sv.spaceLabels(user, in)
	for _, name := range labelled(in, labels) {
		names, titles = append(names, name), append(titles, labels[name])
	}
	return names, titles
}

// chooseReach: what a connection of user's may do and see. had is what it
// has (on Allow, before it has anything: everything, less{}); form, when
// there is one, the choices posted (may, see with choose: "private",
// "space:<name>"), else had stays. It never goes further than the user: a
// viewer's only reads, and only the spaces they are in now are offered, or
// taken from the form; a form that names another (one they aren't in, or
// none at all) is refused (ok false: notYourSpace). Every space ticked is every
// space of theirs, also one they join later, where the form offered them all
// and nothing it offered was left out (allTicked), unless that would give a
// connection that had some of them a space it didn't have: then it keeps
// the ones it has.
func (sv *Server) chooseReach(s *wiki.Settings, user asker.Asker, had access.Less, form url.Values) (f reach, given access.Less, ok bool) {
	f = reach{Viewer: sv.wk.Access.IsViewer(s, user.Name), ReadOnly: had.ReadOnly, Private: !had.NoPrivate,
		HadWrite: !had.ReadOnly, HadOwn: !had.NoPrivate}
	if form != nil {
		f.ReadOnly = form.Get("may") != "write" // left out (a viewer's form, sent once they are an editor): no more than was asked
	}
	// A viewer's reads only, and is kept so (the question says it changes
	// nothing): made an editor later, they don't find it writing.
	f.ReadOnly = f.ReadOnly || f.Viewer
	chosen := form.Has("choose")
	if chosen {
		f.Private = slices.Contains(form["see"], "private")
	}
	names, titles := sv.reachableSpaces(user)
	spaces, gained := reachSpaces(&f, names, titles, had, form, chosen)
	f.Offered = offeredNow(names, form, chosen)
	ok, every := true, true
	if chosen {
		ok, every = seesOffered(form["see"], names), allTicked(names, form)
	}
	return f, givenReach(f, had, spaces, gained, every), ok
}

// allTicked: names (the user's spaces now) are some, each among what the
// form offered, and everything it offered is ticked: also a space that is
// none of theirs by now, which is left out all the same if it is theirs
// again. A form that doesn't say what it offered offered none of names.
func allTicked(names []string, form url.Values) bool {
	offered, ticked := form["offered"], asSet(form["see"])
	return len(names) > 0 &&
		allOf(offered, func(choice string) bool { return ticked[choice] }) &&
		allOf(names, func(name string) bool { return slices.Contains(offered, "space:"+name) })
}

// asSet: choices as a set: a form's can be as many as its body holds, so
// they aren't looked for one in the other's list.
func asSet(choices []string) map[string]bool {
	set := make(map[string]bool, len(choices))
	for _, choice := range choices {
		set[choice] = true
	}
	return set
}

// offeredNow: what the form says it offers: the spaces of names, and, asked
// again after a refusal, what the one posted offered and got back unticked
// that is none of them now (as it was posted, whatever it names), so it
// stays left out. Nothing where the one posted didn't say.
func offeredNow(names []string, form url.Values, chosen bool) (offered []string) {
	posted := form["offered"]
	if chosen && len(posted) == 0 {
		return nil
	}
	for _, name := range names {
		offered = append(offered, "space:"+name)
	}
	told := asSet(append(slices.Clone(offered), form["see"]...))
	for _, choice := range posted {
		if !told[choice] {
			told[choice] = true
			offered = append(offered, choice)
		}
	}
	return offered
}

// reachSpaces: the spaces of names (titles: theirs) in f, each as had has
// it and as the form gives it where chosen; spaces: those given, gained:
// one of them had wasn't.
func reachSpaces(f *reach, names, titles []string, had access.Less, form url.Values, chosen bool) (spaces []string, gained bool) {
	for i, name := range names {
		has := had.Spaces == nil || slices.Contains(*had.Spaces, name)
		in := has
		if chosen {
			in = slices.Contains(form["see"], "space:"+name)
		}
		f.Spaces = append(f.Spaces, reachSpace{Name: name, Title: titles[i], Main: name == place.MainSpaceName, Given: in, Had: has})
		if in {
			spaces = append(spaces, name)
			gained = gained || !has
		}
	}
	return spaces, gained
}

// seesOffered: every choice of see is "private" or a space of names.
func seesOffered(see, names []string) bool {
	ok := true
	for _, v := range see {
		if name, isSpace := strings.CutPrefix(v, "space:"); isSpace && !slices.Contains(names, name) || !isSpace && v != "private" {
			ok = false
		}
	}
	return ok
}

// givenReach: what the connection is given of f: the spaces given alone
// where some aren't, where it had some and gained none, or where a form's
// choices aren't every space (every; allTicked): also of none offered (a
// user in no space now), or it would have every space they join later.
func givenReach(f reach, had access.Less, spaces []string, gained, every bool) access.Less {
	given := access.Less{ReadOnly: f.ReadOnly, NoPrivate: !f.Private}
	if len(spaces) < len(f.Spaces) || had.Spaces != nil && !gained || !every {
		if spaces == nil {
			spaces = []string{}
		}
		given.Spaces = &spaces
	}
	return given
}

// oauthAuthorize: GET /oauth/authorize asks whoever is signed in (the
// checks send anyone else to the login first) whether the client may act
// as them; POST is their answer. A client or redirect URI Zonewiki doesn't
// know gets a page, never a redirect: the answer goes only where a
// registration said.
func (sv *Server) oauthAuthorize(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if sv.oauthOff(s, w, r) {
		return
	}
	get, read := authorizeField(w, r)
	if !read {
		return
	}
	q := &authRequest{ClientID: get("client_id"), RedirectURI: get("redirect_uri"), State: get("state"),
		Challenge: get("code_challenge"), Resource: get("resource")}
	v := &consentView{Req: q}
	show := func(status int) {
		oauthLogNote(w, q.client.Name, v.refusal())
		w.Header().Set("Cache-Control", "no-store")
		sv.page(w, sv.newReq(r), status, "oauth.html", "Connect an assistant", shell{noActions: true}, v)
	}
	var known bool
	if q.client, known = sv.clientOf(q.ClientID); !known {
		v.Problem = "This request names no client this wiki knows. Start again from your assistant: add this wiki there once more."
		show(http.StatusBadRequest)
		return
	}
	if !q.client.allows(q.RedirectURI) {
		v.Problem = "This request asks for its answer at an address its client didn't register. Nothing was allowed."
		show(http.StatusBadRequest)
		return
	}
	to, _ := url.Parse(q.RedirectURI)
	v.Client, v.Host, v.Loopback = q.client.Name, to.Host, loopbackHost(to.Hostname())
	// answer: the address the client gets its answer at.
	answer := func(params ...string) string { return answerAt(to, q.State, oauthIssuer(s, r), params...) }
	// What the client got wrong is the client's to hear: the page says so,
	// with the way back.
	problem := func(code, text string) {
		v.Problem, v.Back = text, answer("error", code)
		show(http.StatusBadRequest)
	}
	switch {
	case get("response_type") != "code":
		problem("unsupported_response_type", "The assistant asked in a way this wiki doesn't answer (response_type must be code).")
		return
	case len(q.Challenge) != 43 || get("code_challenge_method") != "S256":
		problem("invalid_request", "The assistant sent no PKCE challenge (S256), which this wiki requires.")
		return
	case !resourceIsMCP(s, r, q.Resource):
		problem("invalid_target", "The assistant asked for another address than this wiki's "+mcpResource(s, r)+".")
		return
	}
	user := userOf(r)
	if !validGrantUser(s, user.Name) {
		http.NotFound(w, r)
		return
	}
	v.User = user.Name
	// What it may do and see: everything the user may (every space
	// of theirs), unless the form came with its choices and one is
	// left out.
	var given access.Less
	var yours bool
	v.Reach, given, yours = sv.chooseReach(s, user, access.Less{}, postedForm(r))
	if r.Method != http.MethodPost {
		show(http.StatusOK)
		return
	}
	if r.PostFormValue("answer") != "allow" {
		v.Back = answer("error", "access_denied")
		w.Header().Set("Refresh", "0; url="+v.Back)
		show(http.StatusOK)
		return
	}
	if !yours {
		v.Error = notYourSpace + " Nothing was allowed."
		show(http.StatusForbidden)
		return
	}
	// The password again, as for a token made on Connect an assistant: a
	// connection outlasts the session, so a session someone else got hold
	// of mustn't be enough to make one.
	right, wait := sv.passwordAgain(r, s, user.Name)
	if wait > 0 || !right {
		status := http.StatusForbidden
		v.Error = "Incorrect password: nothing was allowed."
		if wait > 0 {
			v.Error, status = waitMessage(wait), http.StatusTooManyRequests
		}
		show(status)
		return
	}
	code := sv.newCode(access.AuthCode{User: user.Name, Client: q.client.Name, ClientHash: people.HashToken(q.ClientID),
		RedirectURI: q.RedirectURI, RedirectHost: to.Host, Challenge: q.Challenge, Less: given, Stamp: sv.passwordStamp(s, user.Name)})
	// Not a redirect: the page policy lets a form lead only to Zonewiki itself
	// (form-action 'self', which browsers hold a form's redirects to), so
	// the answer is a page that sends the browser on, and shows the way as
	// a link.
	v.Back, v.Allowed, v.Sees = answer("code", code), true, sv.wk.Access.ReachSaid(user, given)
	w.Header().Set("Refresh", "0; url="+v.Back)
	show(http.StatusOK)
}

// authorizeField: how /oauth/authorize's fields are read: from the query, or a
// POST's form; ok false: the form can't be read whole, and is refused
// (formRead), as is one without choose, which the question always sends: what
// it sees would be read as not asked, so everything.
func authorizeField(w http.ResponseWriter, r *http.Request) (get func(name string) string, ok bool) {
	if r.Method == http.MethodPost {
		return r.PostFormValue, formRead(w, r, "choose")
	}
	return r.URL.Query().Get, true
}

// postedForm: the form a POST came with, nil for any other request.
func postedForm(r *http.Request) url.Values {
	if r.Method != http.MethodPost {
		return nil
	}
	return r.PostForm
}

// answerAt: the address a client gets its answer at: its redirect URI to,
// its own query kept, with the answer's params (name, value, …), the
// request's state when it sent one, and iss, who answers (RFC 9207).
func answerAt(to *url.URL, state, iss string, params ...string) string {
	u := *to
	vals := u.Query()
	for i := 0; i+1 < len(params); i += 2 {
		vals.Set(params[i], params[i+1])
	}
	if state != "" {
		vals.Set("state", state)
	}
	vals.Set("iss", iss)
	u.RawQuery = vals.Encode()
	return u.String()
}

// resourceIsMCP: the resource a client names (RFC 8707) is this wiki's
// /mcp, or it names none.
func resourceIsMCP(s *wiki.Settings, r *http.Request, resource string) bool {
	return resource == "" || strings.TrimRight(resource, "/") == mcpResource(s, r)
}

// validGrantUser: user may have a connection: one of the users, not
// disabled ("" never is).
func validGrantUser(s *wiki.Settings, user string) bool {
	u := s.Users[user]
	return u != nil && !u.Disabled
}

// ── Codes and tokens ─────────────────────────────────────────────────────────

const (
	codeLifetime = time.Minute
	spentFor     = 10 * time.Minute
)

func (sv *Server) newCode(c access.AuthCode) string {
	code := store.NewToken()
	c.Expires = sv.wk.Store.Now().Add(codeLifetime)
	sv.wk.Access.AuthCodes.Lock()
	defer sv.wk.Access.AuthCodes.Unlock()
	for hash, old := range sv.wk.Access.AuthCodes.ByHash {
		if !sv.wk.Store.Now().Before(old.Expires) {
			delete(sv.wk.Access.AuthCodes.ByHash, hash)
		}
	}
	sv.wk.Access.AuthCodes.ByHash[people.HashToken(code)] = c
	return code
}

// takeCode: the code's request, once. A code used before is none, and
// copied: copied is the connection made with it, which the caller ends
// ("" when that is still being made: spendCode ends it then).
func (sv *Server) takeCode(code string) (c access.AuthCode, ok bool, copied string) {
	sv.wk.Access.AuthCodes.Lock()
	defer sv.wk.Access.AuthCodes.Unlock()
	hash := people.HashToken(code)
	c, found := sv.wk.Access.AuthCodes.ByHash[hash]
	switch {
	case !found || !sv.wk.Store.Now().Before(c.Expires):
		return c, false, ""
	case c.Taken:
		c.Again = true
		sv.wk.Access.AuthCodes.ByHash[hash] = c
		return c, false, c.Grant
	}
	c.Taken, c.Expires = true, sv.wk.Store.Now().Add(spentFor)
	sv.wk.Access.AuthCodes.ByHash[hash] = c
	return c, true, ""
}

// spendCode: the connection id was made with the code; false when the code
// was used again meanwhile (copied: the caller ends the connection).
func (sv *Server) spendCode(code, id string) bool {
	sv.wk.Access.AuthCodes.Lock()
	defer sv.wk.Access.AuthCodes.Unlock()
	hash := people.HashToken(code)
	c, found := sv.wk.Access.AuthCodes.ByHash[hash]
	if !found {
		return true
	}
	c.Grant = id
	sv.wk.Access.AuthCodes.ByHash[hash] = c
	return !c.Again
}

// endCopied ends the connection id, made with a code that was used again.
func (sv *Server) endCopied(id string) {
	if n, err := sv.wk.Access.RevokeGrants(func(g access.Grant) bool { return g.ID == id }); err != nil {
		oplog.Logf("ending connection %s: %v", id, err)
	} else if n > 0 {
		oplog.Logf("connection %s: its authorization code was used twice; the connection is ended", id)
	}
}

// pkceMatches: verifier is the one the challenge was made from (S256).
func pkceMatches(verifier, challenge string) bool {
	if len(verifier) < 43 || len(verifier) > 128 {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	return hmac.Equal([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(challenge))
}

// tokenRefusal: why /oauth/token gives no tokens: an OAuth error's code
// and its description, which is what it says as an error.
type tokenRefusal struct{ code, description string }

func (e *tokenRefusal) Error() string { return e.description }

// oauthToken: POST /oauth/token: a code for a connection's first tokens,
// or a refresh token for its next. What fails counts against the client
// as a wrong MCP token does.
func (sv *Server) oauthToken(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings() // the one set it answers from: a change may take effect under it
	if sv.oauthOff(s, w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthFormUnread(w, err)
		return
	}
	var tokens access.GrantTokens
	var err error
	_, wait := sv.mcpThrottle.Try(sv.wk.Store, sv.clientKey(r), "", func() bool { // a code or refresh token names no account
		tokens, err = sv.grantTokensFor(s, r)
		return err == nil
	})
	if wait > 0 {
		w.Header().Set("Retry-After", store.Itoa(int(wait.Seconds())+1))
		oauthError(w, http.StatusTooManyRequests, "slow_down", waitMessage(wait))
		return
	}
	var refusal *tokenRefusal
	switch {
	case errors.As(err, &refusal):
		oauthError(w, http.StatusBadRequest, refusal.code, refusal.description)
		return
	case err != nil:
		serverError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": tokens.Access, "token_type": "Bearer", "expires_in": int(access.AccessLifetime.Seconds()),
		"refresh_token": tokens.Refresh, "scope": oauthScope,
	})
}

func (sv *Server) grantTokensFor(s *wiki.Settings, r *http.Request) (access.GrantTokens, error) {
	none := access.GrantTokens{}
	// The user may sign in under the set the route answers from and under
	// the one in effect, asked as the connection is written: one removed while the
	// form was on the way gets none.
	may := func(user string) bool {
		return validGrantUser(s, user) && validGrantUser(sv.wk.Store.Settings(), user)
	}
	clientID := r.PostFormValue("client_id")
	if _, known := sv.clientOf(clientID); !known {
		return none, &tokenRefusal{"invalid_client", "No client this wiki knows: register again."}
	}
	if !resourceIsMCP(s, r, r.PostFormValue("resource")) {
		return none, &tokenRefusal{"invalid_target", "The resource isn't this wiki's " + mcpResource(s, r) + "."}
	}
	switch r.PostFormValue("grant_type") {
	case "authorization_code":
		return sv.tokensForCode(s, r, clientID, may)
	case "refresh_token":
		tokens, _, err := sv.wk.Access.RefreshGrant(r.PostFormValue("refresh_token"), people.HashToken(clientID), may)
		if errors.Is(err, access.ErrNoGrant) {
			return none, &tokenRefusal{"invalid_grant", "The refresh token is wrong, used, expired or revoked: connect again."}
		}
		return tokens, err
	}
	return none, &tokenRefusal{"unsupported_grant_type", "Use authorization_code or refresh_token."}
}

// tokensForCode: grantTokensFor's authorization_code exchange, the code
// in r's form taken (once) and checked against the client (clientID), its
// redirect URI and verifier, and the user who allowed it; may: whether
// the user may still sign in, asked as the connection is written.
func (sv *Server) tokensForCode(s *wiki.Settings, r *http.Request, clientID string, may func(user string) bool) (access.GrantTokens, error) {
	code := r.PostFormValue("code")
	c, found, copied := sv.takeCode(code)
	switch {
	case copied != "":
		sv.endCopied(copied)
		fallthrough
	case !found:
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "The code is wrong, used or older than a minute."}
	case !access.SameHash(c.ClientHash, people.HashToken(clientID)) || c.RedirectURI != r.PostFormValue("redirect_uri"):
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "The code was given to another client or redirect URI."}
	case !pkceMatches(r.PostFormValue("code_verifier"), c.Challenge):
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "The code_verifier doesn't match the code's challenge."}
	case !validGrantUser(s, c.User):
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "Whoever allowed this can't sign in any more."}
	}
	// And the password it was allowed with is still theirs in the set
	// in effect, asked as the connection is written: one allowed before a
	// reset (by whoever may have taken the account) makes none after it.
	mayStill := func(user string) bool {
		return may(user) && access.SameHash(c.Stamp, sv.passwordStamp(sv.wk.Store.Settings(), user))
	}
	tokens, id, err := sv.wk.Access.NewGrant(c.User, c.Client, c.ClientHash, c.RedirectHost, c.Less, mayStill)
	if errors.Is(err, access.ErrNoGrant) {
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "Whoever allowed this can't sign in any more."}
	}
	if err == nil && !sv.spendCode(code, id) {
		sv.endCopied(id)
		return access.GrantTokens{}, &tokenRefusal{"invalid_grant", "The code is wrong, used or older than a minute."}
	}
	return tokens, err
}

// oauthRevoke: POST /oauth/revoke (RFC 7009): a client's disconnect. The
// token it sends, access or refresh, ends its connection, as End on Connect
// an assistant does. The answer is the same 200 whether or not the token
// was one (the RFC's rule), so the route tells a guesser nothing; only a
// call without a token is told so. A client id sent along must be the
// token's client: another client's ends nothing.
func (sv *Server) oauthRevoke(w http.ResponseWriter, r *http.Request) {
	if sv.oauthOff(sv.wk.Store.Settings(), w, r) {
		return
	}
	if err := r.ParseForm(); err != nil {
		oauthFormUnread(w, err)
		return
	}
	token := r.PostFormValue("token")
	if token == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "Send the token to revoke.")
		return
	}
	clientHash := ""
	if id := r.PostFormValue("client_id"); id != "" {
		clientHash = people.HashToken(id)
	}
	if err := sv.wk.Access.EndGrantOf(token, clientHash); err != nil {
		serverError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}
