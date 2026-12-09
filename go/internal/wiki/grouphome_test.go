package wiki

import (
	"path/filepath"
	"testing"

	"zonewiki/internal/pagefiles"
)

// A group's home is made at the first visit of a member who writes: the
// space's home text, committed; a home there is left as it is, and one who
// only reads makes nothing.
func TestMakeGroupHomeOp(t *testing.T) {
	wk := gitOpsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns, frank:reads\n")
	home := filepath.Join(wk.Cfg.Data, "spaces/shed/index.md")

	if err := wk.MakeGroupHomeOp(AsUser("frank"), "shed"); err == nil || pagefiles.Exists(home) {
		t.Fatalf("a reader made the home: %v", err)
	}
	if err := wk.MakeGroupHomeOp(AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, home); got != wk.SpaceHomeText("shed") {
		t.Errorf("the home holds %q", got)
	}
	if wk.UncommittedSet()[home] || len(wk.GitUncommittedFiles("spaces/shed")) != 0 {
		t.Error("the home was left uncommitted")
	}

	if err := pagefiles.WriteText(home, "# Ours\n"); err != nil {
		t.Fatal(err)
	}
	if err := wk.MakeGroupHomeOp(AsUser("alice"), "shed"); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, home); got != "# Ours\n" {
		t.Errorf("a home there was written over: %q", got)
	}
}
