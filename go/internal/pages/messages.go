// The names of pages' messages: the types message and said (of
// internal/said) and msgNoPrivate, as packages shared and tasks declare
// their own (go/internal/shared/messages.go). The texts more than one
// area says are shared's (shared.MsgX); pages' own are in
// messages_pages.go and messages_notes.go.

package pages

import (
	"zonewiki/internal/access"
	saidpkg "zonewiki/internal/said"
)

// message: a text of the catalog, a format its values are put into
// (said.Message).
type message = saidpkg.Message

// said: a text of the catalog with its values, made by with
// (msgNoPage.With(slug)) and told by String() (said.Said).
type said = saidpkg.Said

// Who wasn't given a private place, making something in it (LacksPrivate).
const (
	msgNoPrivate = access.MsgNoPrivate
)
