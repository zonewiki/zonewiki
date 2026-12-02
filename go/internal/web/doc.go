// Package web is the web layer: the routes and their handlers, the views
// and their templates, login, sessions, OAuth, the browser's files, and the
// HTTP door of the assistants (/mcp), all of one wiki through its Server.
// Package main makes the server of the wiki it serves (New), listens and
// serves; the web calls the tools (go/internal/mcp) and the wiki
// (go/internal/wiki), and reads requests and writes answers for them.
package web
