// The names of content's messages: the types message and said (of
// internal/said), as packages shared, pages and tasks declare their own
// (go/internal/shared/messages.go). Content says no text of its own: the
// texts more than one area says are shared's (shared.MsgX), each area's
// own in its package's messages_<area>.go; its tests name these two.

package content

import saidpkg "zonewiki/internal/said"

// message: a text of the catalog, a format its values are put into
// (said.Message).
type message = saidpkg.Message

// said: a text of the catalog with its values, made by with
// (msgNoPage.With(slug)) and told by String() (said.Said).
type said = saidpkg.Said
