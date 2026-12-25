package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// An import goes into a new folder only: one holding a page is there.
// The folder's name is judged without a file (PageNamed), so the check is
// reached on SQLite too, where no page has a file on disk.
func TestAnImportIntoAFolderHoldingAPageIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Pages) {
		alice := access.AsUser("alice")
		accesstest.ByHand(t, cn.Access, "main/vault/deep/a.md", storeText("# A\n"))
		if _, err := cn.checkImportFolder(alice, "main/vault"); !foldersRefused(err, refusal.RefusedExists) {
			t.Errorf("into a folder of pages: %v, want refused as there", err)
		}
		if _, err := cn.checkImportFolder(alice, "main/fresh"); err != nil {
			t.Errorf("into a new folder: %v", err)
		}
	})
}

// A user's notes are listed from the store: a note at the top of their
// private folder, titled by its heading, and not a page there that is no
// note nor a note in a folder below.
func TestTheNotesAreListedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Pages) {
		own := layouttest.Own("alice")
		accesstest.ByHand(t, cn.Access, own+"/2026-12-01_10-00-00_idea.md", storeText("# Seed list\n"))
		accesstest.ByHand(t, cn.Access, own+"/diary.md", storeText("# Diary\n"))
		accesstest.ByHand(t, cn.Access, own+"/old/2026-11-01_10-00-00_gone.md", storeText("# Gone\n"))
		storetest.StartStores(t, cn.Store, cn.Settings()) // the store the notes by hand made
		got := cn.ListQuicknote(&shared.Req{User: access.AsUser("alice")})
		if len(got) != 1 || got[0].Slug != own+"/2026-12-01_10-00-00_idea" || got[0].Title != "Seed list" {
			t.Errorf("alice's notes: %+v, want the one at her folder's top", got)
		}
	})
}
