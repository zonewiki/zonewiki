//go:build unix

package spaces

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// privateChecksSkips: spacesS3Skips' kinds of entry a page listing
// skips, but a socket in place of the pipe: no file either, and one that
// a read which got past the listing can't hang on (open fails at once),
// so a check taken away fails its test, not the run's timeout.
var privateChecksSkips = map[string]func(t *testing.T, wk *spacesTestWiki, rel string){
	"socket":        privateChecksSocket,
	"locked folder": spacesS3Skips["locked folder"],
}

// privateChecksSocket plants a socket at rel (a page's path) in wk:
// bound where its name is short enough, then moved there.
func privateChecksSocket(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	short, err := os.MkdirTemp("", "zs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrUnix{Name: filepath.Join(short, "s")}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(short, "s"), p); err != nil {
		t.Fatal(err)
	}
}

// privateChecksEach runs test once for each kind of skipped entry.
func privateChecksEach(t *testing.T, test func(t *testing.T, skip func(t *testing.T, wk *spacesTestWiki, rel string))) {
	for kind, skip := range privateChecksSkips {
		t.Run(kind, func(t *testing.T) { test(t, skip) })
	}
}

// makePrivateAgain's listing of the space's pages (inFrom), alone: where
// it skipped an entry it is an error, never "no pages left", which would
// make a folder of the name in Private the finish of a Make private that
// stopped, pages perhaps left behind. The plan's question takes its yes
// from that listing, so it is the plan's one look at them.
func TestMakePrivateAgainsListingOfTheSpaceRefusesWhatItSkipped(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesSpacesWiki(t)
		spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
		spacesPutFile(t, wk, layouttest.Private("alice", "shed", "beds.md"), []byte("# Beds\n"))
		alice := access.AsUser("alice")
		sp, p := privateChecksSpace(t, wk, "shed")
		if again, _, _, err := wk.makePrivateAgain(alice, sp, p); again || !spacesRefusedWith(err, refusal.RefusedExists) {
			t.Fatalf("a folder with no private space's file, no store's: again %v, %v; want refused", again, err)
		}
		spacesWriteSpace(t, wk, "~alice/shed", "title = The shed\n")
		if again, _, _, err := wk.makePrivateAgain(alice, sp, p); !again || err != nil {
			t.Fatalf("no finish before: %v, %v", again, err)
		}
		skip(t, wk, layouttest.Space("shed", "deep/odd.md"))
		if again, _, _, err := wk.makePrivateAgain(alice, sp, p); again || err == nil {
			t.Errorf("past the entry skipped: again %v, %v", again, err)
		}
	})
}

// makePrivateAgain's listing of the folder of the space's name in
// Private (inTo), alone: where it skipped an entry (a socket named as a
// page), and no page it could read is there, it is an error, never "no
// folder of pages there", which folderInTheWay would let by as empty. A
// folder that can't be listed never gets there: makePrivateAgain looks
// at the folder first (FolderUse) and refuses it.
func TestMakePrivateAgainsListingOfTheFolderInPrivateRefusesWhatItSkipped(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	wk := spacesSpacesWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	sp, p := privateChecksSpace(t, wk, "shed")
	privateChecksSocket(t, wk, layouttest.Private("alice", "shed", "deep/odd.md"))
	if again, _, _, err := wk.makePrivateAgain(access.AsUser("alice"), sp, p); again || err == nil {
		t.Errorf("past the entry skipped: again %v, %v", again, err)
	}
}

// folderInTheWay, alone: a folder of the space's name in Private whose
// listing skipped an entry is in the way, never an empty one.
func TestMakePrivatesFolderInTheWayRefusesWhatItSkipped(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := makePrivateWiki(t)
		sp, p := privateChecksSpace(t, wk, "shed")
		skip(t, wk, layouttest.Private("alice", "shed", "odd.md"))
		if err := wk.folderInTheWay(access.AsUser("alice"), sp, p); err == nil {
			t.Error("a folder whose listing skipped an entry is none in the way")
		}
	})
}

// The move's own listing (moveIntoPrivate's folderMoveYes), alone: an
// entry skipped after the question was asked, in a space that held no
// page then, refuses the move with nothing done: no private space's file,
// the space not ended.
func TestMakePrivatesMoveRefusesWhatItsListingSkipped(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesSpacesWiki(t)
		spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
		alice := access.AsUser("alice")
		mk, err := wk.planMakePrivate(alice, "shed", true)
		if err != nil {
			t.Fatal(err)
		}
		skip(t, wk, layouttest.Space("shed", "deep/odd.md"))
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			err = wk.moveIntoPrivate(ph, alice, mk)
		})
		if err == nil {
			t.Error("moved past the entry skipped")
		}
		if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, privateSpaceFile("alice", "shed"))); err == nil {
			t.Error("the private space's file was written")
		}
		if sp, _ := wk.Space("shed"); sp.Ended {
			t.Error("the shed ended")
		}
	})
}

// privateChecksSpace: the space name and its place, as Make private
// reads them.
func privateChecksSpace(t *testing.T, wk *spacesTestWiki, name string) (people.Space, place.Place) {
	t.Helper()
	sp, ok := wk.Space(name)
	p, mok := managedPlace(name)
	if !ok || !mok {
		t.Fatalf("no space %s", name)
	}
	return sp, p
}

// Only me of a folder of Private whose listing skipped an entry (a socket
// named as a page, a folder below that can't be listed, in any case of
// the folder's name, one sorted before its first page too, where the
// look for folders of the name stops) refuses, nothing written: no page re-pointed, no
// space's file. Skipped, a page there would keep a plain name of alice's
// list that the space then reads as its own (keepPlainListsFind).
func TestOnlyMeRefusesAFolderWhosePagesCantAllBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		for _, at := range []string{"journal/deep", "Journal/deep", "journal/aaa"} {
			folder, _, _ := strings.Cut(at, "/")
			wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", folder, "day"): "# Day\n\n[[tasks: list=todo]]\n"})
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				spacesMustList(ph, t, wk, "alice", "todo", true)
			})
			skip(t, wk, layouttest.Own("alice", at, "odd.md"))
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "")
			})
			if _, refused := refusal.RefusalOf(err); !refused || !strings.Contains(err.Error(), layouttest.Private("alice", "journal")) || strings.Contains(err.Error(), wk.Cfg.Data) {
				t.Errorf("%s: %v", folder, err)
			}
			if text, _ := spacesPageText(t, wk, layouttest.Own("alice", folder, "day")); !strings.Contains(text, "[[tasks: list=todo]]") {
				t.Errorf("%s: the page was re-pointed: %s", folder, text)
			}
			if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
				t.Errorf("%s: the space's file was written", folder)
			}
		}
	})
	// The Private itself, or spaces/~ above it, entered but not listed:
	// what the listing skipped is no folder of another name below it.
	if !modetest.FolderModeHolds(t) {
		return
	}
	for _, top := range []string{layouttest.Own("alice"), "~/alice"} {
		wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
		dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(top))
		if err := os.Chmod(dir, 0o311); err != nil {
			t.Fatal(err)
		}
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "")
		})
		_ = os.Chmod(dir, 0o755)
		if _, refused := refusal.RefusalOf(err); !refused || strings.Contains(err.Error(), wk.Cfg.Data) {
			t.Errorf("%s not listed: %v", top, err)
		}
		if spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
			t.Errorf("%s not listed: the space's file was written", top)
		}
	}
}

// Only me of journal isn't stopped by another folder of alice's Private
// that can't be listed, nor by one below it: journal's pages are all
// listed, so the space is made (privateFolderPages).
func TestOnlyMeIsntStoppedByAnotherFolderOfPrivate(t *testing.T) {
	spacesOnDiskOnly(t, "a folder whose mode keeps it from being read")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	for _, locked := range []string{"aaa", "other", "other/deep"} {
		wk := listNamesWiki(t, map[string]string{layouttest.Own("alice", "journal", "day"): "# Day\n\n[[tasks: list=todo]]\n"})
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesMustList(ph, t, wk, "alice", "todo", true)
		})
		spacesS3Skips["locked folder"](t, wk, layouttest.Own("alice", locked, "odd.md"))
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
				t.Errorf("%s locked: %v", locked, err)
			}
		})
		if !spacesExists(t, wk, wk.StatePath(people.SpaceFilesDir, "~alice", "journal")) {
			t.Errorf("%s locked: no space's file", locked)
		}
	}
}

// Under SpaceStores the listing of ~/alice that skips a folder of another
// of her stores (~/alice/other/deep, ~/alice/home/sub) still lists
// journal's pages whole; one it skips in journal's own folder refuses,
// as does a page it skips in another store (a pipe at ~/alice/home/odd),
// whose place isn't known (privateFolderPages, privateSkipsElsewhere).
// The skip is a folder too deep to open (r7hTooDeep), so the test runs as
// root too, where a folder's mode doesn't stop the listing.
func TestR7hSpacedPrivateFolderPagesSkips(t *testing.T) {
	spacesOnDiskOnly(t, "a folder too deep to be opened")
	for locked, refused := range map[string]bool{"~/alice/other/deep": false, "~/alice/home/sub": false, "~/alice/journal/sub": true} {
		w := spacesSpacedWikiOn(t, map[string]string{"~/alice/journal/day": "# Day\n"}, "main", "~/alice/home", "~/alice/journal", "~/alice/other")
		r7hTooDeep(t, w, locked)
		pages, err := w.privateFolderPages("~/alice/journal")
		if _, isRefusal := refusal.RefusalOf(err); isRefusal != refused {
			t.Errorf("%s skipped: %v, want refused %v", locked, err, refused)
		}
		if !refused && (len(pages) != 1 || pages[0].Slug != "~/alice/journal/day") {
			t.Errorf("%s skipped: %v, want ~/alice/journal/day alone", locked, pages)
		}
	}
	w := spacesSpacedWikiOn(t, map[string]string{"~/alice/journal/day": "# Day\n"}, "main", "~/alice/home", "~/alice/journal")
	spacesS3Skips["pipe"](t, w, "~/alice/home/odd.md")
	if _, err := w.privateFolderPages("~/alice/journal"); !spacesRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("a page skipped in ~/alice/home: %v, want refused", err)
	}
}

// r7hTooDeep plants below the folder rel of wk a chain of folders whose
// last one's path is longer than the system opens (ENAMETOOLONG), made
// one name at a time through os.Root, and checks that the listing of
// ~/alice skips it (storage.Skipped, a folder): a folder no listing can
// go into, as root too.
func r7hTooDeep(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	name := strings.Repeat("d", 200)
	for depth := len(dir); depth <= 4200; depth += len(name) + 1 {
		if err := r.Mkdir(name, 0o777); err != nil {
			t.Fatal(err)
		}
		next, err := r.OpenRoot(name)
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		r = next
	}
	if err := r.WriteFile("odd.md", []byte("# Odd\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	err = wk.PageStore().Names(context.Background(), storage.Under("~/alice"), func(string) bool { return true })
	if sk, ok := storage.SkippedOf(err); !ok || len(sk.Folders) != 1 || !strings.HasPrefix(sk.Folders[0], rel+"/") {
		t.Fatalf("the listing of ~/alice past %s: %v, want its one folder skipped", rel, err)
	}
}
