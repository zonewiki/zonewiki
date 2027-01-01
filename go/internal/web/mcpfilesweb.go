// The upload door of the assistants: the file routes (POST /api/upload,
// GET of an upload in any form, /uploads/… and /_assets/…) with the MCP token in place of a session, as /mcp takes
// it (mcpweb.go), or with an upload ticket from upload_file
// (uploadtickets.go), spent here (takeUploadTicket).

package web

import (
	"context"
	"net/http"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// takeUploadTicket: the ticket the request brings as its bearer token,
// once: it is spent by being shown, whatever becomes of the upload. None
// for any other route, for one that ran out, for one whose user is no
// more (removed or disabled since), or whose connection or token is
// (ticketAsker). Its User is then the asker that way in gives now.
func (sv *Server) takeUploadTicket(r *http.Request) (shared.UploadTicket, bool) {
	given := bearerOf(r)
	if r.Method != http.MethodPost || r.URL.Path != "/api/upload" || !strings.HasPrefix(given, shared.TicketPrefix) {
		return shared.UploadTicket{}, false
	}
	sv.wk.Shared.UploadTickets.Lock()
	defer sv.wk.Shared.UploadTickets.Unlock()
	s := sv.wk.Store.Settings()
	hash := people.HashToken(given)
	t, found := sv.wk.Shared.UploadTickets.ByHash[hash]
	delete(sv.wk.Shared.UploadTickets.ByHash, hash)
	if !found || !sv.wk.Store.Now().Before(t.Expires) {
		return shared.UploadTicket{}, false
	}
	var ok bool
	if t.User, ok = sv.ticketAsker(s, t); !ok {
		return shared.UploadTicket{}, false
	}
	return t, true
}

// ticketAsker: who the way in t was handed out under lets in under s, as
// tokenAsker would, no one who can't sign in: its connection as changed
// since, while it is there and OAuth on (a list of connections that can't be read gives
// none), or its user's MCP token while it is still the same one. The
// upload then asks what that asker may (apiUpload), as any call does.
// Asked as the ticket is taken and again while the upload runs (askedAgain),
// as a connection is while its call at /mcp runs.
func (sv *Server) ticketAsker(s *wiki.Settings, t shared.UploadTicket) (asker.Asker, bool) {
	name := t.User.Name
	if !validGrantUser(s, name) {
		return asker.Asker{}, false
	}
	if t.Grant == "" {
		return letInByToken(s, access.AsUser(name)), t.Token != "" && t.Token == s.Users[name].MCPToken
	}
	if !oauthOn(s) {
		return asker.Asker{}, false
	}
	grants, err := sv.wk.Access.ReadGrants()
	if err != nil {
		oplog.Logf("%v", err)
		return asker.Asker{}, false
	}
	for _, g := range grants {
		if g.ID == t.Grant && g.User == name {
			return letInByToken(s, g.Asker(g.User)), true
		}
	}
	return asker.Asker{}, false
}

func bearerOf(r *http.Request) string {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(given)
}

type uploadTicketKey struct{}

// ticketOf: the ticket the request was let in with, which says what it
// uploads and where: nothing in its form does (apiUpload).
func ticketOf(r *http.Request) (shared.UploadTicket, bool) {
	t, ok := r.Context().Value(uploadTicketKey{}).(shared.UploadTicket)
	return t, ok
}

// tokenForFiles: the request is an upload or the download of one (a path
// place.ParseUploadPath reads, the routes' own parser), and brings a
// bearer token: an assistant's, not a browser's.
func tokenForFiles(r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return false
	}
	p := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		return p == "/api/upload"
	case http.MethodGet, http.MethodHead:
		_, ok := place.ParseUploadPath(p)
		return ok
	}
	return false
}

// askedAgain: r with the asker its way in gives now, asked while the request
// runs: a token replaced, a connection ended or a user disabled since is let
// in no more (false), nor is one that can't be asked about; a connection
// given less has less. A connection at /mcp is asked by its id (ticketAsker):
// its access token may run out or be refreshed while the connection stands.
// A session's request goes on as it is.
func (sv *Server) askedAgain(r *http.Request) (*http.Request, bool) {
	if !byToken(r) {
		return r, true
	}
	ticket, byID := ticketOf(r)
	via := ticket.Via
	if by, _ := r.Context().Value(handedKey{}).(shared.Handed); !byID && by.Grant != "" {
		ticket, via, byID = shared.UploadTicket{User: userOf(r), Handed: by}, viaOf(r), true
	}
	var user asker.Asker
	var ok bool
	if byID {
		user, ok = sv.ticketAsker(sv.wk.Store.Settings(), ticket)
	} else {
		user, via, _, ok = sv.mcpAuthorized(r)
	}
	if !ok {
		return r, false
	}
	return withAsker(r, user, via), true
}

type byTokenKey struct{}

// byToken: the request came with an MCP token, a connection's or an upload
// ticket, not a session.
func byToken(r *http.Request) bool {
	ok, _ := r.Context().Value(byTokenKey{}).(bool)
	return ok
}

// tokenRefused: the file routes' answer to a token or an upload ticket (r's)
// that is no one's, or no more.
func tokenRefused(w http.ResponseWriter, r *http.Request) {
	msg := "Unauthorized: wrong bearer token"
	if strings.HasPrefix(bearerOf(r), shared.TicketPrefix) {
		msg = "Unauthorized: this upload ticket was used or ran out. Call upload_file again for a new one"
	}
	w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
}

// tokenRequest: r as its token's user, as /mcp takes the token (mcpEndpoint),
// or as the asker its upload ticket was made for: a wrong one is 401 and
// counts against the client like a wrong password. ok false: answered.
func (sv *Server) tokenRequest(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	user, via := asker.Asker{}, ""
	ticket, ticketed := shared.UploadTicket{}, false
	ok, wait := sv.mcpThrottle.Try(sv.wk.Store, sv.clientKey(r), "", func() (ok bool) {
		if ticket, ticketed = sv.takeUploadTicket(r); ticketed {
			user, via = ticket.User, ticket.Via
			return true
		}
		user, via, _, ok = sv.mcpAuthorized(r)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", store.Itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": waitMessage(wait)})
		return r, false
	}
	if !ok {
		tokenRefused(w, r)
		return r, false
	}
	r = withAsker(r, user, via)
	ctx := context.WithValue(r.Context(), byTokenKey{}, true)
	if ticketed {
		ctx = context.WithValue(ctx, uploadTicketKey{}, ticket)
	}
	return r.WithContext(ctx), true
}
