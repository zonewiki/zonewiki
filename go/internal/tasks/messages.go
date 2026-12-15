// The names of tasks' messages: the types message and said (of
// internal/said) and msgNoPrivate, as package shared declares its own
// (go/internal/shared/messages.go). The texts more than one area says are
// shared's (shared.MsgX); tasks' own are in messages_tasks.go and
// messages_lists.go.

package tasks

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
