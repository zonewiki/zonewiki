// Package refusal: an operation that won't do what was asked says so with
// a *refusalError, why (its kind) and a message for the user. Page
// operations (content's pageops*.go), task writes (tasks.go) and an embed's
// settings all refuse this way, and each door turns a refusal into its own
// answer: the page routes a status or a dialog's message (pageFailed), the
// tasks API a status with {"error": …} (tasksRoute), the MCP tools a tool
// error the model can correct (callMCPTool), each with the refusal's
// Text(). Anything else an operation returns is a failure: a 500, or a
// protocol error.
//
// An operation builds no sentence: it refuses with a key of a catalog (the
// wiki's messages.go, whose comment says where a new text goes) and the
// values the key's text takes, names and numbers as they are at the call:
// refusal.Refuse(msgNoNote, slug). The kind is said at the call, not with
// the text, since one text may be said with different kinds:
// refusal.RefuseAs(refusal.RefusedNotFound, msgNoNote, slug). What a helper
// says, for a refusal and other doors too (ReadOnlyWhy), is a said, refused
// with whole: refusal.RefuseSaid(refusal.RefusedReadOnly,
// wk.ReadOnlyWhy(user, slug)). The package knows no wiki: it is a leaf
// beside said.

package refusal

import (
	"errors"

	"zonewiki/internal/said"
)

// Refusal: why an operation refused.
type Refusal int

const (
	RefusedInvalid   Refusal = iota // can't be done as asked: 400, or the dialog's message
	RefusedNotFound                 // no such page or task, or not one the user may see: 404
	RefusedExists                   // a page by the new name is there already
	RefusedProtected                // the home page: never deleted or renamed
	RefusedUnchanged                // the page already is what the write would make it
	RefusedFull                     // the wiki would hold more than storage-max: 507 (CheckRoom)
	RefusedReadOnly                 // a viewer changing something shared, an editor a guide: 403 (ReadOnlyWhy)
	RefusedConflict                 // what the change started from has changed since: 409
	RefusedTooLarge                 // a request body over its limit: 413
)

// refusalError: an operation refused, with a message for the user: a key
// of the catalog and the values its text takes. As an error it says its
// Text.
type refusalError struct {
	Kind Refusal
	said.Said
}

// Text: the message for the user, the key's text with its values.
func (e *refusalError) Text() string { return e.Said.String() }

func (e *refusalError) Error() string { return e.Text() }

// Refuse: the operation can't be done as asked; RefuseAs: refused, of kind k.
func Refuse(key said.Message, values ...any) error {
	return &refusalError{RefusedInvalid, key.With(values...)}
}

// RefuseAs: Refuse with the kind k (RefusedNotFound, RefusedReadOnly …),
// which says how a door answers it (a 404, a 403).
func RefuseAs(k Refusal, key said.Message, values ...any) error {
	return &refusalError{k, key.With(values...)}
}

// RefuseSaid: refused, of kind k, with what a helper said (ReadOnlyWhy).
func RefuseSaid(k Refusal, s said.Said) error { return &refusalError{k, s} }

// RefusalOf: err's refusal, if it is one.
func RefusalOf(err error) (*refusalError, bool) {
	var re *refusalError
	ok := errors.As(err, &re)
	return re, ok
}

// ErrNotFound: no such task, or not one the user may see.
var ErrNotFound = RefuseAs(RefusedNotFound, msgNotFound)
