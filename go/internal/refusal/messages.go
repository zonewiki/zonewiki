// Messages of package refusal: the text of its own refusal, ErrNotFound.
// The refusals' part of the catalog (go/guards/messages_guard_test.go holds it as
// the wiki's messages*.go).

package refusal

import "zonewiki/internal/said"

const (
	// msgNotFound: no such page or task, or not one the user may see.
	msgNotFound said.Message = "Not Found"
)
