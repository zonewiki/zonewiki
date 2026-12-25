package content

import (
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/store/storetest"
)

// The helpers of the history, changes, grep, guides and lookup tests (piece
// x3) that run on either store; accesstest holds the shared set.

// x3FailingWiki: a wiki on the SQLite store (skipped without it) whose
// store fails as *fail names (storetest.FailingStore), users and spaces as config and
// spaces give them (name to its members line).
func x3FailingWiki(t *testing.T, config string, spaces map[string]string) (*Content, *string) {
	t.Helper()
	fail, wrap := storetest.Failing(t)
	cn := writersOnSQLiteAs(t, wrap)
	accesstest.TakeConfig(t, cn.Access, config)
	for name, members := range spaces {
		accesstest.WriteSpace(t, cn.Access, name, members)
	}
	return cn, fail
}
