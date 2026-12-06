// The upload door of the assistants: the file routes (POST /api/upload,
// GET /_assets/…) with the MCP token in place of a session, as /mcp takes
// it (mcpweb.go), or with an upload ticket from upload_file
// (uploadtickets.go), spent here (takeUploadTicket).

package web

import (
	"context"
	"net/http"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/mcp"
	"zonewiki/internal/wiki"
)

// takeUploadTicket: the ticket the request brings as its bearer token,
// once: it is spent by being shown, whatever becomes of the upload. None
// for any other route, for one that ran out, for one whose user is no
// more (removed or disabled since), and for one whose connection or token
// no longer gives what it was handed out to (TicketStillGiven).
func (sv *Server) takeUploadTicket(r *http.Request) (wiki.UploadTicket, bool) {
	given := bearerOf(r)
	if r.Method != http.MethodPost || r.URL.Path != "/api/upload" || !strings.HasPrefix(given, wiki.TicketPrefix) {
		return wiki.UploadTicket{}, false
	}
	sv.wk.UploadTickets.Lock()
	defer sv.wk.UploadTickets.Unlock()
	hash := wiki.HashToken(given)
	t, found := sv.wk.UploadTickets.ByHash[hash]
	delete(sv.wk.UploadTickets.ByHash, hash)
	if !found || !sv.wk.Now().Before(t.Expires) || !validGrantUser(sv.wk.Settings(), t.User.Name) || !sv.wk.TicketStillGiven(t) {
		return wiki.UploadTicket{}, false
	}
	return t, true
}

func bearerOf(r *http.Request) string {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(given)
}

type uploadTicketKey struct{}

// ticketOf: the ticket the request was let in with, which says what it
// uploads and where: nothing in its form does (apiUpload).
func ticketOf(r *http.Request) (wiki.UploadTicket, bool) {
	t, ok := r.Context().Value(uploadTicketKey{}).(wiki.UploadTicket)
	return t, ok
}

// tokenForFiles: the request is an upload or the download of one, and
// brings a bearer token: an assistant's, not a browser's.
func tokenForFiles(r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return false
	}
	p := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		return p == "/api/upload"
	case http.MethodGet, http.MethodHead:
		return mcp.SharedUploadRE.MatchString(p) || wiki.PrivateUploadRE.MatchString(p) || mcp.TaskUploadRE.MatchString(p)
	}
	return false
}

type byTokenKey struct{}

// byToken: the request came with an MCP token or an upload ticket, not a
// session.
func byToken(r *http.Request) bool {
	ok, _ := r.Context().Value(byTokenKey{}).(bool)
	return ok
}

// tokenRequest: r as its token's user, as /mcp takes the token (mcpEndpoint),
// or as the asker its upload ticket was made for: a wrong one is 401 and
// counts against the client like a wrong password. ok false: answered.
func (sv *Server) tokenRequest(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	user, via := asker.Asker{}, ""
	ticket, ticketed := wiki.UploadTicket{}, false
	ok, wait := sv.wk.MCPThrottle.Try(sv.wk, sv.clientKey(r), "", func() (ok bool) {
		if ticket, ticketed = sv.takeUploadTicket(r); ticketed {
			user, via = ticket.User, ticket.Via
			return true
		}
		user, via, ok = sv.mcpAuthorized(r)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", wiki.Itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": waitMessage(wait)})
		return r, false
	}
	if !ok {
		msg := "Unauthorized: wrong bearer token"
		if strings.HasPrefix(bearerOf(r), wiki.TicketPrefix) {
			msg = "Unauthorized: this upload ticket was used or ran out. Call upload_file again for a new one"
		}
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return r, false
	}
	r = withAsker(r, user, via)
	ctx := context.WithValue(r.Context(), byTokenKey{}, true)
	if ticketed {
		ctx = context.WithValue(ctx, uploadTicketKey{}, ticket)
	}
	return r.WithContext(ctx), true
}
