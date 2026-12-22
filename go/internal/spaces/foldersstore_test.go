package spaces

// A space's folder checks answered by the store (B6.8c2): Make private
// and a move into another place's folder never go into a folder holding
// pages, on git as on SQLite, where no folder is on disk.

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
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

// A folder of the space's name in alice's Private holding a page (what
// Remove leaves of a private space of hers) is in the way of making the
// space private; an empty name isn't.
func TestMakePrivateIsRefusedAFolderOfPagesInPrivateOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		alice := access.AsUser("alice")
		sp, p := privateChecksSpace(t, wk, "shed")
		if err := wk.folderInTheWay(alice, sp, p); err != nil {
			t.Fatalf("no folder in Private yet: %v", err)
		}
		spacesWriteSpace(t, wk, "~alice/shed", "title = Mine\n")
		wk.PageStore() // the pages opened, as a request before opens them
		text := "# Mine\n"
		spacesSQLiteLand(t, wk, "alice", layouttest.Private("alice", "shed", "mine.md"), &text)
		privateFileGone(t, wk, "shed")
		if err := wk.folderInTheWay(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("a folder of pages in Private: %v, want refused as there", err)
		}
		if again, _, _, err := wk.makePrivateAgain(alice, sp, p); again || err != nil {
			t.Errorf("the space still holds its page: again %v, %v", again, err)
		}
	})
}

// A folder of uploads alone is in the way under SpaceStores, whose spaces
// move whole; under OneStore it isn't (the uploads Share… left there), but
// one page more is.
func TestAFolderOfUploadsAloneIsInTheWayByLayout(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		alice := access.AsUser("alice")
		sp, p := privateChecksSpace(t, wk, "shed")
		text := "x"
		spacesWriteSpace(t, wk, "~alice/shed", "title = Mine\n") // its store made, where the upload lands
		wk.PageStore()
		spacesSQLiteLand(t, wk, "alice", layouttest.Private("alice", "shed", "_assets/x.png"), &text)
		privateFileGone(t, wk, "shed")
		if err := wk.folderInTheWay(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("under SpaceStores: %v, want refused as there", err)
		}
		wk.SplitStores(place.OneStore, []storage.StoreKey{""})
		wk.PageStore()
		folder, _ := place.OneStore.PrivateSpaceFolder("alice", "shed")
		spacesByHand(t, wk, folder+"/_assets/x.png", text)
		if err := wk.folderInTheWay(alice, sp, p); err != nil {
			t.Errorf("under OneStore: %v, want let by", err)
		}
		if held, _, err := wk.FolderUse(folder); !held || err != nil {
			t.Errorf("the uploads aren't seen there: %v, %v", held, err)
		}
		spacesByHand(t, wk, folder+"/x.md", text)
		if err := wk.folderInTheWay(alice, sp, p); !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("under OneStore, with a page: %v, want refused as there", err)
		}
	})
}

// A place's folder never moves into a folder holding a page, here one of
// alice's private space barn. The folder's name is judged without a file
// (PageNamed), so the check is reached on SQLite too, where no page has a
// file on disk.
func TestAMoveIntoAPlacesFolderIsRefusedAFolderOfPagesOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, wk *spacesTestWiki) {
		spacesWriteSpace(t, wk, "~alice/barn", "title = Barn\n")
		wk.PageStore() // the pages opened, as a request before opens them
		text := "# Old\n"
		spacesSQLiteLand(t, wk, "alice", layouttest.Private("alice", "barn", "old/x.md"), &text)
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.moveFolderInto(ph, access.AsUser("alice"), layouttest.Space("shed"), layouttest.Private("alice", "barn", "old"), []string{layouttest.Space("shed", "plan.md")}, nil, "Move", "Out", "Left", "moving")
		})
		if !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Errorf("into a folder of pages: %v, want refused as there", err)
		}
		if !spacesThere(t, wk, layouttest.Space("shed", "plan.md")) {
			t.Error("a page moved")
		}
	})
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
