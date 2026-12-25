package shared

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/store/storetest"
)

// TestUncommittedDiffOfAPage's and TestPageChangeOfAPage's failing cases
// on SQLite: the store's Diff, Unversioned or Log fails; an error, or ok
// false, never "no change".
func TestOnSQLiteUncommittedDiffAndPageChangeFailClosed(t *testing.T) {
	fault, _ := storetest.OnSQLite(t, writersSQLiteOpen, "TestUncommittedDiffOfAPage and TestPageChangeOfAPage")
	cn := importOpContent(t)
	cn.PageStore()
	accesstest.LandEdit(t, cn.Access, "alice", "main/a.md", "# A\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "main/b.md", "# B\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "main/a.md", "# A\nmore\n", true)
	a, b, ctx := filepath.Join(cn.Cfg.Data, "main", "a.md"), filepath.Join(cn.Cfg.Data, "main", "b.md"), t.Context()
	if d, err := cn.UncommittedDiff(ctx, a); err != nil || !strings.Contains(d, "+more") {
		t.Fatalf("the draft's diff: %q %v", d, err)
	}
	if dirty, _, _, ok := cn.PageChange("main/a.md", a); !dirty || !ok {
		t.Fatalf("the draft: %v %v", dirty, ok)
	}
	if dirty, _, at, ok := cn.PageChange("main/b.md", b); dirty || at.IsZero() || !ok {
		t.Fatalf("b as landed: %v %v %v", dirty, at, ok)
	}
	*fault = storetest.FailOps("Diff")
	if d, err := cn.UncommittedDiff(ctx, a); err == nil {
		t.Errorf("the store's diff failed: %q, no error", d)
	}
	for _, op := range []string{"Unversioned", "Log"} {
		*fault = storetest.FailOps(op)
		if _, _, _, ok := cn.PageChange("main/b.md", b); ok {
			t.Errorf("%s failing: ok", op)
		}
	}
}
