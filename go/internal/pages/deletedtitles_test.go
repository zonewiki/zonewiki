package pages

import (
	"os"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
)

// A failed read of the deleted pages' last texts is not kept: the titles
// are the slugs' while git fails, and the pages' own once it answers again
// (F4).
func TestDeletedTitlesAreNotKeptFromAFailedRead(t *testing.T) {
	storeOnDiskOnly(t, "git cat-file failing")
	cn := lastCommitsWiki(t)
	path := accesstest.CommitPage(t, cn.Access, "main/notes/plan.md", "alice", "first")
	if err := os.WriteFile(path, []byte("# Fancy Title\n\ntext\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := accesstest.Commit(t, cn.Access, "alice", "titled", path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := accesstest.Commit(t, cn.Access, "alice", "gone", path); err != nil {
		t.Fatal(err)
	}
	t.Run("failing", func(t *testing.T) {
		plaintest.FailingGit(t, "cat-file") // the reads of the last texts (the walk's cat-file --batch, then each one's)
		if got := must(cn.ListDeletedPages(must(cn.EveryPart()), must((&shared.Req{}).ListedStats(cn.Shared)))); len(got) != 1 || got[0].Title != "Plan" {
			t.Fatalf("while the texts can't be read: %+v", got)
		}
	})
	if got := must(cn.ListDeletedPages(must(cn.EveryPart()), must((&shared.Req{}).ListedStats(cn.Shared)))); len(got) != 1 || got[0].Title != "Fancy Title" {
		t.Errorf("once git answers again: %+v", got)
	}
}
