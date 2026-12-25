// Package said is the types of the wiki's catalog of texts (the wiki's
// messages*.go): a text (Message) and a text with its values (Said). The
// wiki names them message and said (messages.go); the texts are the
// wiki's. go/messages_guard_test.go holds every text said to the catalog.
package said

import (
	"fmt"
	"strings"
)

// Message: a text of the catalog, a format its values are put into.
type Message string

// Said: a text of the catalog with its values, said before anyone has
// decided how it is told: a refusal (RefuseSaid), a tool's error, an HTTP
// answer. It holds its values until String() puts them in, so they are the
// strings and numbers they were when it was made, never a pointer to
// something that changes after. A Said is a Stringer, so one can be the
// value of another text's %s.
type Said struct {
	key    Message
	values []any
}

// With: the text m with its values, said.
func (m Message) With(values ...any) Said { return Said{m, values} }

// unlisted: a list and a space as the catalog's texts write them, hidden.
var unlisted = strings.NewReplacer("#%s", "%.0s(hidden)", "the space %s", "the space %.0s(hidden)")

// Unlisted: s with "(hidden)" for each list ("#%s") and each space ("the
// space %s") it names (sharing mode: the tasks' API).
func (s Said) Unlisted() Said {
	return Said{Message(unlisted.Replace(string(s.key))), s.values}
}

// String: the text with its values put in its verbs.
func (s Said) String() string { return fmt.Sprintf(string(s.key), s.values...) }
