// Package wiki is the operations of one wiki: its pages, tasks and lists,
// notes, places and who may see and change what, history and undo, search,
// settings, users and mail. The tools, the web and package main's commands
// call it; it knows none of them, nor HTTP: an operation is handed who asks
// (Asker) and what was asked, and says what it did or why it refused
// (Refuse, messages.go). Start at Wiki (wiki.go), whose methods the
// operations are; then Place, PlaceOf and CanSee (place.go, access.go) for
// who sees what, and content's placelanding.go for how a page is written.
package wiki
