package spaces

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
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
// pages gone (what's left is its store's own .gitignore), is still open,
// and its end goes through.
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
			_, err := d.wk.Spaces.EndSpaceOp(ph, access.AsUser("alice"), "dev", SpacePagesDelete, "", "", yes, false)
			return err
		})
	})
	if sp, _ := d.wk.Spaces.spaceOf("dev"); err != nil || !sp.Ended {
		t.Errorf("the end of the space emptied of pages: %v, ended %v", err, sp.Ended)
	}
}
