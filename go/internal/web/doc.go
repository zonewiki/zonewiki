// Package web is the web layer: the routes and their handlers, the views
// and their templates, login, sessions, OAuth, the browser's files, and the
// HTTP door of the assistants (/mcp), all of one wiki through its Server.
// It is the one package that serves HTTP: it reads a request, calls the
// wiki (go/internal/wiki) or the tools (go/internal/mcp), and writes the
// answer; package main, above it, only makes the server (New) and starts it.
// Start at Server and NewHandler (server.go), where every route is
// registered with its gates, then page (views.go), which every view goes by.
package web
