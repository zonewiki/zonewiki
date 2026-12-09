package content

import "testing"

// freshUsage: the next UsedBytes walks the wiki (the figure is the
// process's, not a test's).
func freshUsage(t *testing.T, cn *Content) {
	cn.ForgetUsage()
	t.Cleanup(cn.ForgetUsage)
}
