// Package said is the types of the wiki's catalog of texts (the wiki's
// messages*.go): a text (Message) and a text with its values (Said). The
// wiki names them message and said (messages.go); the texts are the
// wiki's. go/guards/messages_guard_test.go holds every text said to the catalog.
package said

import (
	"fmt"
	"slices"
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

// SpaceName: a space's title, label or name, or a path that begins with its
// folder, as a text's value that Unlisted hides. A space the user just
// picked or typed is handed over as a plain string and stays.
type SpaceName string

// Unlisted: s with "(hidden)" for each list ("#%s") and each space (a
// SpaceName) it names, a text among its values too (sharing mode: the tasks'
// API).
func (s Said) Unlisted() Said {
	values := slices.Clone(s.values)
	for i, v := range values {
		switch v := v.(type) {
		case SpaceName:
			values[i] = "(hidden)"
		case Said:
			values[i] = v.Unlisted()
		}
	}
	return Said{Message(strings.ReplaceAll(string(s.key), "#%s", "%.0s(hidden)")), values}
}

// String: the text with its values put in its verbs.
func (s Said) String() string { return fmt.Sprintf(string(s.key), s.values...) }
