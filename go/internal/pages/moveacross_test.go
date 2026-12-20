package pages

// A page or a folder moved between spaces kept in different stores
// lands as a sequence (store.LandSequence): the store it enters gains
// it in one commit, the store it leaves loses it in another, both with
// one Zone-Move trailer, each naming its own store's names alone
// (docs/spec/spaces.md, Moving a page to another space).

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
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// movedAcrossWiki: movedLinksSaidWiki with pages, and a page in each
// of its stores pages leave without one (so each has its folder and
// repository).
func movedAcrossWiki(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	for _, rel := range []string{"main/x", "dev/x", "~/alice/home/x", "~/alice/journal/x"} {
		if _, ok := pages[rel]; !ok {
			pages[rel] = "# X\n"
		}
	}
	return movedLinksSaidWiki(t, pages)
}

// movedAcrossHead: the message of the store key's last commit.
func movedAcrossHead(t *testing.T, pg *Pages, key storage.StoreKey) string {
	t.Helper()
	log := movedLinksSaidLog(t, pg, key)
	head, _, _ := strings.Cut(log, "\x00")
	return strings.TrimSpace(head)
}

// movedAcrossTrailer: the Zone-Move trailer of msg ("" where it has
// none).
func movedAcrossTrailer(msg string) string {
	return regexp.MustCompile(`(?m)^Zone-Move: \S+$`).FindString(msg)
}

// movedAcrossIntents: the intents of sequences not yet finished (the
// wiki's .zone/sequences).
func movedAcrossIntents(t *testing.T, pg *Pages) []string {
	t.Helper()
	var left []string
	entries, err := os.ReadDir(pg.StatePath("sequences"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, e := range entries {
		left = append(left, e.Name())
	}
	return left
}

// movedAcrossRename: alice's rename of slug to newSlug, asked and said
// yes to as the door does.
func movedAcrossRename(t *testing.T, pg *Pages, slug, newSlug string) error {
	t.Helper()
	alice := access.AsUser("alice")
	_, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), alice, slug, newSlug, "", yesTo(pg, alice, slug, newSlug))
	return err
}

// movedAcrossSaid: the heads of the stores from and to say lost and
// gained, both with one Zone-Move trailer, and no commit names another
// store's rel.
func movedAcrossSaid(t *testing.T, pg *Pages, from, to storage.StoreKey, lost, gained string) {
	t.Helper()
	mainHead, devHead := movedAcrossHead(t, pg, from), movedAcrossHead(t, pg, to)
	if !strings.HasPrefix(mainHead, lost) {
		t.Errorf("%s's last commit says %q, want %q", from, mainHead, lost)
	}
	if !strings.HasPrefix(devHead, gained) {
		t.Errorf("%s's last commit says %q, want %q", to, devHead, gained)
	}
	if tr := movedAcrossTrailer(mainHead); tr == "" || tr != movedAcrossTrailer(devHead) {
		t.Errorf("the two commits are not paired by one Zone-Move trailer:\n%s\n--\n%s", mainHead, devHead)
	}
	movedLinksSaidOwnNames(t, pg)
	if left := movedAcrossIntents(t, pg); len(left) != 0 {
		t.Errorf("a finished move leaves intents: %q", left)
	}
}

// A page renamed from dev to main is in main and gone from dev, the
// upload it shows copied into main's uploads (main's readers don't all
// see dev's) and its link pointed there, a link beside it in main
// re-pointed; main's commit says it came in, dev's that it left, each
// naming its own store's name alone.
func TestMovePageAcrossStores(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n\n![p](/spaces/dev/_assets/p.png)\n", "main/c": "# C\n\n[[/dev/a]]\n"})
	putFile(t, pg, "dev/_assets/p.png", []byte("png"))
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	if got := storePage(pg, "main/a.md"); !strings.Contains(got, "# A") || !strings.Contains(got, "](/_assets/p.png)") {
		t.Errorf("main/a holds %q, want the page with its upload pointed into main", got)
	}
	if got := storePage(pg, "dev/a.md"); got != "" {
		t.Errorf("dev/a is still there: %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(pg.Cfg.Data, "main", "_assets", "p.png")); err != nil || string(b) != "png" {
		t.Errorf("the upload not copied into main: %q, %v", b, err)
	}
	if got := storePage(pg, "main/c.md"); !strings.Contains(got, "[[/main/a]]") {
		t.Errorf("main/c holds %q, its link not re-pointed", got)
	}
	movedAcrossSaid(t, pg, "dev", "main", commitwords.PageMovedAway.Say("dev/a"), commitwords.PageMovedHere.Say("main/a"))
}

// A folder moved from main to dev is in dev, every page of it, and gone
// from main; the commits say the folder's move, each its own name.
func TestMoveFolderAcrossStores(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n\n[[m]]\n", "main/notes/m": "# M\n", "main/c": "# C\n"})
	alice := access.AsUser("alice")
	_, _, _, err := pg.MoveFolderOp(sharedtest.HoldPages(t, pg), alice, "main/notes", "dev/notes", "", folderYes(pg, alice, "main/notes", "dev/notes"))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"n", "m"} {
		if storePage(pg, "dev/notes/"+n+".md") == "" {
			t.Errorf("dev/notes/%s not there", n)
		}
		if got := storePage(pg, "main/notes/"+n+".md"); got != "" {
			t.Errorf("main/notes/%s is still there: %q", n, got)
		}
	}
	movedAcrossSaid(t, pg, "main", "dev", commitwords.FolderMovedAway.Say("main/notes"), commitwords.FolderMovedHere.Say("dev/notes"))
}

// A move stopped after its gain landed, before its loss (a kill: the
// hook's error stands for the process ended, whose answer no one reads),
// has the page in both stores; the next start takes the old copy away,
// main's commit paired with dev's, and no intent is left.
func TestMoveAcrossStoresStopBetweenPartsThenStart(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	killed := errors.New("killed")
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := movedAcrossRename(t, pg, "main/a", "dev/a"); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	if storePage(pg, "dev/a.md") == "" || storePage(pg, "main/a.md") == "" {
		t.Fatalf("after the gain alone the page is in dev %q and main %q, want both", storePage(pg, "dev/a.md"), storePage(pg, "main/a.md"))
	}
	pg.Steps = nil
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := storePage(pg, "main/a.md"); got != "" {
		t.Errorf("the start left main/a: %q", got)
	}
	movedAcrossSaid(t, pg, "main", "dev", commitwords.PageMovedAway.Say("main/a"), commitwords.PageMovedHere.Say("dev/a"))
}

// A page changed by hand at its old name between the gain and the loss
// is left there (the loss refused, ErrChanged): the move is made, its
// answer a note that the old copy is still at its old name, which keeps
// the hand's text; the intent is kept, for an admin.
func TestMoveAcrossStoresOldCopyChangedIsLeft(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			pg.Steps = nil
			putFile(t, pg, "main/a.md", []byte("# A by hand\n"))
		}
		return nil
	}
	note, err := Partly(movedAcrossRename(t, pg, "main/a", "dev/a"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "old copy is still at “main/a”") {
		t.Errorf("the move's note is %q, want it to say the old copy is left", note)
	}
	if got := storePage(pg, "main/a.md"); got != "# A by hand\n" {
		t.Errorf("main/a holds %q, want the hand's text", got)
	}
	if storePage(pg, "dev/a.md") == "" {
		t.Error("dev/a not there")
	}
	if left := movedAcrossIntents(t, pg); len(left) != 1 {
		t.Errorf("a move whose loss was left keeps intents %q, want its own", left)
	}
}

// A loss stopped as a write beside the new copies failed (Stopped: the
// store's TestSequenceFailedGainStopsBeforeLosses keeps its intent for
// an admin) is a move made whose answer says where the old copy stays
// and that the mover removes it; one changed meanwhile (Left) the same.
// (No door reaches a page's write failing after the move's reads but
// the fault points: a change there is refused as changed.)
func TestMoveAcrossStoresOldCopyKeptSaysWhere(t *testing.T) {
	for _, s := range []store.SequenceLanded{{ID: "m", Stopped: true}, {ID: "m", Left: []storage.StoreKey{"main"}}} {
		var left *LinksLeft
		if err := oldCopiesKept(s, "main/a"); !errors.As(err, &left) || !strings.Contains(err.Error(), "old copy is still at “main/a”") || !strings.Contains(err.Error(), "remove it there") {
			t.Errorf("%+v: %v, want a note saying where the old copy is", s, err)
		}
	}
	if err := oldCopiesKept(store.SequenceLanded{ID: "m"}, "main/a"); err != nil {
		t.Errorf("every old copy taken away: %v, want nil", err)
	}
}

// A loss that fails otherwise than as changed (the folder its removal
// sets the old file aside in can't be made) waits for the next start:
// the mover is told the old copy at main/a is taken away then, and the
// start takes it away, no intent left.
func TestMoveAcrossStoresOldCopyPendingTillStart(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	aside := pg.StatePath("aside")
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step != store.StepPart {
			return nil
		}
		pg.Steps = nil
		if err := os.RemoveAll(aside); err != nil {
			return err
		}
		return os.WriteFile(aside, []byte("in the way\n"), 0o600)
	}
	note, err := Partly(movedAcrossRename(t, pg, "main/a", "dev/a"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "old copy at “main/a” is taken away at Zonewiki's next start") {
		t.Errorf("the move's note is %q, want the old copy taken away at the next start", note)
	}
	if storePage(pg, "main/a.md") == "" || storePage(pg, "dev/a.md") == "" {
		t.Fatalf("main/a %q, dev/a %q: want the page in both till the start", storePage(pg, "main/a.md"), storePage(pg, "dev/a.md"))
	}
	if err := os.Remove(aside); err != nil {
		t.Fatal(err)
	}
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := storePage(pg, "main/a.md"); got != "" {
		t.Errorf("the start left main/a: %q", got)
	}
	if left := movedAcrossIntents(t, pg); len(left) != 0 {
		t.Errorf("intents %q after the start, want none", left)
	}
}

// A move across stores in a wiki that keeps no history is refused by
// the move's checks (historyAcrossRefused, so its dialog says it):
// a page's rename (CheckRename) and a folder's move (CheckFolderPages),
// RefusedConflict, before any question is put; within one store
// they still go ahead.
func TestMoveAcrossStoresWithoutHistoryRefusedByChecks(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n", "main/c": "# C\n"})
	pg.Cfg.Caps.History = false
	alice := access.AsUser("alice")
	_, _, pageErr := pg.CheckRename(alice, "main/c", "dev/c", "")
	_, folderErr := pg.CheckFolderPages(alice, "main/notes", "dev/notes", "")
	for name, err := range map[string]error{"page": pageErr, "folder": folderErr} {
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "keeps no history") {
			t.Errorf("%s moved across stores: %v, want refused as keeping no history", name, err)
		}
	}
	if _, _, err := pg.CheckRename(alice, "main/c", "main/d", yesTo(pg, alice, "main/c", "main/d")); err != nil {
		t.Errorf("a page renamed within main: %v", err)
	}
	if _, err := pg.CheckFolderPages(alice, "main/notes", "main/kept", folderYes(pg, alice, "main/notes", "main/kept")); err != nil {
		t.Errorf("a folder moved within main: %v", err)
	}
}
