package content

import (
	"testing"
	"zonewiki/internal/store/storetest"
)

// storeOnDiskOnly: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	storetest.OnDiskOnly(t, why)
}
