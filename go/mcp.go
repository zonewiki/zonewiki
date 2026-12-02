// The MCP (Model Context Protocol) server: lets an LLM
// client read and write the wiki through tools. Here the protocol, one
// JSON-RPC message answered (handleMCP); its HTTP door, POST /mcp, is in
// mcpweb.go. The tools are in mcptools.go; the tool definitions, as
// clients see them, in mcp_tools.json.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki"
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

// tools is the assistants' tools of one wiki: what answers the MCP
// protocol and runs a tool. Every function of an mcp file (layerFiles in
// layers_guard_test.go) that reaches the wiki is a method of *tools, its
// receiver called tl, and reaches the wiki as tl.wk: tl.wk.CanSee(…) asks
// the wiki, tl.readPage(…) is a tool. An operation has a *Wiki and no
// tools, so Go itself refuses a call from an operation to a tool.
//
// It holds nothing but its wiki, set where it is made and never changed:
// a goroutine or a closure that has tl has the same wiki for as long as it
// runs. It is cheap to make, so it is made where it is used: the web layer
// makes one for a call through its wiki (server.tools), and a test where
// it calls a tool (toolsFor, in the tests).
type tools struct {
	wk *wiki.Wiki
}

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

// handleMCP answers one JSON-RPC message. Notifications and responses (no
// id, or no method) get nil: the transport answers those with 202 and no
// body. callTool runs a tool, its error a toolError for the model; any
// other error (a failed write) is returned, for a 500.
func (tl *tools) handleMCP(message json.RawMessage, user wiki.Asker, callTool func(name string, args wiki.JSONObj) ([]toolContent, error)) (*rpcResponse, error) {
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
	params := wiki.JSONObj{}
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
		res.ServerInfo.Name, res.ServerInfo.Title, res.ServerInfo.Version = "zonewiki", "Zonewiki", wiki.Version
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
			return rpcError(id, -32602, "Unknown tool: "+name), nil
		}
		args := wiki.JSONObj{}
		if !params.Null("arguments") {
			if args, ok = jsonobj.Parse(params["arguments"]); !ok {
				return rpcError(id, -32602, "arguments must be an object"), nil
			}
		}
		tl.wk.CountUsage(func(d *wiki.UsageDay) { d.MCPCalls++ })
		tl.wk.UsageActive(user.Name)
		content, err := callTool(name, args)
		isError := false
		if err != nil {
			var te *toolError
			var ce *wiki.WriteError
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
