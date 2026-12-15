package wiki

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"

	"zonewiki/internal/pagefiles"
)

// A group's home is made at the first visit of a member who writes: the
// space's home text, committed; a home there is left as it is, and one who
// only reads makes nothing.
func TestMakeGroupHomeOp(t *testing.T) {
	wk := gitOpsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns, frank:reads\n")
	home := filepath.Join(wk.Cfg.Data, "spaces/shed/index.md")

	if err := wk.Spaces.MakeGroupHomeOp(access.AsUser("frank"), "shed"); err == nil || pagefiles.Exists(home) {
		t.Fatalf("a reader made the home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(access.AsUser("bob"), "shed"); err == nil || pagefiles.Exists(home) {
		t.Fatalf("one not in the space made the home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(access.AsUser("alice"), "nowhere"); err == nil || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces/nowhere/index.md")) {
		t.Fatalf("a space that isn't got a home: %v", err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, home); got != wk.Spaces.SpaceHomeText("shed") {
		t.Errorf("the home holds %q", got)
	}
	for _, f := range must(wk.Shared.UncommittedFiles()) {
		if strings.HasPrefix(f.Filepath, "spaces/shed/") {
			t.Errorf("%s was left uncommitted", f.Filepath)
		}
	}

	if err := pagefiles.WriteText(home, "# Ours\n", false); err != nil {
		t.Fatal(err)
	}
	if err := wk.Spaces.MakeGroupHomeOp(access.AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, home); got != "# Ours\n" {
		t.Errorf("a home there was written over: %q", got)
	}
}
