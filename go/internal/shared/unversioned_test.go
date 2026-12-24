package shared

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
)

// A page's uncommitted change as a patch: all of a file git never saw, a
// committed file's change, none for a file as committed; an error, not
// "", where the history couldn't say (a broken repository, a status that
// failed) or the file isn't the wiki's.
func TestUncommittedDiffOfAPage(t *testing.T) {
	storetest.OnDiskOnly(t, "a page's text on disk git hasn't committed, and git's status failing; SQLite's case: TestOnSQLiteUncommittedDiffAndPageChangeFailClosed")
	cn := importOpContent(t)
	path, ctx := filepath.Join(cn.Cfg.Data, "main/a.md"), t.Context()
	versionsTestWrite(t, cn, "main/a.md", "# A\nnew\n", "")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || !strings.Contains(d, "+# A\n+new") {
		t.Errorf("never committed: %q %v", d, err)
	}
	versionsTestWrite(t, cn, "main/a.md", "# A\nnew\n", "Create a")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || d != "" {
		t.Errorf("as committed: %q %v", d, err)
	}
	versionsTestWrite(t, cn, "main/a.md", "# A\nchanged\n", "")
	if d, err := cn.UncommittedDiff(ctx, path); err != nil || !strings.Contains(d, "-new\n+changed") {
		t.Errorf("changed: %q %v", d, err)
	}
	if d, err := cn.UncommittedDiff(ctx, filepath.Join(t.TempDir(), "x.md")); err == nil {
		t.Errorf("outside the wiki: %q, no error", d)
	}
	plaintest.FailingGit(t, "status")
	if d, err := cn.UncommittedDiff(ctx, path); err == nil {
		t.Errorf("status failed: %q, no error", d)
	}
}

// Whether a page's file is uncommitted, and else when it was committed
// last under its name; where git fails (its status, its log), ok false,
// so that the answer is not kept as the page's.
func TestPageChangeOfAPage(t *testing.T) {
	storetest.OnDiskOnly(t, "a page's text on disk git hasn't committed, and git's status and log failing; SQLite's case: TestOnSQLiteUncommittedDiffAndPageChangeFailClosed")
	cn := importOpContent(t)
	path := filepath.Join(cn.Cfg.Data, "main/a.md")
	versionsTestWrite(t, cn, "main/a.md", "# A\n", "")
	if dirty, at, ok := cn.PageChange("main/a.md", path); !dirty || !at.IsZero() || !ok {
		t.Errorf("never committed: %v %v %v", dirty, at, ok)
	}
	versionsTestWrite(t, cn, "main/a.md", "# A\n", "Create a")
	if dirty, at, ok := cn.PageChange("main/a.md", path); dirty || at.IsZero() || !ok {
		t.Errorf("committed: %v %v %v", dirty, at, ok)
	}
	if dirty, at, ok := cn.PageChange("main/b.md", filepath.Join(cn.Cfg.Data, "main/b.md")); dirty || !at.IsZero() || !ok {
		t.Errorf("no such file: %v %v %v", dirty, at, ok)
	}
	versionsTestWrite(t, cn, "main/a.md", "# A\nmore\n", "")
	if dirty, _, ok := cn.PageChange("main/a.md", path); !dirty || !ok {
		t.Errorf("changed: %v %v", dirty, ok)
	}
	versionsTestWrite(t, cn, "main/a.md", "# A\n", "")
	real := os.Getenv("PATH")
	for _, sub := range []string{"status", "log"} {
		plaintest.FailingGit(t, sub)
		if _, _, ok := cn.PageChange("main/a.md", path); ok {
			t.Errorf("%s failing: ok", sub)
		}
		t.Setenv("PATH", real)
	}
}
