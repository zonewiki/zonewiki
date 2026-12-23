// The OAuth log (docs/spec/mcp.md, The OAuth log): with oauth-log = yes in
// the settings file, Zonewiki writes a line to its log (stderr: the journal,
// ./run.sh logs) for each request an MCP client's connect makes: /mcp, the
// metadata under /.well-known/, the OAuth routes, and the login on the way
// to Allow. It says what was asked, by which client, the answer's status and
// why it was refused, for a client that fails to connect. Off by default.
//
// It names no secret, as it writes nothing of what a client sent but the
// method, the path's known words (oauthLogPath), the User-Agent and the name
// a client registered: no parameter, no other header, no body. The one
// exception is the name in a refused Host, which its refusal quotes
// (hostRefused). Nothing serves the log.

package web

import (
	"cmp"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
)

// oauthLogged: the request is one a connect makes. The root's /authorize,
// /token and /register are where a client looks that didn't find the
// metadata.
func oauthLogged(r *http.Request) bool {
	switch p := r.URL.Path; {
	case p == "/mcp", strings.HasPrefix(p, "/mcp/"), strings.HasPrefix(p, "/oauth/"), strings.HasPrefix(p, "/.well-known/"),
		p == "/authorize", p == "/token", p == "/register":
		return true
	case p == "/login":
		return strings.HasPrefix(r.URL.Query().Get("next"), "/oauth/authorize")
	}
	return false
}

// oauthLogWrite writes a line (a test reads it instead).
var oauthLogWrite = func(line string) { oplog.Logf("oauth-log %s", line) }

// oauthLog writes the OAuth log's line for each request oauthLogged names,
// while oauth-log is on. What a client chose is quoted (%q), so it can't
// break the line or pass for another part of it.
func (sv *Server) oauthLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !oauthLogged(r) {
			next.ServeHTTP(w, r)
			return
		}
		// A change to the file counts from this request on (checks would
		// take it only after): a connect's first request matters most.
		sv.wk.Spaces.ReloadSettings()
		if !sv.wk.Store.Settings().OAuthLog {
			next.ServeHTTP(w, r)
			return
		}
		o := &oauthLogWriter{statusWriter: statusWriter{ResponseWriter: w}}
		next.ServeHTTP(o, r)
		line := fmt.Sprintf("%s %.20s %s %d client=%.100q agent=%.200q", sv.wk.Store.Now().UTC().Format(time.RFC3339),
			r.Method, oauthLogPath(r.URL.Path), cmp.Or(o.status, http.StatusOK),
			cmp.Or(o.client, sv.oauthLogClient(r)), r.UserAgent())
		if why := cmp.Or(o.refused, o.refusal()); why != "" {
			line += fmt.Sprintf(" refused=%.300q", why)
		}
		oauthLogWrite(line)
	})
}

// oauthLogPath: a path as the log writes it: a part that is none of a
// connect's own words as "…", since a client may have put a token there.
func oauthLogPath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if !slices.Contains([]string{"", "mcp", "login", "oauth", "authorize", "token", "register", "revoke", ".well-known",
			"oauth-protected-resource", "oauth-authorization-server", "openid-configuration"}, part) {
			parts[i] = "…"
		}
	}
	return fmt.Sprintf("%.200s", strings.Join(parts, "/"))
}

// oauthLogClient: the name of the client whose id an answered request holds
// in its query, its form if the route read one, or a login's next.
func (sv *Server) oauthLogClient(r *http.Request) string {
	q := r.URL.Query()
	if next, err := url.Parse(q.Get("next")); err == nil && r.URL.Path == "/login" {
		q = next.Query()
	}
	c, _ := sv.clientOf(cmp.Or(q.Get("client_id"), r.PostForm.Get("client_id")))
	return c.Name
}

// oauthLogWriter notes for the log the answer's status, what a route says of
// it (oauthLogNote), and the start of a refusal's body.
type oauthLogWriter struct {
	statusWriter
	client, refused string
	body            []byte
}

func (o *oauthLogWriter) Write(b []byte) (int, error) {
	if o.status >= 400 {
		o.body = append(o.body, b[:min(len(b), 4<<10-len(o.body))]...)
	}
	return o.statusWriter.Write(b)
}

// refusal: why the answer refuses, in Zonewiki's words: a JSON error's code
// and description, or a plain text. Of a JSON-RPC error the message only
// where it is fixed words (-32700, -32600), else its code alone:
// laterVersion's quotes a header. Never a success's body: it holds the
// tokens.
func (o *oauthLogWriter) refusal() string {
	switch mt, _, _ := mime.ParseMediaType(o.Header().Get("Content-Type")); mt {
	case "application/json":
		var e struct {
			Error       json.RawMessage `json:"error"`
			Description string          `json:"error_description"`
		}
		_ = json.Unmarshal(o.body, &e) // not JSON: no reason
		if code, ok := jsonobj.As[string](e.Error); ok {
			return strings.TrimSuffix(code+": "+e.Description, ": ")
		}
		rpc, ok := jsonobj.As[struct {
			Code    int
			Message string
		}](e.Error)
		switch {
		case rpc.Code == -32700, rpc.Code == -32600:
			return fmt.Sprintf("%d: %s", rpc.Code, rpc.Message)
		case ok:
			return fmt.Sprint(rpc.Code)
		}
	case "text/plain":
		return strings.TrimSpace(string(o.body))
	}
	return ""
}

// oauthLogNote tells the OAuth log, if it is on for w's request, what only
// the route knows: the client's name, and why a page refuses it ("" if it
// doesn't).
func oauthLogNote(w http.ResponseWriter, client, refused string) {
	for {
		if o, ok := w.(*oauthLogWriter); ok {
			o.client, o.refused = client, refused
			return
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return
		}
		w = u.Unwrap()
	}
}
