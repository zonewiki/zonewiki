// Package mcp is the assistants' tools: the MCP (Model Context Protocol)
// server, which answers one JSON-RPC message (Tools.HandleMCP), and the
// tools an LLM client reads and writes the wiki through, with their table
// (MCPToolTable) and their definitions as clients see them
// (mcp_tools.json). The web (go/internal/web) brings it a message over
// HTTP (POST /mcp) and makes the tools for each call (For); it names
// nothing of the web, nor net/http.
package mcp
