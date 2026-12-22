package spaces

// Share… and Make private, on a wiki kept whole in the SQLite store, of a
// space that holds nothing: its move leaves its boundary alone and is made
// under an intent, and its name stays taken; and the way out of a move whose
// landing, and the one before it, a power cut lost.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spaceMoveEmptyWiki: spaceMoveSQLiteWiki with alice's space name, made
// (made) or private, that holds nothing: emptied, or never written to. A
// page of alice's notes links to a page of it, which she watches, and a
// connection of hers is limited to a made one (one limited to the name
// would keep Share… from taking it).
func spaceMoveEmptyWiki(t *testing.T, name string, made, emptied bool) (wk *spacesTestWiki, old, new string) {
	t.Helper()
	wk = spaceMoveSQLiteWiki(t)
	old, new = "~/alice/"+name, name
	file, text := "~alice/"+name, "title = Space\n"
	if made {
		old, new = new, old
		file, text = name, "title = Space\nmembers = alice:owns\n"
	}
	spacesWriteSpace(t, wk, file, text)
	if emptied {
		if err := spaceMoveSQLitePut(t, wk, "alice", old+"/plan.md", "# Plan\n"); err != nil {
			t.Fatal(err)
		}
		spacesSQLiteLand(t, wk, "alice", old+"/plan.md", nil)
	}
	if err := spaceMoveSQLitePut(t, wk, "alice", "~/alice/notes/e.md", "[[/"+old+"/plan]]\n"); err != nil {
		t.Fatal(err)
	}
	wk.ChangeWatches("alice", func(w *shared.Watched) bool { w.Watch[old+"/plan"] = 1; return true })
	if made {
		spaceMoveGuardGrant(t, wk, "limited", false, name)
	}
	return wk, old, new
}

// spaceMoveEmptyMove: Share… or, of a made space, Make private of name by
// alice, asked and said yes to.
func spaceMoveEmptyMove(t *testing.T, wk *spacesTestWiki, name string, made bool) (err error) {
	t.Helper()
	if !made {
		return spaceMoveShare(t, wk, name)
	}
	alice := spaceMoveHeldAsker(wk, "alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.MakePrivateOp(ph, alice, name, wk.MakePrivateYes(alice, name)) })
	return err
}

// spaceMoveEmptyStart: the start of a new process: the pages closed, the
// stores opened and what is open finished.
func spaceMoveEmptyStart(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	wk.ClosePages()
	if _, err := wk.StartStores(wk.Settings()); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(wk.FinishSpaceMove)
}

// spaceMoveEmptyDone: the move of the empty space name is whole: no intent
// open, one boundary, the spaces' files, the link, the watch and the
// connection's limit as after the move of a space with pages.
func spaceMoveEmptyDone(t *testing.T, wk *spacesTestWiki, name, old, new string, made bool) {
	t.Helper()
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left open: %+v, %v", open, err)
	}
	past, err := wk.SpacePast(storage.StoreKey(new))
	if err != nil || len(past.Passed) != 1 || past.Passed[0].SpaceMove != (storage.SpaceMove{Old: storage.StoreKey(old), New: storage.StoreKey(new)}) {
		t.Errorf("the boundaries: %+v, %v; want the move's alone", past, err)
	}
	text, there, err := wk.ReadSpaceFile(name)
	if err != nil || !there || strings.Contains(text, people.EndedPrivate) != made {
		t.Errorf("the made space's file: %q, %v, %v", text, there, err)
	}
	if there, err := wk.SpaceFileThere("~alice/" + name); err != nil || there != made {
		t.Errorf("the private file: %v, %v", there, err)
	}
	if got := spacesTextOf(t, wk, "~/alice/notes/e.md"); got != "[[/"+new+"/plan]]\n" {
		t.Errorf("the link elsewhere: %q", got)
	}
	w := wk.WatchesOf("alice").Watch
	if _, ok := w[new+"/plan"]; !ok {
		t.Errorf("alice's watches: %v", w)
	}
	if _, ok := w[old+"/plan"]; ok {
		t.Errorf("alice's watches keep %s: %v", old, w)
	}
	if grants, err := wk.ReadGrants(); made && (err != nil || len(grants) != 1 || grants[0].Spaces == nil || slices.Contains(*grants[0].Spaces, name)) {
		t.Errorf("the connection limited to %s: %+v, %v", name, grants, err)
	}
}

// The move of a space that holds nothing, never written to or emptied,
// stopped at every stage: no write goes into it meanwhile, a start
// finishes it with all it carries, and a second one changes nothing.
func TestSpaceMoveSQLiteEmptyStopsFinishedByAStart(t *testing.T) {
	stop := errors.New("stopped by the test")
	for _, made := range []bool{false, true} {
		for _, emptied := range []bool{false, true} {
			for _, at := range []string{"intent", "space-folder", store.SpaceStageFiles, store.SpaceStageRenamed, store.SpaceStageOwn, ""} {
				t.Run(fmt.Sprintf("made %v, emptied %v, %s", made, emptied, at), func(t *testing.T) {
					wk, old, new := spaceMoveEmptyWiki(t, "hollow", made, emptied)
					if at != "" {
						spacesSet(t, &spaceMoving, func(stage string) error {
							if stage == at {
								return stop
							}
							return nil
						})
						wk.Content.Steps = func(step store.Step, l store.Landing) error {
							if string(step) == at || at == "intent" && step == store.StepCommit && strings.HasPrefix(l.Message, "Move ") {
								return stop
							}
							return nil
						}
						if err := spaceMoveEmptyMove(t, wk, "hollow", made); err == nil || !strings.Contains(err.Error(), stop.Error()) {
							t.Fatalf("the move: %v, want the stop", err)
						}
						spaceMoving, wk.Content.Steps = nil, nil
						if err := spaceMoveSQLitePut(t, wk, "alice", old+"/late.md", "x"); !errors.Is(err, storage.ErrSpaceMoving) {
							t.Errorf("a write at the old key: %v, want refused", err)
						}
						spaceMoveEmptyStart(t, wk)
					} else if err := spaceMoveEmptyMove(t, wk, "hollow", made); err != nil {
						t.Fatal(err)
					}
					spaceMoveEmptyDone(t, wk, "hollow", old, new, made)
					versions := spaceMoveSQLiteVersions(t, wk)
					spaceMoveEmptyStart(t, wk)
					if n := spaceMoveSQLiteVersions(t, wk); n != versions {
						t.Errorf("a second start made %d versions", n-versions)
					}
				})
			}
		}
	}
}

// The name of a space never written to, made private, its ended file then
// deleted by hand: only its boundary names it, and that takes the name
// from bob, without a word of whose it was. A boundary that can't be read
// takes every name; a name none names is free, also with the pages closed.
func TestSpaceMoveSQLiteBoundaryTakesTheName(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	spacesWriteSpace(t, wk, "hollow", "title = Hollow\nmembers = alice:owns\n")
	if err := spaceMoveEmptyMove(t, wk, "hollow", true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "hollow")); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if wk.FolderLies("hollow") || wk.FolderHasHistory("hollow") {
		t.Fatal("something besides the boundary names hollow")
	}
	spacesWriteSpace(t, wk, "~bob/hollow", "title = Hollow\n")
	bob := spaceMoveHeldAsker(wk, "bob")
	taken := refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, "hollow").Error()
	if _, err := wk.MakeSpaceOp(bob, "hollow", "", nil); err == nil || err.Error() != taken {
		t.Errorf("Make a space by bob: %v, want %q", err, taken)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.SharePrivateOp(ph, bob, "hollow", "", "", nil, ""); err == nil || err.Error() != taken {
			t.Errorf("Share… by bob: %v, want %q", err, taken)
		}
	})
	if wk.ClosePages(); wk.SpaceNameTaken("loft") {
		t.Error("a name no boundary names is taken")
	}
	spaceMoveHeldBreaks(t, wk) // a store whose boundaries can't be read
	if !wk.SpaceNameTaken("loft") {
		t.Error("the boundaries can't be read, and a name is free")
	}
}

// With ZONE_SYNC off a power cut can lose a Share… and the Make private
// after it from the database and keep the second's intent: no start can
// tell whose the pages at the private key are. The log names the way out,
// and walked, it gives alice her space back, whichever stage was kept.
func TestSpaceMoveSQLiteBothLandingsLostHasAWayOut(t *testing.T) {
	for _, stage := range []string{store.SpaceStageStart, store.SpaceStageFiles} {
		t.Run("stage "+stage, func(t *testing.T) {
			wk := spaceMoveSQLiteWiki(t)
			inner := spaceMoveSQLiteInner(t, wk, "~/alice/garden")
			if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "~alice", "garden")); err != nil {
				t.Fatal(err)
			}
			spacesWriteSpace(t, wk, "garden", "title = Garden\nmembers = alice:owns\n")
			if stage == store.SpaceStageFiles {
				spacesWriteSpace(t, wk, "garden", "title = Garden\nended = private\nmembers = alice:owns\n")
				spacesWriteSpace(t, wk, "~alice/garden", "title = Garden\n")
			}
			si, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Old: "garden", New: "~/alice/garden", Direction: store.SpacePrivate,
				File: []byte(`{"name": "garden", "title": "Garden"}`), Stage: store.SpaceStageStart})
			if err == nil && stage != store.SpaceStageStart {
				err = wk.StageSpaceIntent(si.ID, stage)
			}
			if err != nil {
				t.Fatal(err)
			}
			said := spacesStderrOf(t, func() { spaceMoveEmptyStart(t, wk) })
			way := people.StateDirName + "/sequences/" + si.ID
			if !strings.Contains(said, "remove "+way+" and start it again") || !strings.Contains(said, "make the private space of that name again") {
				t.Errorf("the log names no way out: %q", said)
			}
			if err := spaceMoveSQLitePut(t, wk, "alice", "~/alice/garden/late.md", "x"); !errors.Is(err, storage.ErrSpaceMoving) {
				t.Errorf("a write before the way out: %v, want refused", err)
			}
			if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, filepath.FromSlash(way))); err != nil {
				t.Fatal(err)
			}
			spaceMoveEmptyStart(t, wk)
			if alice := spaceMoveHeldAsker(wk, "alice"); stage == store.SpaceStageStart {
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					if _, err := wk.MakePrivateSpaceOp(ph, alice, "garden", "Garden"); err != nil {
						t.Errorf("the private space made again: %v", err)
					}
				})
			}
			if got := spaceMoveSQLiteInner(t, wk, "~/alice/garden"); !slices.Equal(got, inner) {
				t.Errorf("the private space holds %q, want %q", got, inner)
			}
			if err := spaceMoveSQLitePut(t, wk, "alice", "~/alice/garden/late.md", "x"); err != nil {
				t.Errorf("a write after the way out: %v", err)
			}
			if !wk.LatestSettings().Spaces().PrivateSpace("alice", "garden") || !wk.CanSee(spaceMoveHeldAsker(wk, "alice"), "~/alice/garden/plan") ||
				wk.CanSee(spaceMoveHeldAsker(wk, "bob"), "~/alice/garden/plan") {
				t.Error("garden isn't alice's private space again, hers alone")
			}
		})
	}
}
