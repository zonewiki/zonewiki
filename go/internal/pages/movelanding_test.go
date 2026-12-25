package pages

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// A page made by hand where a page moves to, after the move's checks, is
// not written over: the move is refused, both pages as they were.
func TestAMovesDestinationMadeMeanwhileIsNotOverwritten(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, "main/x.md", []byte("# X\n"))
	err := moveLandingPage(ph, cn, "main/x", "main/y", func() { accesstest.PutFile(t, cn.Access, "main/y.md", []byte("by hand\n")) })
	if err == nil || moveLandingFile(cn, "main/y.md") != "by hand\n" || moveLandingFile(cn, "main/x.md") != "# X\n" {
		t.Errorf("moved onto a page made meanwhile: %v; y %q, x %q", err, moveLandingFile(cn, "main/y.md"), moveLandingFile(cn, "main/x.md"))
	}
}

// A file that comes where a copy goes after the move planned it stops
// the move, nothing moved, that file as it came: the page would show it
// in place of its own.
func TestAFileThatComesWhereACopyGoesAfterThePlanStopsTheMove(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, "main/x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	movesHistoryOn(t, cn)
	err := moveLandingPage(ph, cn, "main/x", layouttest.Space("dev", "x2"), func() {
		accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("bob's"))
	})
	if err == nil || moveLandingFile(cn, layouttest.Uploads(layouttest.Space("dev"), "a.png")) != "bob's" || moveLandingFile(cn, "main/x.md") == "" || moveLandingFile(cn, layouttest.Space("dev", "x2.md")) != "" {
		t.Errorf("moved past a file that came where its copy goes: %v; the file %q", err, moveLandingFile(cn, layouttest.Uploads(layouttest.Space("dev"), "a.png")))
	}
}

// An upload a moved page takes along that can't be opened when it is
// copied is no "nothing to copy": the move is refused, nothing moved.
func TestAnUploadThatCantBeOpenedStopsTheMove(t *testing.T) {
	storeOnDiskOnly(t, "an upload its mode makes unreadable")
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	accesstest.PutFile(t, cn.Access, "main/x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	movesHistoryOn(t, cn)
	src := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main), "a.png")
	t.Cleanup(func() { _ = os.Chmod(src, 0o644) })
	may := false
	err := moveLandingPage(ph, cn, "main/x", layouttest.Space("dev", "x2"), func() { may = true; _ = os.Chmod(src, 0) })
	if err == nil || moveLandingFile(cn, "main/x.md") == "" || moveLandingFile(cn, layouttest.Space("dev", "x2.md")) != "" {
		t.Errorf("moved with an upload it couldn't copy: %v", err)
	}
	if !may || err != nil && err.Error() != moveNotWritten(map[string]string{"main/x": layouttest.Space("dev", "x2")}).Error() {
		t.Errorf("refused before the copy was opened (may be made: %v): %v", may, err)
	}
	if _, serr := os.Lstat(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), "a.png"))); serr == nil {
		t.Error("a copy is left")
	}
}

// A folder's move where one page goes where another of the move is (a
// chain: a/b/b/x to a/b/x, a/b/x to a/x) is refused whole as a page
// there already, every page as it was: never one written over by the
// other.
func TestAFolderMoveOntoItsOwnPageIsRefusedWhole(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, "main/a/b/x.md", []byte("# X\n"))
	accesstest.PutFile(t, cn.Access, "main/a/b/b/x.md", []byte("# BX\n"))
	accesstest.Mirror(t, cn.Access, "main/a/b/x.md", "main/a/b/b/x.md")
	_, _, err := cn.moveFolder(ph, access.AsUser("alice"), "main/a/b", "main/a", "Move", "", nil, nil)
	if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedExists {
		t.Errorf("a chain: %v", err)
	}
	if moveLandingFile(cn, "main/a/b/x.md") != "# X\n" || moveLandingFile(cn, "main/a/b/b/x.md") != "# BX\n" || moveLandingFile(cn, "main/a/x.md") != "" {
		t.Errorf("after a refused chain: a/b/x %q, a/b/b/x %q", moveLandingFile(cn, "main/a/b/x.md"), moveLandingFile(cn, "main/a/b/b/x.md"))
	}
}

// The copies a move makes ask for room as every add does: a wiki that
// has no room for them refuses the move, nothing moved.
func TestAMovesCopiesAskForRoom(t *testing.T) {
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.PutFile(t, cn.Access, layouttest.Uploads(layouttest.Main, "big.bin"), make([]byte, 4096))
	accesstest.PutFile(t, cn.Access, "main/x.md", []byte("# X\n\n[b](/_assets/big.bin)\n"))
	movesCommitAll(t, cn, "alice", "Big")
	accesstest.ForgetUsage(t, cn.Access)
	s := *cn.Settings()
	s.StorageMax = accesstest.UsedBytes(t, cn.Access, true) + 100
	cn.Current.Store(&s)
	err := moveLandingPage(ph, cn, "main/x", layouttest.Space("dev", "x2"), func() {})
	if !storetest.RefusedWith(err, refusal.RefusedFull) || moveLandingFile(cn, "main/x.md") == "" || moveLandingFile(cn, layouttest.Uploads(layouttest.Space("dev"), "big.bin")) != "" {
		t.Errorf("copies past the room: %v", err)
	}
}

// A folder's move onto a page there already that links to a moved page
// is refused, both pages as they were: the destination is expected
// absent.
func TestAMoveOntoALinkingPageLosesNothing(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"# X\n", "# X\n\n[[a/y]]\n"} {
		cn := moveWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		accesstest.PutFile(t, cn.Access, "main/a/x.md", []byte(text))
		accesstest.PutFile(t, cn.Access, "main/a/y.md", []byte("# Y\n"))
		accesstest.PutFile(t, cn.Access, "main/b/x.md", []byte("# BX\n\nsee [[a/x]]\n"))
		accesstest.Mirror(t, cn.Access, "main/a/x.md", "main/a/y.md", "main/b/x.md")
		_, _, err := cn.moveFolder(ph, access.AsUser("alice"), "main/a", "main/b", "Move", "", nil, nil)
		if err == nil || moveLandingFile(cn, "main/b/x.md") != "# BX\n\nsee [[a/x]]\n" || moveLandingFile(cn, "main/a/x.md") != text {
			t.Errorf("%q: %v; b/x %q a/x %q", text, err, moveLandingFile(cn, "main/b/x.md"), moveLandingFile(cn, "main/a/x.md"))
		}
	}
}

// A hand edit of a linking page in another place (alice's personal
// space), made after the move read it, is not written over: that place's
// landing is refused by its Expect, the move made and committed in the
// mover's place. The mover is told "in part" (links left) only where
// they see the place: alice is, bob, who doesn't see it, is told nothing.
func TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept(t *testing.T) {
	t.Parallel()
	aHandEditInAnotherPlaceAfterTheMovesReadIsKept(t)
}

// TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept on SQLite.
func TestOnSQLiteAHandEditInAnotherPlaceAfterTheMovesReadIsKept(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept")
	aHandEditInAnotherPlaceAfterTheMovesReadIsKept(t)
}

// aHandEditInAnotherPlaceAfterTheMovesReadIsKept: TestAHandEditInAnotherPlaceAfterTheMovesReadIsKept, on the store in use.
func aHandEditInAnotherPlaceAfterTheMovesReadIsKept(t *testing.T) {
	for _, mover := range []string{"alice", "bob"} {
		cn, files := gitMoveWiki(t, "~alice")
		ph := sharedtest.HoldPages(t, cn)
		const hand = "by hand [[x]]\n"
		err := moveLandingPageAs(ph, cn, mover, "main/x", "main/x2", func() {
			accesstest.ByHandAt(t, cn.Access, files["~alice"], hand)
		})
		if got := accesstest.File(t, cn.Access, files["~alice"]); got != hand {
			t.Errorf("%s's move wrote over the hand edit: %q", mover, got)
		}
		l := (*LinksLeft)(nil)
		if told := errors.As(err, &l); told != (mover == "alice") || err != nil && !told {
			t.Errorf("%s is told: %v", mover, err)
		}
		if e := movesLast(t, cn, "main/x2.md"); e.Author != mover || !strings.HasPrefix(e.Msg, "Move") || string(e.Sha.ID) != accesstest.Head(t, cn.Access) {
			t.Errorf("%s's move isn't the last version: %s %q", mover, e.Author, e.Msg)
		}
		if !storetest.KeptWhole() {
			if got := gitOf(t, cn, layouttest.Main, "log", "-1", "--format=%an|%s", "--name-only"); !strings.HasPrefix(got, mover+"|Move") || !strings.Contains(got, "x2.md") {
				t.Errorf("%s's move isn't the last commit:\n%s", mover, got)
			}
		}
	}
}

// A failure in another place, after the mover's own landing, is told
// only to a mover who sees that place, as links left: alice, whose
// private space it is, is told; bob, who doesn't see it, is told
// nothing. A task file there that can't be read is left as it is, the
// place's page re-pointed all the same; a commit there that fails is
// said to be uncommitted.
func TestAnotherPlacesFailureIsToldOnlyWhereSeen(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"unread", "uncommitted"} {
		for _, mover := range []string{"alice", "bob"} {
			t.Run(failure+"/"+mover, func(t *testing.T) {
				if failure == "uncommitted" {
					storeOnDiskOnly(t, "a commit failing after its files were written, which only git writes first")
				}
				cn, files := gitMoveWiki(t, "~alice")
				ph := sharedtest.HoldPages(t, cn)
				bad := filepath.Join(cn.TaskFiles.Dir(taskmodel.UserOwner("alice")), "tasks.json")
				if failure == "unread" {
					accesstest.ByHandAt(t, cn.Access, bad, "{not json [[x]]\n")
					storeCommitByStore(t, cn, "alice", "Break", bad)
				} else {
					accesstest.GitRefuses(t, cn.Access, func(l store.Landing) bool { return strings.HasPrefix(string(l.Message), "Re-point") })
				}
				err := moveLandingPageAs(ph, cn, mover, "main/x", "main/x2", func() {})
				l := (*LinksLeft)(nil)
				if told := errors.As(err, &l); told != (mover == "alice") || err != nil && !told {
					t.Errorf("%s, %s: told %v", failure, mover, err)
				} else if told && l.uncommitted != (failure == "uncommitted") {
					t.Errorf("%s, %s: said uncommitted %v", failure, mover, l.uncommitted)
				}
				if got := accesstest.File(t, cn.Access, files["~alice"]); !strings.Contains(got, "[[/main/x2]]") {
					t.Errorf("%s, %s: alice's page isn't re-pointed: %q", failure, mover, got)
				}
				if failure == "unread" && accesstest.File(t, cn.Access, bad) != "{not json [[x]]\n" {
					t.Errorf("%s: the bad file is changed: %q", mover, accesstest.File(t, cn.Access, bad))
				}
			})
		}
	}
}

// A move's landing that failed with nothing moved is told as such even
// where the move named no page (a failed landing of an empty move, as a
// move of pages its store doesn't hold makes on SQLite): no panic on the
// first of no moves.
func TestAMoveNotWrittenOfNoPagesIsToldNotPanicked(t *testing.T) {
	for _, moves := range []map[string]string{nil, {"a": "b/a", "c": "b/c"}} {
		err := moveNotWritten(moves)
		if !pagefiles.WrittenAnyway(err) && (err == nil || !strings.Contains(err.Error(), "nothing was moved")) {
			t.Errorf("%v: %v", moves, err)
		}
		if len(moves) > 0 && !strings.Contains(err.Error(), "“b/a”") {
			t.Errorf("not told by its first page: %v", err)
		}
		if len(moves) == 0 && strings.Contains(err.Error(), "“”") {
			t.Errorf("told by a page of no name: %v", err)
		}
	}
}

// movesCommitAll commits, as user with message, what is in the main
// space's folder and dev's (gitMoveWiki's two repositories), each in its
// own: what a commit of the whole wiki's folder was on one store.
func movesCommitAll(t *testing.T, cn *Pages, user, message string) {
	t.Helper()
	var paths []string
	for _, key := range []string{layouttest.Main, layouttest.Space("dev")} {
		entries, err := os.ReadDir(filepath.Join(cn.Cfg.Data, key))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != ".git" {
				paths = append(paths, filepath.Join(cn.Cfg.Data, key, e.Name()))
			}
		}
	}
	storeCommitByStore(t, cn, user, message, storetest.FilesIn(t, paths...)...)
}
