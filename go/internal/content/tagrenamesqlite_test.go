package content

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared/sharedtest"
)

// On SQLite a tag's rename changes the pages naming it that the asker may
// change, and no other: bob's own and those of the spaces he writes in
// (main, garden), not one he only reads (attic), nor one he doesn't see
// (vault, alice's own), which is not named to him.
func TestOnSQLiteATagsRenameChangesWhatTheAskerMayChange(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "attic", "members = alice:owns, bob:reads\n")
	accesstest.WriteSpace(t, cn.Access, "vault", "members = alice:owns\n")
	const old = "# P\n\n[[tasks: tag=old]]\n"
	changed := []string{"garden/p", "main/p", "~/bob/home/p"}
	kept := []string{"attic/p", "vault/p", "~/alice/home/p"}
	for _, slug := range slices.Concat(changed, kept) {
		accesstest.LandEdit(t, cn.Access, "", slug+".md", old, false)
	}
	done, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("bob"), "old", "new", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(slices.Values(done.Pages)); !slices.Equal(got, changed) {
		t.Errorf("the rename says %q changed, want %q", got, changed)
	}
	for _, slug := range changed {
		if got := accesstest.PageIfThere(t, cn.Access, slug); got != strings.Replace(old, "old", "new", 1) {
			t.Errorf("%s: %q, want the tag renamed", slug, got)
		}
	}
	for _, slug := range kept {
		if got := accesstest.PageIfThere(t, cn.Access, slug); got != old {
			t.Errorf("%s: %q, want it as it was", slug, got)
		}
	}
}
