package wiki

import "testing"

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, wk *Wiki) {
	wk.ForgetUsage()
	t.Cleanup(wk.ForgetUsage)
}
