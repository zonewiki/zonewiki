package spaces

// The guards of a space's move (spacemove.go, spaceshare.go,
// spacemakeprivate.go): a space whose store has no folder yet, the
// question's facts, the rechecks under the locks, the stops kept.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// spaceMoveGuardNothing: no intent open, old's repository still at its
// key and none at new's: the move wrote nothing.
func spaceMoveGuardNothing(t *testing.T, wk *spacesTestWiki, old, new string) {
	t.Helper()
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents open: %+v, %v", open, err)
	}
	if _, err := os.Stat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(old), ".git")); err != nil {
		t.Errorf("%s's repository: %v", old, err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(new), ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s's repository: %v, want none", new, err)
	}
}

// spaceMoveGuardAsk: alice's question for Share… of space (its
// AskError), asked of the settings in effect.
func spaceMoveGuardAsk(t *testing.T, wk *spacesTestWiki, space string) *shared.AskError {
	t.Helper()
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.SharePrivateOp(ph, alice, space, "", "", nil, "")
		if !errors.As(err, &ask) {
			t.Fatalf("Share… of %s asked nothing: %v", space, err)
		}
	})
	return ask
}

// spaceMoveGuardGrant: a connection client of alice's limited to
// spaces (nil: none), kept from her private pages where noPrivate.
func spaceMoveGuardGrant(t *testing.T, wk *spacesTestWiki, client string, noPrivate bool, spaces ...string) {
	t.Helper()
	l := access.Less{NoPrivate: noPrivate}
	if spaces != nil {
		l.Spaces = &spaces
	}
	if _, _, err := wk.Access.NewGrant("alice", client, people.HashToken(client), "example.org", l, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
}

// A space made and never written to has no folder: Share… and Make
// private write its spaces' files alone, with no intent left behind, and
// Make private lets a connection's limit go of it as an end does.
func TestSpaceMoveNoFolderWritesTheFilesOnly(t *testing.T) {
	wk := spaceMoveWiki(t)
	spaceFileAlone(t, wk, "~alice/empty", "title = Empty\n")
	spaceFileAlone(t, wk, "ops", "title = Ops\nmembers = alice:owns\n")
	spaceMoveGuardGrant(t, wk, "opsonly", false, "ops")
	if err := spaceMoveShare(t, wk, "empty"); err != nil {
		t.Fatalf("Share… of a space never written: %v", err)
	}
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "ops", wk.MakePrivateYes(alice, "ops")); err != nil {
			t.Fatalf("Make private of a space never written: %v", err)
		}
	})
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Fatalf("intents left: %+v, %v", open, err)
	}
	for _, f := range []string{"empty", "~alice/ops"} {
		if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(f))); err != nil {
			t.Errorf("%s's file: %v", f, err)
		}
	}
	if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, "~alice", "empty")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the private file of empty: %v", err)
	}
	if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "ops")); err != nil || !strings.Contains(string(text), people.EndedPrivate) {
		t.Errorf("ops's file: %q, %v", text, err)
	}
	if !wk.SpaceNameTaken("empty") || wk.LatestSettings().Spaces().PrivateSpace("alice", "empty") {
		t.Error("the made space empty isn't in effect, or the private one still is")
	}
	grants, err := wk.ReadGrants()
	if err != nil || len(grants) != 1 || grants[0].Spaces == nil || slices.Contains(*grants[0].Spaces, "ops") {
		t.Errorf("the connection limited to ops: %+v, %v", grants, err)
	}
	for _, key := range []string{"empty", "~/alice/empty", "ops", "~/alice/ops"} {
		if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v, want no folder", key, err)
		}
	}
}

// spaceMoveGuardRefusedUnwritten: Share… of ~alice/empty and Make
// private of ops refused, nothing written: no intent,
// both spaces' files as they were, neither made one in effect.
func spaceMoveGuardRefusedUnwritten(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	if err := spaceMoveShare(t, wk, "empty"); err == nil {
		t.Error("Share… of a space whose folder is unreadable went ahead")
	}
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "ops", wk.MakePrivateYes(alice, "ops")); err == nil {
			t.Error("Make private of a space whose folder is unreadable went ahead")
		}
	})
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left: %+v, %v", open, err)
	}
	for _, f := range []string{"empty", "~alice/ops"} {
		if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(f))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s's file: %v, want none", f, err)
		}
	}
	for _, f := range []string{"~alice/empty", "ops"} {
		if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(f))); err != nil || strings.Contains(string(text), people.EndedPrivate) {
			t.Errorf("%s's file: %q, %v", f, text, err)
		}
	}
	if wk.SpaceNameTaken("empty") || !wk.LatestSettings().Spaces().PrivateSpace("alice", "empty") {
		t.Error("the private space empty moved")
	}
}

// A plain file where a space's folder would be is never read as no
// folder: Share… and Make private refuse it and write nothing, so the
// pages behind it can't be left at the old key, unlisted. The listing of
// the pages refuses it first; spaceMoveFolderThere, asked under the
// move's locks for one put there since, is asked itself too.
func TestSpaceMoveFolderNotAFolderRefused(t *testing.T) {
	wk := spaceMoveWiki(t)
	spaceFileAlone(t, wk, "~alice/empty", "title = Empty\n")
	spaceFileAlone(t, wk, "ops", "title = Ops\nmembers = alice:owns\n")
	for _, key := range []string{"~/alice/empty", "ops"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("not a folder\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if there, err := wk.spaceMoveFolderThere(storage.StoreKey(key)); err == nil || there {
			t.Errorf("a plain file at %s: %v, %v; want an error", key, there, err)
		}
	}
	spaceMoveGuardRefusedUnwritten(t, wk)
}

// A space's folder that can't be looked at (here a plain file in its
// path: ENOTDIR, not "not there") is an error, never no folder. Asked
// of SpaceHeld itself: on the move's path the pages' check
// (KeepPendingPages) refuses such a folder first.
func TestSpaceMoveFolderUnreadableIsNoAnswer(t *testing.T) {
	wk := spaceMoveWiki(t)
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "~"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, "~", "alice")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "~", "alice"), []byte("not a folder\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if there, err := wk.SpaceHeld("~/alice/empty"); err == nil || there {
		t.Errorf("a folder behind a plain file: %v, %v; want an error", there, err)
	}
}

// A move stopped once its spaces' files are written (the stage
// "files") is finished by a start though the made space's members
// edited its file since: the files are judged by the stage, never by
// their text again.
func TestSpaceMoveFilesStageFinishedThoughEdited(t *testing.T) {
	wk := spaceMoveWiki(t)
	stop := errors.New("stopped by the test")
	spacesSet(t, &spaceMoving, func(at string) error {
		if at == store.SpaceStageFiles {
			return stop
		}
		return nil
	})
	if err := spaceMoveShare(t, wk, "garden"); !errors.Is(err, stop) {
		t.Fatalf("the move: %v", err)
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageFiles {
		t.Fatalf("after the stop: %+v, %v", open, err)
	}
	spaceMoving = nil
	spacesWriteSpace(t, wk, "garden", "title = Garden\nmembers = alice:owns, bob\n")
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Fatalf("not finished: %+v, %v", open, err)
	}
	if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "garden")); err != nil || !strings.Contains(string(text), "bob") {
		t.Errorf("the made file as its members left it: %q, %v", text, err)
	}
}

// Share…'s question says that the history goes along and names the
// sharer's connections kept from private pages that gain the space; one
// limited to some spaces gains nothing and isn't named. Connections that
// can't be read refuse the question, nothing written.
func TestSpaceMoveShareAsksHistoryAndConnections(t *testing.T) {
	wk := spaceMoveWiki(t)
	spaceMoveGuardGrant(t, wk, "helper", true)
	spaceMoveGuardGrant(t, wk, "limited", true, "dev")
	said := spaceMoveGuardAsk(t, wk, "garden").Error()
	if !strings.Contains(said, "Deleted Pages go along") {
		t.Errorf("the question doesn't say the history goes: %q", said)
	}
	if !strings.Contains(said, "connections helper,") || strings.Contains(said, "limited") {
		t.Errorf("the question's connections: %q", said)
	}
	if err := os.WriteFile(wk.GrantsPath(), []byte("not json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Refused before the question already (a name is taken while the
	// connections can't be read, grantsName); the question's own read
	// refuses too, should the file go bad in between.
	if conns, err := wk.shareConnections(access.AsUser("alice")); err == nil || !strings.Contains(err.Error(), "the connections can't be read") {
		t.Errorf("the connections that can't be read: %v, %v", conns, err)
	}
	if err := spaceMoveShare(t, wk, "garden"); err == nil {
		t.Fatal("Share… with connections that can't be read went on")
	}
	spaceMoveGuardNothing(t, wk, "~/alice/garden", "garden")
	if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, "garden")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the made file: %v, want none", err)
	}
}

// Make private lets every connection's limit go of the space (a limit
// of it alone reaches no space then, never every one).
func TestSpaceMoveMakePrivateRegroupsGrants(t *testing.T) {
	wk := spaceMoveWiki(t)
	spaceMoveGuardGrant(t, wk, "devonly", false, "dev")
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	grants, err := wk.ReadGrants()
	if err != nil || len(grants) != 1 || grants[0].Spaces == nil || len(*grants[0].Spaces) != 0 {
		t.Errorf("the connection limited to dev: %+v, %v", grants, err)
	}
}

// spaceMoveGuardMeanwhile: change made while the move keeps the pages
// pending in folder (an unversioned file put there), after the checks
// before its locks and before the locks: the window the rechecks under
// the locks are for.
func spaceMoveGuardMeanwhile(t *testing.T, wk *spacesTestWiki, folder string, change func()) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder), "pending.md")
	if err := os.WriteFile(p, []byte("# Pending\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { wk.Content.Steps = nil })
	wk.Content.Steps = func(store.Step, store.Landing) error {
		if change != nil {
			change()
			change = nil
		}
		return nil
	}
}

// spaceMoveGuardFile: the space name's file in .zone/spaces written past
// the wiki (no lock taken, as a landing's step can).
func spaceMoveGuardFile(t *testing.T, wk *spacesTestWiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(name))
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// What changed on disk while the move checked (the settings in effect
// still as asked) is found by the rechecks under the move's locks:
// refused, nothing written.
func TestSpaceMoveRecheckedUnderTheLocks(t *testing.T) {
	share := func(t *testing.T, wk *spacesTestWiki, change func()) error {
		spaceMoveGuardMeanwhile(t, wk, "~/alice/garden", change)
		ask := spaceMoveGuardAsk(t, wk, "garden")
		alice := access.AsUser("alice")
		alice.Under = wk.LatestSettings()
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) { _, err = wk.SharePrivateOp(ph, alice, "garden", "", "", nil, ask.Digest()) })
		return err
	}
	for name, tc := range map[string]struct {
		old, new, refused string
		move              func(t *testing.T, wk *spacesTestWiki) error
	}{
		"share, the private file gone": {"~/alice/garden", "garden", "Not Found", func(t *testing.T, wk *spacesTestWiki) error {
			return share(t, wk, func() {
				if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "~alice", "garden")); err != nil {
					t.Fatal(err)
				}
			})
		}},
		"share, the name taken": {"~/alice/garden", "garden", "is taken", func(t *testing.T, wk *spacesTestWiki) error {
			return share(t, wk, func() { spaceMoveGuardFile(t, wk, "garden", "members = bob:owns\n") })
		}},
		"share, a folder at the new key": {"~/alice/garden", "garden", "is taken", func(t *testing.T, wk *spacesTestWiki) error {
			return share(t, wk, func() {
				if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "garden", "x"), 0o777); err != nil {
					t.Fatal(err)
				}
			})
		}},
		"make private, bob added": {"dev", "~/alice/dev", "alone", func(t *testing.T, wk *spacesTestWiki) error {
			alice := access.AsUser("alice")
			alice.Under = wk.LatestSettings()
			spaceMoveGuardMeanwhile(t, wk, "dev", func() { spaceMoveGuardFile(t, wk, "dev", "title = Dev\nmembers = alice:owns, bob\n") })
			yes := wk.MakePrivateYes(alice, "dev")
			var err error
			wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.MakePrivateOp(ph, alice, "dev", yes) })
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spaceMoveWiki(t)
			err := tc.move(t, wk)
			if err == nil || !strings.Contains(err.Error(), tc.refused) {
				t.Fatalf("%v, want refused (%q)", err, tc.refused)
			}
			spaceMoveGuardNothing(t, wk, tc.old, tc.new)
		})
	}
}

// A move whose step 5 couldn't carry a user's watches (their file not
// written) is kept at "own", said in the log, and finished by the next
// run once the file can be written.
func TestSpaceMoveWatchesNotCarriedKeepTheIntent(t *testing.T) {
	wk := spaceMoveWiki(t)
	if !wk.ChangeWatches("bob", func(w *shared.Watched) bool { w.Watch = map[string]int64{"dev/plan": 1}; return true }) {
		t.Fatal("bob's watches")
	}
	bobs := wk.WatchPath("bob")
	if err := os.Remove(bobs); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(bobs, "x"), 0o777); err != nil { // no file can be written there
		t.Fatal(err)
	}
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageOwn {
		t.Fatalf("with bob's watches not carried: %+v, %v", open, err)
	}
	if err := os.RemoveAll(bobs); err != nil {
		t.Fatal(err)
	}
	wk.WithPagesLocked(wk.FinishSpaceMove)
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Fatalf("not finished: %+v, %v", open, err)
	}
}

// What would stop a move after its folder is renamed is refused before
// its intent, nothing written: here the new key's line, left on
// .zone/repos by a folder moved away by hand (SpaceRepoMoves; its other
// cases: TestSpaceRepoMoves).
func TestSpaceMoveRepositoryNotCarriedRefused(t *testing.T) {
	wk := spaceMoveWiki(t)
	list := filepath.Join(wk.Cfg.Data, people.StateDirName, store.ReposListName)
	b, err := os.ReadFile(list)
	if err == nil {
		err = os.WriteFile(list, append(b, "~/alice/dev\tstart\t\n"...), 0o600)
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := spaceMoveMakePrivate(t, wk); err == nil || !strings.Contains(err.Error(), "take the line off the list") {
		t.Errorf("Make private: %v, want refused", err)
	}
	spaceMoveGuardNothing(t, wk, "dev", "~/alice/dev")
	if takeBackFile(t, wk).Ended {
		t.Error("dev is ended")
	}
}

// Share… with .zone/repos unreadable once its locks are taken stops
// before its intent, as Make private does.
func TestSpaceMoveShareStopsBeforeItsIntentWhereTheListCantBeRead(t *testing.T) {
	wk := spaceMoveWiki(t)
	yes := spaceMoveGuardAsk(t, wk, "garden").Digest()
	spaceMoveGuardMeanwhile(t, wk, "~/alice/garden", func() { takeBackBreakList(t, wk) })
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		ask := &shared.AskError{}
		_, err := wk.SharePrivateOp(ph, alice, "garden", "", "", nil, yes)
		if errors.As(err, &ask) { // the pending page is one more
			_, err = wk.SharePrivateOp(ph, alice, "garden", "", "", nil, ask.Digest())
		}
		if err == nil || !strings.Contains(err.Error(), store.ReposListName) {
			t.Errorf("Share…: %v, want the list named", err)
		}
	})
	spaceMoveGuardNothing(t, wk, "~/alice/garden", "garden")
	if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, "garden")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the made file: %v, want none", err)
	}
}
