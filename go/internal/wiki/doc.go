// Package wiki is the wiki layer: one wiki as a running Zonewiki has it
// (Wiki) and the operations on it: pages, tasks and their lists, notes,
// places and access, history and undo, refusals and their catalog,
// settings, users, mail, the files Zonewiki keeps beside the pages, and the
// wiki's own search. The tools (go/internal/mcp), the web
// (go/internal/web) and package main's commands call it; it names nothing
// of theirs, nor net/http.
package wiki
