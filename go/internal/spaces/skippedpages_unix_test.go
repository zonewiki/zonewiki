//go:build unix

package spaces

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// spacesS3Skips: the two entries a page listing skips in a folder, each
// planting one at rel (a page's path) in wk: a pipe where the page's
// file would be (no file; as root too), and a folder holding the page
// that can't be listed (where modes hold, modetest.FolderModeHolds).
var spacesS3Skips = map[string]func(t *testing.T, wk *spacesTestWiki, rel string){
	"pipe": func(t *testing.T, wk *spacesTestWiki, rel string) {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(p, 0o644); err != nil {
			t.Fatal(err)
		}
	},
	"locked folder": func(t *testing.T, wk *spacesTestWiki, rel string) {
		if !modetest.FolderModeHolds(t) {
			t.Skip("this process lists a folder past its mode")
		}
		spacesPutFile(t, wk, rel, []byte("# Locked\n"))
		spacesS3Lock(t, wk, path.Dir(rel))
	},
}

// spacesS3Lock makes the folder rel unreadable until the test ends.
func spacesS3Lock(t *testing.T, wk *spacesTestWiki, rel string) {
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// spacesS3Each runs test once for each kind of skipped entry.
func spacesS3Each(t *testing.T, test func(t *testing.T, skip func(t *testing.T, wk *spacesTestWiki, rel string))) {
	for kind, skip := range spacesS3Skips {
		t.Run(kind, func(t *testing.T) { test(t, skip) })
	}
}

// spacesS3Refused: err is a refusal or error, not the question asked
// before a yes, which would go ahead past the entry skipped.
func spacesS3Refused(t *testing.T, what string, err error) {
	t.Helper()
	var ask *shared.AskError
	if err == nil || errors.As(err, &ask) {
		t.Errorf("%s: went ahead past a page it couldn't list: %v", what, err)
	}
}

// spacesS3Still: the page rel is still there.
func spacesS3Still(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); err != nil {
		t.Errorf("%s: %v", rel, err)
	}
}

// Share… of a private space whose listing skipped an entry moves none of
// its pages, and asks nothing (folderMoves): it is refused as content
// refuses a folder's move past what it couldn't read
// (MsgFolderMoveUnread), naming no entry.
func TestShareStopsWhereAPageCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesSpacesWiki(t)
		alice := access.AsUser("alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal"); err != nil {
				t.Fatal(err)
			}
		})
		spacesPutFile(t, wk, layouttest.Private("alice", "journal", "day.md"), []byte("# Day\n"))
		skip(t, wk, layouttest.Private("alice", "journal", "deep/odd.md"))
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.SharePrivateOp(ph, alice, "journal", "journal", "", nil, "")
		})
		spacesS3Refused(t, "Share…", err)
		want := pages.MsgFolderMoveUnread.With(layouttest.Private("alice", "journal")).String()
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedInvalid || err.Error() != want {
			t.Errorf("Share…: told %v, not the refusal %q", err, want)
		}
		spacesS3Still(t, wk, layouttest.Private("alice", "journal", "day.md"))
	})
}

// Make private of a space holding pages and an entry its listing skipped
// asks nothing (privateMoveYes).
func TestMakePrivateStopsWhereAPageCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := makePrivateWiki(t)
		skip(t, wk, layouttest.Space("shed", "deep/odd.md"))
		alice := access.AsUser("alice")
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesS3Refused(t, "Make private", wk.MakePrivateOp(ph, alice, "shed", ""))
		})
		if wk.MakePrivateYes(alice, "shed") != "" {
			t.Error("Make private has a yes")
		}
		spacesS3Still(t, wk, layouttest.Space("shed", "beds.md"))
	})
}

// Make private again is no finish where the space's listing skipped an
// entry: a page may be left there (makePrivateAgain).
func TestMakePrivateAgainStopsWhereThePagesLeftCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesSpacesWiki(t)
		spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
		skip(t, wk, layouttest.Space("shed", "deep/odd.md"))
		spacesPutFile(t, wk, layouttest.Private("alice", "shed", "beds.md"), []byte("# Beds\n"))
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesS3Refused(t, "Make private again", wk.MakePrivateOp(ph, access.AsUser("alice"), "shed", ""))
		})
	})
}

// Make private where a folder of the space's name in Private holds no
// page the listing could read, but an entry it skipped, finds it in the
// way, not empty (folderInTheWay).
func TestMakePrivateFindsAFolderInTheWayWhereItCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := makePrivateWiki(t)
		skip(t, wk, layouttest.Private("alice", "shed", "deep/odd.md"))
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			spacesS3Refused(t, "Make private", wk.MakePrivateOp(ph, access.AsUser("alice"), "shed", ""))
		})
		spacesS3Still(t, wk, layouttest.Space("shed", "beds.md"))
	})
}

// An end that moves the pages into another space, where the listing
// skipped an entry, moves none and doesn't end it (the end's moves): with
// a page beside it, and where it is the space's only page, so no move
// would be tried at all.
func TestAnEndStopsWhereAPageCantBeListed(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	spacesS3Each(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		for _, alone := range []bool{false, true} {
			wk := spacesOpsWiki(t)
			spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
			if alone {
				if err := os.Remove(filepath.Join(wk.Cfg.Data, "garden", "beds.md")); err != nil {
					t.Fatal(err)
				}
			}
			skip(t, wk, layouttest.Space("garden", "deep/odd.md"))
			_, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, "shed", "beds")
			spacesS3Refused(t, "End", err)
			if sp, _ := wk.Space("garden"); sp.Ended {
				t.Errorf("alone %v: the garden ended", alone)
			}
		}
	})
}

// An end that moves the pages into a folder that can't be looked at
// (its space's folder, or a folder on its way, can't be listed) takes it
// for none in the way no more: it moves nothing and doesn't end
// (moveFolderInto), and its answer doesn't name the wiki's folder on the
// host (as a failed mkdir's would).
func TestAnEndDoesntMoveIntoAFolderItCantLookAt(t *testing.T) {
	spacesOnDiskOnly(t, "entries a listing of a disk skips (a socket, a pipe, a folder that can't be listed)")
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	for locked, folder := range map[string]string{layouttest.Space("shed"): "beds", layouttest.Space("shed", "deep"): "deep/beds"} {
		wk := spacesOpsWiki(t)
		spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
		spacesPutFile(t, wk, layouttest.Space("shed", "tools.md"), []byte("# Tools\n"))
		spacesPutFile(t, wk, layouttest.Space("shed", "deep/x.md"), []byte("# X\n"))
		spacesS3Lock(t, wk, locked)
		_, err := spacesEndIt(t, wk, access.AsUser("alice"), "garden", SpacePagesMove, "shed", folder)
		spacesS3Refused(t, "End", err)
		if err != nil && strings.Contains(err.Error(), wk.Cfg.Data) {
			t.Errorf("%s: the answer names the wiki's folder: %v", folder, err)
		}
		spacesS3Still(t, wk, layouttest.Space("garden", "beds.md"))
		if sp, _ := wk.Space("garden"); sp.Ended {
			t.Errorf("%s: the garden ended", folder)
		}
	}
}
