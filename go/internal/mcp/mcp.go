// The MCP (Model Context Protocol) server: lets an LLM
// client read and write the wiki through tools. Here the protocol, one
// JSON-RPC message answered (HandleMCP); its HTTP door, POST /mcp, is in
// mcpweb.go. The tools are in mcptools.go; the tool definitions, as
// clients see them, in mcp_tools.json.

package mcp

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// Versions this server speaks; it answers with the client's if listed here,
// else with the newest. The tools-only subset used here is the same in all.
var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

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
	"keep their tasks. What markdown can't show (an interactive chart, a report " +
	"for a big screen) can be one self-contained HTML file, which upload_file " +
	"puts on a page. " + mcpUndoSentence + "The user's guides (for the wiki, and a " +
	"folder's CLAUDE.md or AGENTS.md) say where things go and how to write them: " +
	"call read_guides before drafting, and pass their ids as guides when writing."

// mcpUndoSentence: what the instructions say of a write where the wiki
// keeps its history; mcpNoHistorySentence in its place where it keeps
// none (Caps.History off: nothing to undo a write with), so no assistant
// tells its user a write can be undone that can't.
const (
	mcpUndoSentence      = "Every write is a version in the wiki's history that the user can undo; give each a short summary, its message in the history. "
	mcpNoHistorySentence = "This wiki keeps no history, so a write can't be undone: read before you change; give each write a short summary. "
)

// Tools is the assistants' tools of one wiki: what answers the MCP
// protocol and runs a tool. Every function of the package that reaches the
// wiki is a method of *Tools, its receiver called tl, and reaches the wiki
// as tl.wk: tl.wk.Access.CanSee(…) asks the wiki, tl.readPage(…) is a
// tool. An operation has a *Wiki and no tools, so Go itself refuses a
// call from an operation to a tool.
//
// It holds nothing but its wiki, set where it is made and never changed:
// a goroutine or a closure that has tl has the same wiki for as long as it
// runs. It is cheap to make, so it is made where it is used: the web makes
// one for a call through its wiki (For, in Server.tools), and a test where
// it calls a tool (toolsFor in this package's tests, For in the others').
type Tools struct {
	wk  *wiki.Wiki
	By  shared.Handed   // the token or connection the call came through, for an upload ticket (none: the ticket is never spent)
	Ctx context.Context // the request's: a search stops once it has ended (none: at its time limit alone)
}

// context: Ctx, or one that never ends.
func (tl *Tools) context() context.Context {
	if tl.Ctx == nil {
		return context.Background()
	}
	return tl.Ctx
}

// For: the assistants' tools of the wiki wk, where they are used: the
// web's for a call (Server.tools), a test's where it calls a tool.
func For(wk *wiki.Wiki) *Tools { return &Tools{wk: wk} }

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
// itself. As an error it says msg.
type toolError struct{ msg string }

func (e *toolError) Error() string { return e.msg }

// ToolErr: a tool's failure that the model reads and can correct itself by
// (a bad slug, a missing argument), msg its words: HandleMCP answers it as a
// result with isError, not as a JSON-RPC error. A tool's own words, not the
// refusals' catalog.
func ToolErr(msg string) error { return &toolError{msg} }

// RPCResponse: a JSON-RPC answer, its id the request's (null when it had
// none that could be read).
type RPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcFault       `json:"error,omitempty"`
}

type rpcFault struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// RPCError: a JSON-RPC error answer to the request id (nil where it had
// none that could be read), code as JSON-RPC numbers them (-32600 an
// invalid request, -32602 bad params …).
func RPCError(id json.RawMessage, code int, message string) *RPCResponse {
	return &RPCResponse{JSONRPC: "2.0", ID: id, Error: &rpcFault{code, message}}
}

func rpcResult(id json.RawMessage, result any) *RPCResponse {
	return &RPCResponse{JSONRPC: "2.0", ID: id, Result: result}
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

// ToolContent: a part of a tool's answer: text, or an image (read_file),
// its bytes base64 in Data. Its JSON, MCP's, is MarshalJSON's
// (json.Marshaler): an image's without its text, a text's without data.
type ToolContent struct {
	Type     string // "text" or "image"
	Text     string // a text's
	Data     string // an image's bytes, base64
	MimeType string // an image's type (image/png …)
}

func (c ToolContent) MarshalJSON() ([]byte, error) {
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

// TextContent: a tool's answer of text alone.
func TextContent(text string) []ToolContent { return []ToolContent{{Type: "text", Text: text}} }

type toolResult struct {
	Content []ToolContent `json:"content"`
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

// Answers: the JSON-RPC methods HandleMCP answers (a test holds the two
// together).
func Answers(method string) bool {
	switch method {
	case "initialize", "ping", "tools/list", "tools/call":
		return true
	}
	return false
}

// calledKnown: callTool of the tool name with args, unless they hold one it
// doesn't have (unknownArgs: refused, the tool not run). Who changes nothing
// (reads: a viewer, a connection that only reads) isn't asked: callTool
// refuses them the tool, whatever the arguments are called.
func calledKnown(reads bool, name string, args jsonobj.Obj, callTool func(name string, args jsonobj.Obj) ([]ToolContent, error)) ([]ToolContent, error) {
	if err := unknownArgs(name, args); err != nil && !reads {
		return nil, err
	}
	return callTool(name, args)
}

// HandleMCP answers one JSON-RPC message. Notifications and responses (no
// id, or no method) get nil: the transport answers those with 202 and no
// body. callTool runs a tool, its error a toolError for the model, or a
// WriteError, whose Said the model is told (the whole error logged); any
// other error (a failed write) is returned, for a 500.
func (tl *Tools) HandleMCP(message json.RawMessage, user asker.Asker, callTool func(name string, args jsonobj.Obj) ([]ToolContent, error)) (*RPCResponse, error) {
	msg, ok := jsonobj.Parse(message)
	if v, _ := jsonobj.As[string](msg["jsonrpc"]); !ok || v != "2.0" {
		return RPCError(nil, -32600, "Invalid Request"), nil
	}
	method, ok := jsonobj.As[string](msg["method"])
	id, hasID := msg["id"]
	if !ok {
		return nil, nil // a response to something we never asked
	}
	if !hasID {
		return nil, nil // a notification, e.g. notifications/initialized
	}
	params := jsonobj.Obj{}
	if !msg.Null("params") {
		if params, ok = jsonobj.Parse(msg["params"]); !ok {
			return RPCError(id, -32602, "params must be an object"), nil
		}
	}
	switch method {
	case "initialize":
		var res initializeResult
		res.ProtocolVersion = ProtocolVersions[0]
		if v, _ := jsonobj.As[string](params["protocolVersion"]); slices.Contains(ProtocolVersions, v) {
			res.ProtocolVersion = v
		}
		res.ServerInfo.Name, res.ServerInfo.Title, res.ServerInfo.Version = "zonewiki", "Zonewiki", store.Version
		res.Instructions = tl.instructionsWithGuide(user)
		return rpcResult(id, res), nil
	case "ping":
		return rpcResult(id, struct{}{}), nil
	case "tools/list":
		return rpcResult(id, map[string]any{"tools": tl.toolList(user)}), nil
	case "tools/call":
		name, isStr := jsonobj.As[string](params["name"])
		if !isStr || !knownTool(name) {
			if !isStr {
				name = string(params["name"])
			}
			return RPCError(id, -32602, "Unknown tool: "+name), nil
		}
		args := jsonobj.Obj{}
		if !params.Null("arguments") {
			if args, ok = jsonobj.Parse(params["arguments"]); !ok {
				return RPCError(id, -32602, "arguments must be an object"), nil
			}
		}
		tl.wk.Store.CountUsage(func(d *store.UsageDay) { d.MCPCalls++ })
		tl.wk.Store.UsageActive(user.Name)
		content, err := calledKnown(tl.wk.Access.ChangesNothing(user), name, args, callTool)
		isError := false
		if err != nil {
			var te *toolError
			var ce *wiki.WriteError
			switch {
			case errors.As(err, &te):
				content = TextContent(te.msg)
			case errors.As(err, &ce):
				// What the write left, never what failed (git's or the
				// store's text, which may name a folder on the server):
				// that goes to the log.
				oplog.Logf("MCP %s: %v", name, err)
				content = TextContent(ce.Said())
			default:
				return nil, err
			}
			isError = true
		}
		return rpcResult(id, toolResult{content, isError}), nil
	}
	return RPCError(id, -32601, "Method not found: "+method), nil
}
