// The HTTP door of the assistants: MCP at POST /mcp (MCP's "Streamable
// HTTP" transport, answering each request with plain JSON; no event stream,
// no sessions), who a bearer token is (mcpAuthorized), and a tool run for a
// request (callMCPTool). The protocol is in mcp.go, the tools in
// mcptools.go.

package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mcp"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
)

// laterVersion: a request whose MCP-Protocol-Version header names a version
// Zonewiki doesn't speak, for a method it doesn't know: the probe of a client
// of a later version (server/discover of 2026-07-28, which has no
// initialize). The answer is a 400 with an error of no later version's
// kind, which tells such a client to begin with initialize (its backward
// compatibility); the versions from 2025-06-18 on want a 400 for a version
// not spoken anyway. A method Zonewiki knows is answered as ever: it needs
// no session. initialize sets its version in its body.
func laterVersion(r *http.Request, body []byte) (*mcp.RPCResponse, bool) {
	v := r.Header.Get("MCP-Protocol-Version")
	if v == "" || slices.Contains(mcp.ProtocolVersions, v) {
		return nil, false
	}
	msg, ok := jsonobj.Parse(body)
	method, _ := jsonobj.As[string](msg["method"])
	id, hasID := msg["id"]
	if !ok || !hasID || method == "" || mcp.Answers(method) {
		return nil, false
	}
	return mcp.RPCError(id, -32000, "Bad Request: this server speaks MCP "+strings.Join(mcp.ProtocolVersions, ", ")+
		", not "+v+": begin with initialize"), true
}

// tools: the assistants' tools of the server's wiki, for one call. They hold
// nothing but the wiki, so one made per call is the same as one kept, and
// the server keeps nothing beside its wiki.
func (sv *Server) tools() *mcp.Tools { return mcp.For(sv.wk) }

type handedKey struct{}

// mcpAuthorized: the request carries one user's MCP token as a bearer
// token (configfile.go), or a connection's: the tools act as that user.
// The tools write (pages, tasks), so /mcp is off until a token is set:
// open, it would let anything that reaches the port change the wiki,
// password or not. What the token gives is tokenAsker's.
func (sv *Server) mcpAuthorized(r *http.Request) (user asker.Asker, via string, by shared.Handed, ok bool) {
	given, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return asker.Asker{}, "", shared.Handed{}, false
	}
	return sv.tokenAsker(strings.TrimSpace(given))
}

// tokenAsker: who asks with the token given, however the request carried
// it (a bearer token at /mcp and the file routes, Basic auth's password at
// /git/). user: its user, with what the connection it is of was given
// less (an MCP token is of none: the user with all they may; their token
// that only reads, mcp-read-token: the user, read-only as a connection
// told to only read is); a disabled user's token is no one's; never no
// user (""): what an assistant writes always names one. via: that
// connection's name, for what it writes (CommitTrailers). by: the token
// or connection itself, for an upload ticket the call hands out
// (ticketAsker). An upload ticket is never taken here (it reads nothing:
// tokenRequest takes it for its one upload). The one place a token
// becomes an asker.
func (sv *Server) tokenAsker(given string) (user asker.Asker, via string, by shared.Handed, ok bool) {
	if user, via, by, ok = sv.tokenUser(given); !ok || user.Name == "" {
		return asker.Asker{}, "", shared.Handed{}, false
	}
	return user, via, by, true
}

// tokenUser: whose token given is, for tokenAsker.
func (sv *Server) tokenUser(given string) (user asker.Asker, via string, by shared.Handed, ok bool) {
	if given == "" {
		return asker.Asker{}, "", shared.Handed{}, false
	}
	s := sv.wk.Store.Settings()
	for _, u := range s.Users {
		if u.Disabled {
			continue
		}
		if people.TokenMatches(given, u.MCPToken) {
			return letInByToken(s, access.AsUser(u.Name)), "", shared.Handed{Token: u.MCPToken}, true
		}
		if people.TokenMatches(given, u.MCPReadToken) {
			return letInByToken(s, access.Less{ReadOnly: true}.Asker(u.Name)), "", shared.Handed{}, true
		}
	}
	return sv.connectionUser(s, given)
}

// connectionUser: given is the access token of a connection (grants.go),
// whose user may still have one: that user, with what the connection was
// given less, and the name its client gave (ClientName: never "", which
// is an MCP token's).
func (sv *Server) connectionUser(s *wiki.Settings, given string) (user asker.Asker, via string, by shared.Handed, ok bool) {
	if !oauthOn(s) {
		return asker.Asker{}, "", shared.Handed{}, false
	}
	if g := sv.wk.Access.GrantOf(given); g != nil && validGrantUser(s, g.User) {
		return letInByToken(s, g.Asker(g.User)), history.ClientName(g.Client), shared.Handed{Grant: g.ID}, true
	}
	return asker.Asker{}, "", shared.Handed{}, false
}

// mcpOn: some token is set, so /mcp answers.
func (sv *Server) mcpOn() bool {
	for _, u := range sv.wk.Store.Settings().Users {
		if (u.MCPToken != "" || u.MCPReadToken != "") && !u.Disabled {
			return true
		}
	}
	return false
}

// mcpBatchMost: how many messages a batch may hold. Its calls run one after
// another in one request, a grep for up to its timeout and a write holding
// the page lock, so one POST mustn't queue thousands of them; a client sends
// a few at most (initialize and its notification).
const mcpBatchMost = 20

// mcpRefused: the answer to a token that is no one's, or no more.
func mcpRefused(w http.ResponseWriter, challenge string) {
	w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized: wrong or missing bearer token"})
}

// mcpEndpoint: MCP over HTTP, one JSON-RPC message (or a batch) per POST,
// answered with JSON. GET (a server-sent event stream) and DELETE (ending
// a session) aren't offered: there are no notifications and no sessions.
//
//zone:complex 19
func (sv *Server) mcpEndpoint(w http.ResponseWriter, r *http.Request) {
	// With OAuth a client that sends no token is told where to get one (a
	// 401 naming the metadata, RFC 9728), token set or not.
	challenge := "Bearer"
	if s := sv.wk.Store.Settings(); oauthOn(s) {
		challenge = `Bearer resource_metadata="` + resourceMetaURL(s, r) + `", scope="` + oauthScope + `"`
	} else if !sv.mcpOn() {
		msg := "MCP is off: a user makes their token at /assistant in the browser (or on the host: zonewiki user token NAME, " +
			"with run.sh ./run.sh user token NAME) and sends it as 'Authorization: Bearer <token>'"
		writeJSON(w, http.StatusForbidden, map[string]string{"error": msg})
		return
	}
	// Wrong tokens count against the client like wrong passwords (their own
	// throttle: a client's MCP mistakes don't lock its browser out). No
	// token at all is no guess: a client finding out how to sign in.
	if r.Header.Get("Authorization") == "" {
		w.Header().Set("WWW-Authenticate", challenge)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized: wrong or missing bearer token"})
		return
	}
	user, via, by := asker.Asker{}, "", shared.Handed{}
	ok, wait := sv.mcpThrottle.Try(sv.wk.Store, sv.clientKey(r), "", func() (ok bool) { // a token names no account
		user, via, by, ok = sv.mcpAuthorized(r)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", store.Itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": waitMessage(wait)})
		return
	}
	if !ok {
		mcpRefused(w, challenge)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(r.Body)
	if tooLarge(err) {
		tooLargeError(w, bodyMax)
		return
	}
	// Asked again, as the body may have come slowly: a token replaced or a
	// connection revoked meanwhile is refused, one given less has less.
	if user, via, by, ok = sv.mcpAuthorized(r); !ok {
		mcpRefused(w, challenge)
		return
	}
	r = withAsker(r, user, via)
	r = r.WithContext(context.WithValue(context.WithValue(r.Context(), handedKey{}, by), byTokenKey{}, true))
	if !json.Valid(body) {
		writeJSON(w, http.StatusBadRequest, mcp.RPCError(nil, -32700, "Parse error"))
		return
	}
	call := func(name string, args jsonobj.Obj) ([]mcp.ToolContent, error) { return sv.callMCPTool(r, name, args) }
	if batch, ok := jsonobj.As[[]json.RawMessage](body); ok { // a batch (protocol 2025-03-26)
		if len(batch) > mcpBatchMost {
			writeJSON(w, http.StatusBadRequest, mcp.RPCError(nil, -32600, "Invalid Request: a batch holds at most "+store.Itoa(mcpBatchMost)+" messages"))
			return
		}
		replies := []*mcp.RPCResponse{}
		for _, m := range batch {
			reply, err := sv.tools().HandleMCP(m, user, call)
			if err != nil {
				serverError(w, r, err)
				return
			}
			if reply != nil {
				replies = append(replies, reply)
			}
		}
		if len(replies) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeJSON(w, http.StatusOK, replies)
		return
	}
	if refusal, later := laterVersion(r, body); later {
		writeJSON(w, http.StatusBadRequest, refusal)
		return
	}
	reply, err := sv.tools().HandleMCP(body, user, call)
	if err != nil {
		serverError(w, r, err)
		return
	}
	if reply != nil {
		writeJSON(w, http.StatusOK, reply)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// callMCPTool runs a tool for the request r, as its token's user: links in
// its answer use base-url (the settings file), else the address the client reached Zonewiki at,
// https behind a proxy that says so (siteURL, as every other address Zonewiki hands out).
// The token or connection is asked again as the call starts, since those
// before it in a batch may have taken long, and under the page lock, which
// the call may have waited for (stillAsked).
func (sv *Server) callMCPTool(r *http.Request, name string, args jsonobj.Obj) ([]mcp.ToolContent, error) {
	// A token replaced on the host is in the settings file alone until a
	// request looks. Here, where no lock is held.
	sv.wk.Spaces.ReloadSettings()
	r, err := sv.stillAsked(r)
	if err != nil {
		return nil, err
	}
	base := siteURL(sv.wk.Store.Settings().BaseURL, r, "")
	tool, ok := mcp.ToolTable[name]
	if !ok {
		return nil, mcp.ToolErr("Unknown tool: " + name)
	}
	// A tool that writes pages is entered with Write or Look, and writes only
	// with the value of the lock taken here; an entry whose functions and
	// Writes disagree is refused, never run without the lock.
	if (tool.Write != nil || tool.Look != nil) != (tool.Writes == mcp.ToolWritesPages) || tool.Write != nil && tool.Look != nil {
		return nil, errors.New("MCP " + name + ": the tool table's functions and Writes disagree")
	}
	if tool.Look != nil {
		return sv.runMCPTool(r, name, true, nil, sv.lookThenWrite(r, tool.Look), args, base)
	}
	if tool.Write == nil {
		return sv.runMCPTool(r, name, tool.Writes != mcp.ToolWritesNothing, tool.Content, tool.Run, args, base)
	}
	var out []mcp.ToolContent
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if r, err = sv.stillAsked(r); err != nil {
			return
		}
		var run mcpRun = func(tl *mcp.Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
			return tool.Write(tl, ph, args, base, user)
		}
		out, err = sv.runMCPTool(r, name, tool.Writes != mcp.ToolWritesNothing, tool.Content, run, args, base)
	})
	return out, err
}

// stillAsked: askedAgain for a tool's call, its refusal one the assistant is
// told. Never a 401: in a batch it would lose the answers of the calls
// already done; the client's next request gets it.
func (sv *Server) stillAsked(r *http.Request) (*http.Request, error) {
	r, ok := sv.askedAgain(r)
	if !ok {
		return r, mcp.ToolErr("This connection or token was ended or replaced meanwhile, so this call did nothing. Connect again.")
	}
	return r, nil
}

// mcpRun: a tool's function as callMCPTool runs it (ToolTable's Run, its
// Write with the lock's value bound, or its Look: lookThenWrite).
type mcpRun = func(tl *mcp.Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error)

// lookThenWrite: a tool's Look run without the page lock, then what it is
// to write, where there is something, under it, as whom r's way in gives
// then: they may have less than whom the look was for.
func (sv *Server) lookThenWrite(r *http.Request, look func(*mcp.Tools, jsonobj.Obj, string, asker.Asker) (string, func(shared.PagesHeld, asker.Asker) (string, error), error)) mcpRun {
	return func(tl *mcp.Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
		answer, write, err := look(tl, args, base, user)
		if err != nil || write == nil {
			return answer, err
		}
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			var now *http.Request
			if now, err = sv.stillAsked(r); err != nil {
				return
			}
			if err = sv.toolMayWrite(userOf(now)); err != nil {
				return
			}
			answer, err = write(ph, userOf(now))
		})
		return answer, err
	}
}

// toolMayWrite: why user, who changes nothing (a viewer, a connection that
// only reads), is refused a tool that writes; nil for anyone else.
func (sv *Server) toolMayWrite(user asker.Asker) error {
	if sv.wk.Access.ChangesNothing(user) {
		return mcp.ToolErr(sv.wk.Access.WriteRefused(user, wiki.Place{}).String())
	}
	return nil
}

// runMCPTool: the rest of callMCPTool, for the tool of that name, which
// writes something where writes says so, answers with content where it
// has it, else with run (for a tool that writes pages, its Write under
// the lock callMCPTool holds).
func (sv *Server) runMCPTool(r *http.Request, name string, writes bool, content func(*mcp.Tools, jsonobj.Obj, string, asker.Asker) ([]mcp.ToolContent, error), run mcpRun, args jsonobj.Obj, base string) ([]mcp.ToolContent, error) {
	// Asked here first, for an answer that says why before the tool looks
	// at anything; the operations refuse the same on their own (CanWrite,
	// MayWriteTasks).
	if writes {
		if err := sv.toolMayWrite(userOf(r)); err != nil {
			return nil, err
		}
		// After it: who changes nothing hears that, not which name was wrong.
		if err := mcp.UnknownArgs(name, args); err != nil {
			return nil, err
		}
	}
	// Which connection the call came through goes with the arguments, for
	// the commit's message (mcpMark); whatever a client sent under that
	// name is replaced.
	delete(args, mcp.ViaArg)
	if via := viaOf(r); via != "" {
		args[mcp.ViaArg], _ = json.Marshal(via)
	}
	var out []mcp.ToolContent
	var err error
	tl := sv.tools()
	tl.Ctx = r.Context()
	tl.By, _ = r.Context().Value(handedKey{}).(shared.Handed)
	var text string // a Run or Write tool's answer, given with a landing's error too
	switch {
	case content != nil:
		out, err = content(tl, args, base, userOf(r))
	default:
		text, err = run(tl, args, base, userOf(r))
		out = mcp.TextContent(text)
	}
	err, shown := mcp.ShownOf(err)
	// What was saved is said first: a refusal or an unreadable file among
	// what failed of it (a new list's pin) alone says that nothing was.
	if said, ok := landingSaid(err); ok {
		oplog.Logf("MCP %s: %v", name, err)
		if text != "" { // what it made (create_task's task), found by a retry rather than made twice
			said += " What it made, to check rather than make again:\n\n" + text
		}
		err = mcp.ToolErr(said)
	} else if rf, ok := refusal.RefusalOf(err); ok {
		// What an operation refused (a bad date, a page that isn't there, a
		// viewer's change to something shared), from wherever in the tool, is
		// the tool's error, which the model can correct.
		err = mcp.ToolErr(rf.Text())
	} else if errors.Is(err, taskfiles.ErrCorrupt) {
		err = mcp.ToolErr("The tasks' storage can't be read right now; try again")
	} else if we := (*wiki.WriteError)(nil); errors.As(err, &we) {
		// A write refused part way: what it left, never git's or the
		// store's text, which may name a path on the server.
		oplog.Logf("MCP %s: %v", name, err)
		err = mcp.ToolErr(we.Said() + " (Zonewiki's log says why).")
	}
	// A refusal can come after a part has landed (replace_in_pages, space by
	// space), so every kind of error says it.
	return out, mcp.WithShownSaid(err, shown)
}
