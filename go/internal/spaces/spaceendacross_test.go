package spaces

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// spaceEndAcross: alice's end of dev on a twoRootsRefused wiki, its
// pages moved into main's folder old-dev, asked and said yes to as the
// form does.
func spaceEndAcross(d *twoRootsRefused) error {
	d.t.Helper()
	var err error
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(d.t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", SpacePagesMove, place.MainSpaceFile, "old-dev", yes, false)
			return err
		})
	})
	return err
}

// spaceEndAcrossTrailer: the Zone-Move trailer of msg ("" none).
func spaceEndAcrossTrailer(msg string) string {
	return regexp.MustCompile(`(?m)^Zone-Move: \S+$`).FindString(msg)
}

// spaceEndAcrossMoved: dev's page b is in main's old-dev and gone from
// dev; main's last commit says the pages came in, dev's commit with the
// same Zone-Move trailer that the space's pages left, and no commit of
// either store since before names the other's rels; no intent is left.
func spaceEndAcrossMoved(d *twoRootsRefused, before map[string]string) {
	d.t.Helper()
	if got := d.text("main/old-dev/b"); !strings.Contains(got, "# B") {
		d.t.Errorf("main/old-dev/b holds %q, want dev's page", got)
	}
	if got := d.text("dev/b"); got != "" {
		d.t.Errorf("dev/b is still there: %q", got)
	}
	in := d.git("main", "log", "-1", "--format=%B")
	if !strings.HasPrefix(in, commitwords.SpacePagesMovedIn.Say()) {
		d.t.Errorf("main's last commit says %q, want %q", in, commitwords.SpacePagesMovedIn.Say())
	}
	trailer := spaceEndAcrossTrailer(in)
	out := d.git("dev", "log", "--format=%B%x00", "--grep", "^Zone-Move: ", before["dev"]+"..HEAD")
	if trailer == "" || !strings.Contains(out, commitwords.SpacePagesMovedOut.Say("dev")) || spaceEndAcrossTrailer(out) != trailer {
		d.t.Errorf("the two parts are not paired by one Zone-Move trailer:\n%s\n--\n%s", in, out)
	}
	for key, other := range map[string]string{"main": "dev/", "dev": "main/"} {
		if log := d.git(key, "log", "--format=%B", before[key]+"..HEAD"); strings.Contains(log, other) {
			d.t.Errorf("%s's commits name %s's rels:\n%s", key, other, log)
		}
	}
	if left, err := os.ReadDir(d.wk.StatePath("sequences")); len(left) != 0 || err != nil && !errors.Is(err, os.ErrNotExist) {
		d.t.Errorf("intents left: %v, %v", left, err)
	}
}

// spaceEndAcrossHeads: each store's head now, to read its commits since.
func spaceEndAcrossHeads(d *twoRootsRefused) map[string]string {
	return map[string]string{"main": d.git("main", "rev-parse", "HEAD"), "dev": d.git("dev", "rev-parse", "HEAD")}
}

// A space ended with its pages moved into a space of another store
// lands as a sequence (section 7 row 2): main gains the pages first
// (SpacePagesMovedIn), then dev loses them (SpacePagesMovedOut), one
// Zone-Move trailer pairing both, each naming its own store alone; the
// space is ended after it.
func TestSpaceEndMovesPagesAcrossStores(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	before := spaceEndAcrossHeads(d)
	if err := spaceEndAcross(d); err != nil {
		t.Fatal(err)
	}
	spaceEndAcrossMoved(d, before)
	if sp, _ := d.wk.Spaces.spaceOf("dev"); !sp.Ended {
		t.Error("dev is not ended")
	}
}

// An end stopped after main gained the pages, before dev lost them (a
// kill: the hook's error stands for the process ended), has the pages in
// both stores and the space not ended: never told done. The next start
// takes dev's copies away, paired with main's commit; the space, its
// pages gone, is still open, and its end goes through as an end of a
// space with nothing in it: its store's own .gitignore is no content.
func TestSpaceEndStopBetweenPartsThenStart(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	before := spaceEndAcrossHeads(d)
	d.wk.Content.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := spaceEndAcross(d); err == nil {
		t.Fatal("the stopped end answers no error")
	}
	if d.text("main/old-dev/b") == "" || d.text("dev/b") == "" {
		t.Fatalf("after the gain alone b is in main %q and dev %q, want both", d.text("main/old-dev/b"), d.text("dev/b"))
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended by an end stopped half way")
	}
	d.wk.Content.Steps = nil
	if err := d.wk.Content.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	spaceEndAcrossMoved(d, before)
	var err error
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", "", "", "", yes, false)
			return err
		})
	})
	if sp, _ := d.wk.Spaces.spaceOf("dev"); err != nil || !sp.Ended {
		t.Errorf("the end of the space emptied of pages: %v, ended %v", err, sp.Ended)
	}
}

// An end whose loss is refused as a page changed meanwhile (dev/b
// edited by hand between main's gain and dev's loss) leaves the changed
// copy and the space in place, ends nothing and says so in fixed words,
// naming the copy; with the copy removed, ending again goes through.
func TestSpaceEndLeftCopyKeepsTheSpace(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	b := filepath.Join(d.wk.Cfg.Data, "dev", "b.md")
	d.wk.Content.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			d.wk.Content.Steps = nil
			return os.WriteFile(b, []byte("# B by hand\n"), 0o600)
		}
		return nil
	}
	err := spaceEndAcross(d)
	if want := msgSpaceEndCopyLeft.With("dev/b", "").String(); err == nil || err.Error() != want {
		t.Errorf("the end with a copy left answers %v, want %q", err, want)
	}
	if got := d.text("dev/b"); got != "# B by hand\n" {
		t.Errorf("dev/b holds %q, want the hand's text", got)
	}
	if d.text("main/old-dev/b") == "" {
		t.Error("main/old-dev/b not there")
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended though a copy was left in it")
	}
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", "", "", "", yes, false)
			return err
		})
	})
	if sp, _ := d.wk.Spaces.spaceOf("dev"); err != nil || !sp.Ended {
		t.Errorf("ending again with the copy removed: %v, ended %v", err, sp.Ended)
	}
}

// An end whose gain in main is placed but not committed, and whose loss
// is then refused as changed (dev/b edited by hand between the parts),
// keeps the space and the changed copy all the same: the failed commit
// doesn't hide the copy left. The answer names the copy; dev's store
// keeps its own .gitignore.
func TestSpaceEndUncommittedGainWithCopyLeftKeepsTheSpace(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	b := filepath.Join(d.wk.Cfg.Data, "dev", "b.md")
	d.wk.Content.Steps = func(step store.Step, l store.Landing) error {
		switch {
		case step == store.StepCommit && strings.HasPrefix(l.Message, commitwords.SpacePagesMovedIn.Say()):
			return errors.New("stopped at commit")
		case step == store.StepPart:
			d.wk.Content.Steps = nil
			return os.WriteFile(b, []byte("# B by hand\n"), 0o600)
		}
		return nil
	}
	err := spaceEndAcross(d)
	if want := msgSpaceEndCopyLeft.With("dev/b", msgSpaceEndCopyNotCommitted.With("main/old-dev").String()).String(); err == nil || err.Error() != want {
		t.Errorf("the end answers %v, want %q", err, want)
	}
	if got := d.text("dev/b"); got != "# B by hand\n" {
		t.Errorf("dev/b holds %q, want the hand's text", got)
	}
	if d.text("main/old-dev/b") == "" {
		t.Error("main/old-dev/b not there")
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended though a copy was left in it")
	}
}

// An end stopped between its parts leaves dev's loss pending, for the
// next start, as a pending copy's end does (its words:
// msgSpaceEndCopyPending, end it after that start). Ending the space
// again before that start, by deleting, loses nothing (main holds b),
// keeps dev's store's .gitignore, and the start then finds the copy
// gone: b once, in main.
func TestSpaceEndPendingCopyEndedBeforeTheStart(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	d.wk.Content.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := spaceEndAcross(d); err == nil {
		t.Fatal("the stopped end answers no error")
	}
	d.wk.Content.Steps = nil
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Fatal("dev is ended though its copy is still to be taken away")
	}
	var err error
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", SpacePagesDelete, "", "", yes, false)
			return err
		})
	})
	if sp, _ := d.wk.Spaces.spaceOf("dev"); err != nil || !sp.Ended {
		t.Errorf("ending again by delete before the start: %v, ended %v", err, sp.Ended)
	}
	if _, err := os.Stat(filepath.Join(d.wk.Cfg.Data, "dev", ".gitignore")); err != nil {
		t.Errorf("dev's store lost its .gitignore: %v", err)
	}
	if err := d.wk.Content.FinishSequences(context.Background()); err != nil {
		t.Errorf("the start after: %v", err)
	}
	if !strings.Contains(d.text("main/old-dev/b"), "# B") || d.text("dev/b") != "" {
		t.Errorf("after the start b is in main %q and dev %q, want main alone", d.text("main/old-dev/b"), d.text("dev/b"))
	}
}

// An end whose loss in dev fails before anything is placed (pending,
// for the next start) keeps the space and says to end it after that
// start; ending it again by a move before the start is refused by the
// store (its loss pending), in the move's words, nothing moved, so b
// never lands in main twice.
func TestSpaceEndPendingCopyRefusesAMoveBeforeTheStart(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	d.wk.Content.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepLand && strings.HasPrefix(l.Message, commitwords.SpacePagesMovedOut.Say("dev")) {
			return errors.New("stopped before the loss")
		}
		return nil
	}
	err := spaceEndAcross(d)
	d.wk.Content.Steps = nil
	want := msgSpaceEndCopyPending.With("dev/b", "").String()
	if err == nil || err.Error() != want {
		t.Errorf("the end answers %v, want %q", err, want)
	}
	if d.text("dev/b") == "" || d.text("main/old-dev/b") == "" {
		t.Fatalf("b in dev %q and main %q, want both until the start", d.text("dev/b"), d.text("main/old-dev/b"))
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended though its copy is still to be taken away")
	}
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", SpacePagesMove, place.MainSpaceFile, "old-dev-2", yes, false)
			return err
		})
	})
	if !errors.Is(err, pages.ErrMoveWaitsForStart) {
		t.Errorf("a move again before the start answers %v, want %v", err, pages.ErrMoveWaitsForStart)
	}
	if got := d.text("main/old-dev-2/b"); got != "" {
		t.Errorf("b moved twice into main: %q", got)
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended by the refused move")
	}
}

// An end whose intent can't be noted after main's gain (intent.json
// made a folder: the loss never runs, and the start can't read it)
// keeps the space and dev/b and says what becomes of the copy can't be
// told; a move again is refused, as what the start lands can't be read,
// nothing moved.
func TestSpaceEndUnnotedIntentKeepsTheSpace(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	d.wk.Content.Steps = func(step store.Step, l store.Landing) error {
		if step != store.StepTell || !strings.HasPrefix(l.Message, commitwords.SpacePagesMovedIn.Say()) {
			return nil
		}
		d.wk.Content.Steps = nil
		ins, _ := filepath.Glob(filepath.Join(d.wk.StatePath("sequences"), "*", "intent.json"))
		for _, in := range ins {
			if err := os.Remove(in); err != nil {
				return err
			}
			if err := os.Mkdir(in, 0o700); err != nil {
				return err
			}
		}
		return nil
	}
	err := spaceEndAcross(d)
	if want := msgSpaceEndCopyUnknown.With("dev/b", "").String(); err == nil || err.Error() != want {
		t.Errorf("the end answers %v, want %q", err, want)
	}
	if d.text("dev/b") == "" || d.text("main/old-dev/b") == "" {
		t.Errorf("b in dev %q and main %q, want both", d.text("dev/b"), d.text("main/old-dev/b"))
	}
	if sp, _ := d.wk.Spaces.spaceOf("dev"); sp.Ended {
		t.Error("dev is ended though what becomes of its copy can't be told")
	}
	d.wk.WithPagesLocked(func(ph shared.PagesHeld) {
		err = twoRootsRefusedYes(t, func(yes string) error {
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", SpacePagesMove, place.MainSpaceFile, "old-dev-2", yes, false)
			return err
		})
	})
	if !errors.Is(err, pages.ErrMoveWaitsUnread) || d.text("main/old-dev-2/b") != "" {
		t.Errorf("a move again answers %v, main/old-dev-2/b %q, want %v and none", err, d.text("main/old-dev-2/b"), pages.ErrMoveWaitsUnread)
	}
}

// An end whose move kept an old copy as a write beside the new copy
// failed (the old one maybe the only copy of a file) tells to check the
// new copy has everything before removing the old, not just to remove
// it; one kept as changed meanwhile says remove it.
func TestSpaceEndCopyLeftSaysWhyItWasKept(t *testing.T) {
	d := twoRootsRefusedWiki(t)
	for notWhole, want := range map[bool]message{true: msgSpaceEndCopyNotWhole, false: msgSpaceEndCopyLeft} {
		if err := d.wk.Spaces.copiesLeftRefusal("dev", "old-dev", true, notWhole, false, nil); err == nil || err.Error() != want.With("dev/b", "").String() {
			t.Errorf("not whole %t: %v, want %q", notWhole, err, want.With("dev/b", "").String())
		}
	}
}
