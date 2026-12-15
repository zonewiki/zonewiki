package content

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// tagRenameUnlistedTexts: every task file's text and the pages a and b,
// as the store has them, by path.
func tagRenameUnlistedTexts(t *testing.T, cn *Content, a, b string) map[string]string {
	t.Helper()
	files, err := cn.TaskFiles.Files(cn.TaskFiles.EveryOwner())
	if err != nil || len(files) == 0 {
		t.Fatalf("task files %d, %v", len(files), err)
	}
	texts := map[string]string{a: storeFile(t, cn, a), b: storeFile(t, cn, b)}
	for _, f := range files {
		texts[f.Path] = storeFile(t, cn, f.Path)
	}
	return texts
}

// A listing of the pages that fails as a whole refuses a tag's rename,
// never read as no page naming the tag: its check plans no rename of the
// tasks alone (the pages keeping the old tag), and the rename writes
// nothing.
func TestATagRenameRefusesPagesItCantList(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "the wiki's folder its mode makes unlistable")
	cn, a, b := tagUndoLandingWiki(t)
	before := tagRenameUnlistedTexts(t, cn, a, b)
	if err := os.Chmod(cn.Cfg.Data, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cn.Cfg.Data, 0o755) })
	alice := access.AsUser("alice")
	if plan, err := cn.CheckTagRename(alice, "old", "new", false); err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("the check: %v, %+v", err, plan)
	}
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.RenameTagOp(ph, alice, "old", "new", false, "")
	if err := os.Chmod(cn.Cfg.Data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("the rename: %v", err)
	}
	for path, text := range tagRenameUnlistedTexts(t, cn, a, b) {
		if text != before[path] {
			t.Errorf("%s changed: %q, was %q", path, text, before[path])
		}
	}
}
