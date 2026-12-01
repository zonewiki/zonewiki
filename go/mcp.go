// The MCP (Model Context Protocol) server: lets an LLM
// client read and write the wiki through tools, at POST /mcp (MCP's
// "Streamable HTTP" transport, answering each request with plain JSON; no
// event stream, no sessions). The tools are in mcptools.go; the tool
// definitions, as clients see them, in mcp_tools.json.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"zonewiki/internal/jsonobj"
)

// Versions this server speaks; it answers with the client's if listed here,
// else with the newest. The tools-only subset used here is the same in all.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// mcpInstructions is short: Claude Code cuts a server's instructions at
// about 2 KB, so what every session needs comes first and the tools' own
// descriptions carry the details. The wiki's guide follows them
// (instructionsWithGuide).
const mcpInstructions = "Zonewiki is the user's personal wiki: their pages in markdown, plus Tasks, " +
	"their task list, and Notes, quick notes not yet filed into the wiki. Use search_wiki when an answer may be in what the user " +
	"wrote down (it finds tasks too, and matches meaning as well as words, so " +
	"phrase queries the way the notes might), then read_page for a page's full " +
	"text. search_tasks filters tasks by tag and status; grep_wiki finds every " +
	"occurrence of exact text. Cite pages and tasks by their URL. For questions " +
	"about Zonewiki itself, call zone_help.\n\n" +
	"When you research something elsewhere (an issue tracker, chat, mail, code, " +
	"the web) and find a fact that a wiki page on the topic lacks or " +
	"contradicts, offer to add it: name the page and each fact in one line, once " +
	"per answer. Write only when the user agrees.\n\n" +
	"Writing: before creating a page, search for one that covers the topic and " +
	"extend it instead. edit_page and append_to_page change pages, write_page " +
	"creates them, rename_page keeps links working; create_task and update_task " +
	"keep their tasks. Every write is a git commit the user can undo; give each a " +
	"short summary, its commit message. The user's guides (for the wiki, and a " +
	"folder's CLAUDE.md or AGENTS.md) say where things go and how to write them: " +
	"call read_guides before drafting, and pass their ids as guides when writing."

//go:embed mcp_tools.json
var mcpToolsJSON []byte

// mcpTools: the tool definitions, in order.
var mcpTools = func() []map[string]any {
	var tools []map[string]any
	if err := json.Unmarshal(mcpToolsJSON, &tools); err != nil {
		panic("mcp_tools.json: " + err.Error())
	}
	return tools
}()

// toolError is a tool failing in a way the model should see (bad slug, …):
// a result with isError, not a protocol error, so the model can correct
// itself.
type toolError struct{ msg string }

func (e *toolError) Error() string { return e.msg }

func toolErr(msg string) error { return &toolError{msg} }

// rpcResponse: a JSON-RPC answer, its id the request's (null when it had
// none that could be read).
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcFault       `json:"error,omitempty"`
}

type rpcFault struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func rpcError(id json.RawMessage, code int, message string) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcFault{code, message}}
}

func rpcResult(id json.RawMessage, result any) *rpcResponse {
	return &rpcResponse{JSONRPC: "2.0", ID: id, Result: result}
}

type initializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools struct {
			ListChanged bool `json:"listChanged"`
		} `json:"tools"`
	} `json:"capabilities"`
	ServerInfo struct {
		Name    string `json:"name"`
		Title   string `json:"title"`
		Version string `json:"version"`
	} `json:"serverInfo"`
	Instructions string `json:"instructions"`
}

// toolContent: a part of a tool's answer: text, or an image (read_file),
// its bytes base64 in Data.
type toolContent struct {
	Type     string
	Text     string
	Data     string
	MimeType string
}

func (c toolContent) MarshalJSON() ([]byte, error) {
	if c.Type == "image" {
		return json.Marshal(struct {
			Type     string `json:"type"`
			Data     string `json:"data"`
			MimeType string `json:"mimeType"`
		}{c.Type, c.Data, c.MimeType})
	}
	return json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{c.Type, c.Text})
}

// textContent: a tool's answer of text alone.
func textContent(text string) []toolContent { return []toolContent{{Type: "text", Text: text}} }

type toolResult struct {
	Content []toolContent `json:"content"`
	IsError bool          `json:"isError"`
}

// knownTool: a tool tools/list shows.
func knownTool(name string) bool {
	for _, t := range mcpTools {
		if t["name"] == name {
			return true
		}
	}
	return false
}

// mcpKnows: the JSON-RPC methods handleMCP answers (a test holds the two
// together).
func mcpKnows(method string) bool {
	switch method {
	case "initialize", "ping", "tools/list", "tools/call":
		return true
	}
	return false
}

// laterVersion: a request whose MCP-Protocol-Version header names a version
// Zonewiki doesn't speak, for a method it doesn't know: the probe of a client
// of a later version (server/discover of 2026-07-28, which has no
// initialize). The answer is a 400 with an error of no later version's
// kind, which tells such a client to begin with initialize (its backward
// compatibility); the versions from 2025-06-18 on want a 400 for a version
// not spoken anyway. A method Zonewiki knows is answered as ever: it needs
// no session. initialize sets its version in its body.
func laterVersion(r *http.Request, body []byte) (*rpcResponse, bool) {
	v := r.Header.Get("MCP-Protocol-Version")
	if v == "" || slices.Contains(protocolVersions, v) {
		return nil, false
	}
	msg, ok := jsonobj.Parse(body)
	method, _ := jsonobj.As[string](msg["method"])
	id, hasID := msg["id"]
	if !ok || !hasID || method == "" || mcpKnows(method) {
		return nil, false
	}
	return rpcError(id, -32000, "Bad Request: this server speaks MCP "+strings.Join(protocolVersions, ", ")+
		", not "+v+": begin with initialize"), true
}

// handleMCP answers one JSON-RPC message. Notifications and responses (no
// id, or no method) get nil: the transport answers those with 202 and no
// body. callTool runs a tool, its error a toolError for the model; any
// other error (a failed write) is returned, for a 500.
func (wk *Wiki) handleMCP(message json.RawMessage, user asker, callTool func(name string, args jsonObj) ([]toolContent, error)) (*rpcResponse, error) {
	msg, ok := jsonobj.Parse(message)
	if v, _ := jsonobj.As[string](msg["jsonrpc"]); !ok || v != "2.0" {
		return rpcError(nil, -32600, "Invalid Request"), nil
	}
	method, ok := jsonobj.As[string](msg["method"])
	id, hasID := msg["id"]
	if !ok {
		return nil, nil // a response to something we never asked
	}
	if !hasID {
		return nil, nil // a notification, e.g. notifications/initialized
	}
	params := jsonObj{}
	if !msg.Null("params") {
		if params, ok = jsonobj.Parse(msg["params"]); !ok {
			return rpcError(id, -32602, "params must be an object"), nil
		}
	}
	switch method {
	case "initialize":
		var res initializeResult
		res.ProtocolVersion = protocolVersions[0]
		if v, _ := jsonobj.As[string](params["protocolVersion"]); slices.Contains(protocolVersions, v) {
			res.ProtocolVersion = v
		}
		res.ServerInfo.Name, res.ServerInfo.Title, res.ServerInfo.Version = "zonewiki", "Zonewiki", version
		res.Instructions = wk.instructionsWithGuide(user)
		return rpcResult(id, res), nil
	case "ping":
		return rpcResult(id, struct{}{}), nil
	case "tools/list":
		return rpcResult(id, map[string]any{"tools": wk.toolList(user)}), nil
	case "tools/call":
		name, isStr := jsonobj.As[string](params["name"])
		if !isStr || !knownTool(name) {
			if !isStr {
				name = string(params["name"])
			}
			return rpcError(id, -32602, "Unknown tool: "+name), nil
		}
		args := jsonObj{}
		if !params.Null("arguments") {
			if args, ok = jsonobj.Parse(params["arguments"]); !ok {
				return rpcError(id, -32602, "arguments must be an object"), nil
			}
		}
		wk.countUsage(func(d *usageDay) { d.MCPCalls++ })
		wk.usageActive(user.Name)
		content, err := callTool(name, args)
		isError := false
		if err != nil {
			var te *toolError
			var ce *writeError
			switch {
			case errors.As(err, &te):
				content = textContent(te.msg)
			case errors.As(err, &ce):
				content = textContent(ce.Error())
			default:
				return nil, err
			}
			isError = true
		}
		return rpcResult(id, toolResult{content, isError}), nil
	}
	return rpcError(id, -32601, "Method not found: "+method), nil
}

// mcpAuthorized: the request carries the wiki's MCP token as a bearer
// token, or with users one user's token (configfile.go): the tools act
// as that user. The tools write (pages, tasks), so /mcp is off until a
// token is set: open, it would let anything that reaches the port change
// the wiki, password or not. user: who asks with the token: its user, with
// what the connection it is of was given less (an MCP token is of none:
// the user with all they may; their token that only reads, mcp-read-token:
// the user, read-only as a connection told to only read is). via: that
// connection's name, for what it writes (commitTrailers). The one place a
// token becomes an asker.
func (wk *Wiki) mcpAuthorized(r *http.Request) (user asker, via string, ok bool) {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return asker{}, "", false
	}
	given := strings.TrimSpace(auth[len("Bearer "):])
	s := wk.settings()
	if s.Users == nil {
		if tokenMatches(given, s.MCPToken) {
			return asker{}, "", true
		}
		if tokenMatches(given, s.MCPReadToken) {
			return less{ReadOnly: true}.asker(""), "", true
		}
		return wk.connectionUser(s, given)
	}
	for _, u := range s.Users {
		if u.Disabled {
			continue
		}
		if tokenMatches(given, u.MCPToken) {
			return asUser(u.Name), "", true
		}
		if tokenMatches(given, u.MCPReadToken) {
			return less{ReadOnly: true}.asker(u.Name), "", true
		}
	}
	return wk.connectionUser(s, given)
}

// connectionUser: given is the access token of a connection (grants.go),
// whose user may still have one: that user, with what the connection was
// given less, and the name its client gave (clientName: never "", which
// is an MCP token's).
func (wk *Wiki) connectionUser(s *Settings, given string) (user asker, via string, ok bool) {
	if !oauthOn(s) {
		return asker{}, "", false
	}
	if g := wk.grantOf(given); g != nil && validGrantUser(s, g.User) {
		return g.asker(g.User), clientName(g.Client), true
	}
	return asker{}, "", false
}

// mcpOn: some token is set, so /mcp answers.
func (wk *Wiki) mcpOn() bool {
	s := wk.settings()
	if s.Users == nil {
		return s.MCPToken != "" || s.MCPReadToken != ""
	}
	for _, u := range s.Users {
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

// mcpEndpoint: MCP over HTTP, one JSON-RPC message (or a batch) per POST,
// answered with JSON. GET (a server-sent event stream) and DELETE (ending
// a session) aren't offered: there are no notifications and no sessions.
func (wk *Wiki) mcpEndpoint(w http.ResponseWriter, r *http.Request) {
	// With OAuth a client that sends no token is told where to get one (a
	// 401 naming the metadata, RFC 9728), token set or not.
	challenge := "Bearer"
	if s := wk.settings(); oauthOn(s) {
		challenge = `Bearer resource_metadata="` + resourceMetaURL(s, r) + `", scope="` + oauthScope + `"`
	} else if !wk.mcpOn() {
		msg := "MCP is off: make a token at /assistant in the browser (or on the host: zonewiki config token, " +
			"with run.sh ./run.sh config token) and send it as 'Authorization: Bearer <token>'"
		if wk.settings().Users != nil {
			msg = "MCP is off: a user makes their token at /assistant in the browser (or on the host: zonewiki user token NAME, " +
				"with run.sh ./run.sh user token NAME) and sends it as 'Authorization: Bearer <token>'"
		}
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
	user, via := asker{}, ""
	ok, wait := wk.mcpThrottle.try(wk, wk.clientKey(r), "", func() (ok bool) { // a token names no account
		user, via, ok = wk.mcpAuthorized(r)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": waitMessage(wait)})
		return
	}
	if !ok {
		w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Unauthorized: wrong or missing bearer token"})
		return
	}
	r = withAsker(r, user, via)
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
	if !json.Valid(body) {
		writeJSON(w, http.StatusBadRequest, rpcError(nil, -32700, "Parse error"))
		return
	}
	call := func(name string, args jsonObj) ([]toolContent, error) { return wk.callMCPTool(r, name, args) }
	if batch, ok := jsonobj.As[[]json.RawMessage](body); ok { // a batch (protocol 2025-03-26)
		if len(batch) > mcpBatchMost {
			writeJSON(w, http.StatusBadRequest, rpcError(nil, -32600, "Invalid Request: a batch holds at most "+itoa(mcpBatchMost)+" messages"))
			return
		}
		replies := []*rpcResponse{}
		for _, m := range batch {
			reply, err := wk.handleMCP(m, user, call)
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
	reply, err := wk.handleMCP(body, user, call)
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
