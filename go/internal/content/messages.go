// The names of content's messages: the types message and said (of
// internal/said) and msgNoPrivate, which content's pages use as packages
// shared and tasks declare their own (go/internal/shared/messages.go). The
// texts more than one area says are shared's (shared.MsgX); each area's
// own are in its messages_<area>.go.

package content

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
