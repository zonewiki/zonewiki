package spaces

// A space's folder checks answered by the store on git as on SQLite, where no
// folder is on disk.

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
)

// foldersOnStores: run on a wiki kept in git's store and, under the tag
// sqlitestore, in the SQLite store (spacesOnSQLite), alice a user owning
// the space shed alone, a page of shed's there.
func foldersOnStores(t *testing.T, run func(t *testing.T, wk *spacesTestWiki)) {
	for _, name := range []string{"git", "sqlite"} {
		t.Run(name, func(t *testing.T) {
			var wk *spacesTestWiki
			if name == "sqlite" {
				wk = spacesOnSQLite(t)
			} else {
				wk = testSpaces(t, nil)
			}
			wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
			spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
			wk.PageStore() // opened before the first landing, after the stores are read again
			text := "# Plan\n"
			spacesSQLiteLand(t, wk, "alice", layouttest.Space("shed", "plan.md"), &text)
			run(t, wk)
		})
	}
}

// An empty folder a disk keeps at a space's place takes the name, and is
// no folder to make the space on with --existing-folder: no store keeps it
// (a repository per space), so none can say what it holds.
func TestAnEmptySpaceFolderTakesTheNameAndIsNoneToTake(t *testing.T) {
	spacesOnDiskOnly(t, "an empty folder, which only a disk keeps")
	wk := testSpaces(t, nil)
	wk.PageStore()
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}}
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "barn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !wk.SpaceNameTaken("barn") || wk.FolderFreeToTake("barn") {
		t.Errorf("an empty folder: taken %v, free to take %v; want taken alone", wk.SpaceNameTaken("barn"), wk.FolderFreeToTake("barn"))
	}
	for _, existing := range []bool{true, false} {
		if _, err := wk.MakeSpaceOnHost("barn", entries(t, wk, "alice:owns"), existing); err == nil {
			t.Errorf("barn made over the empty folder (--existing-folder %v)", existing)
		}
	}
}

// A folder spelt with the dotted capital I (lİft/, on disk), which
// strings.ToLower makes lift but EqualFold doesn't, doesn't take the name
// lift (B6.8f): a space made on it, with or without --existing-folder on
// an empty lift/, never reads its pages, which stay no one's.
func TestASpaceMadeOnANameReadsNoPageOfALookAlikeFolder(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "new", true: "existing-folder"}[existing], func(t *testing.T) {
			foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
				if existing {
					if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "lift"), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				spacesOnDiskOnly(t, "a folder no space names holding a page, which no store but a disk keeps")
				spacesByHand(t, wk, layouttest.Space("lİft", "p.md"), "# Stranger\n")
				if _, err := wk.MakeSpaceOnHost("lift", entries(t, wk, "alice:owns"), existing); err == nil {
					if p := wk.PlaceOf(layouttest.Space("lİft", "p")); p == access.SpacePlace("lift") || wk.CanSee(access.AsUser("alice"), layouttest.Space("lİft", "p")) {
						t.Errorf("space lift (existing folder %v) made over spaces/lİft/'s page: %+v", existing, p)
					}
				}
			})
		})
	}
}

// The pages the wiki's guide pulls in are counted by the store: a page
// there is, one not there isn't, nor the guide itself.
func TestTheGuidesPulledPagesAreCountedOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		notes, guide := "# Notes\n", "# Guide\n@notes.md\n@gone.md\n"
		spacesSQLiteLand(t, wk, "alice", "main/notes.md", &notes)
		spacesSQLiteLand(t, wk, "alice", "main/wiki-guide.md", &guide)
		if n := wk.guidePulledPages(); n != 1 {
			t.Errorf("pulled pages there: %d, want 1", n)
		}
	})
}
