// Messages of the store (storage.go): a wiki with no room left: a part of
// the catalog (go/messages_guard_test.go).

package store

import (
	"zonewiki/internal/said"
)

// Room in the wiki (CheckRoom).
const (
	msgStorageFull said.Message = "The wiki is full: %s of %s used. Delete pages or files to make room."
)
