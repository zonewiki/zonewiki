package wiki

import (
	"errors"
	"zonewiki/internal/shared"
)

// The helpers of the tests of moves between spaces, which moved to
// go/internal/content (spacemoves_test.go), that the wiki's tests still
// call (tasklists_test.go).

// question: the question err asks, "" for none.
func question(err error) string {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Text()
	}
	return ""
}
