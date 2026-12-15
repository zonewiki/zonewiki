package content

// The folder and task-file checks answered by the store (B6.8c2): an
// import never goes into a folder holding pages, a task's files never
// over what is in their way, and a task's id whose files lie in another
// space is seen, on git as on SQLite, where no folder is on disk.

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// foldersOnStores: run on a content kept in git's store and, under the
// tag sqlitestore, in the SQLite store (store.OpenStore with
// writersSQLiteOpen, put back after),
// alice its user. Not parallel: OpenStore is the process's.
func foldersOnStores(t *testing.T, run func(t *testing.T, cn *Content)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			if name == "sqlite" {
				if writersSQLiteOpen == nil {
					t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
				}
				before := store.OpenStore
				store.OpenStore = &store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)}
				t.Cleanup(func() { store.OpenStore = before })
			}
			cn := testContent(t, map[string]string{"index": "# Home\n"})
			withUsers(t, cn, "alice")
			cn.PageStore() // opened before the first look
			run(t, cn)
		})
	}
}

// foldersRefused: err is a refusal of the kind k.
func foldersRefused(err error, k refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == k
}

const foldersTaskID = "3f2b8c1e-6d4a-4b7e-9c2f-1a5e8d7b6c40"

// An import goes into a new folder only: one holding a page is there.
// The folder's name is judged without a file (PageNamed), so the check is
// reached on SQLite too, where no page has a file on disk.
func TestAnImportIntoAFolderHoldingAPageIsRefusedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		alice := access.AsUser("alice")
		storeByHand(t, cn, "vault/deep/a.md", storeText("# A\n"))
		if _, err := cn.CheckImportFolder(alice, "vault"); !foldersRefused(err, refusal.RefusedExists) {
			t.Errorf("into a folder of pages: %v, want refused as there", err)
		}
		if _, err := cn.CheckImportFolder(alice, "fresh"); err != nil {
			t.Errorf("into a new folder: %v", err)
		}
	})
}

// A user's notes are listed from the store: a note at the top of their
// private folder, titled by its heading, and not a page there that is no
// note nor a note in a folder below.
func TestTheNotesAreListedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Content) {
		own := place.UserFolder("alice")
		storeByHand(t, cn, own+"/2026-12-01_10-00-00_idea.md", storeText("# Seed list\n"))
		storeByHand(t, cn, own+"/diary.md", storeText("# Diary\n"))
		storeByHand(t, cn, own+"/old/2026-11-01_10-00-00_gone.md", storeText("# Gone\n"))
		got := cn.ListQuicknote(&shared.Req{User: access.AsUser("alice")})
		if len(got) != 1 || got[0].Slug != own+"/2026-12-01_10-00-00_idea" || got[0].Title != "Seed list" {
			t.Errorf("alice's notes: %+v, want the one at her folder's top", got)
		}
	})
}
