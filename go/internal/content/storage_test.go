package content

import "testing"

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, cn *Content) {
	cn.ForgetUsage()
	t.Cleanup(cn.ForgetUsage)
}

// usedKnown: what the wiki holds (UsedBytes), the test failed where its
// size can't be told.
func usedKnown(t *testing.T, cn *Content, fresh bool) int64 {
	t.Helper()
	n, err := cn.UsedBytes(fresh)
	if err != nil {
		t.Fatal(err)
	}
	return n
}
