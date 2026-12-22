package spaces

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// A group's home is made at the first visit of a member who writes: the
// space's home text, committed; a home there is left as it is, and one who
// only reads makes nothing.
func TestMakeGroupHomeOp(t *testing.T) {
	wk := spacesGitOpsWiki(t)
	ph := sharedtest.HoldPages(t, wk)
	spacesWriteSpace(t, wk, "shed", "members = alice:owns, frank:reads\n")
	home := filepath.Join(wk.Cfg.Data, layouttest.Space("shed", "index.md"))

	if err := wk.Spaces.MakeGroupHomeOp(ph, access.AsUser("frank"), "shed"); err == nil || spacesExists(t, wk, home) {
		t.Fatalf("a reader made the home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(ph, access.AsUser("bob"), "shed"); err == nil || spacesExists(t, wk, home) {
		t.Fatalf("one not in the space made the home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(ph, access.AsUser("alice"), "nowhere"); err == nil || spacesExists(t, wk, filepath.Join(wk.Cfg.Data, layouttest.Space("nowhere", "index.md"))) {
		t.Fatalf("a space that isn't got a home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(ph, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, home); got != wk.Spaces.SpaceHomeText("shed") {
		t.Errorf("the home holds %q", got)
	}
	for _, f := range spacesMust(wk.Shared.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})) {
		if strings.HasPrefix(f.Rel, "shed/") {
			t.Errorf("%s was left uncommitted", f.Rel)
		}
	}

	spacesPathByHand(t, wk, home, "# Ours\n", 0o666)
	if err := wk.Spaces.MakeGroupHomeOp(ph, access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, home); got != "# Ours\n" {
		t.Errorf("a home there was written over: %q", got)
	}
}
