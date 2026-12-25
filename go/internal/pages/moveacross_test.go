package pages

// A page or a folder moved between spaces kept in different stores
// lands as a sequence (store.LandSequence): the store it enters gains
// it in one commit, the store it leaves loses it in another, both with
// one Zone-Move trailer, each naming its own store's names alone
// (docs/spec/spaces.md, Moving a page to another space).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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

// A page that shows an upload, moved into the space later, made since the
// pages were opened: the move copies the upload's bytes; no intent is left.
func TestMoveAcrossStoresIntoANewSpaceTakesItsUpload(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store")
	}
	pg := testPages(t, map[string]string{"dev/shows": "# Shows\n\n![m](/spaces/dev/_assets/map.png)\n"})
	withGroups(t, pg, nil, "alice:dev", "bob")
	movesHistoryOn(t, pg)
	writeSpace(t, pg, "later", "members = alice:owns\n") // its store made with it
	at := func(rel string) string { return filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)) }
	if err := os.MkdirAll(at("dev/_assets"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at("dev/_assets/map.png"), []byte("the map"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := movedAcrossRename(t, pg, "dev/shows", "later/shows"); err != nil {
		t.Fatalf("the move into a new space: %v", err)
	}
	if b, err := os.ReadFile(at("later/shows.md")); err != nil || !strings.Contains(string(b), "/later/") {
		t.Errorf("the page moved: %q, %v", b, err)
	}
	if b, err := os.ReadFile(at("later/_assets/map.png")); err != nil || string(b) != "the map" {
		t.Errorf("the copy: %q, %v", b, err)
	}
	if _, err := os.Lstat(at("dev/shows.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the page at its old place: %v", err)
	}
	if left := movedAcrossIntents(t, pg); len(left) != 0 {
		t.Errorf("intents left: %q", left)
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
// a page's rename (CheckRename) and a folder's move (checkFolderPages),
// RefusedConflict, before any question is put; within one store
// they still go ahead.
func TestMoveAcrossStoresWithoutHistoryRefusedByChecks(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n", "main/c": "# C\n"})
	pg.Cfg.Caps.History = false
	alice := access.AsUser("alice")
	_, _, pageErr := pg.CheckRename(alice, "main/c", "dev/c", "")
	_, folderErr := pg.checkFolderPages(alice, "main/notes", "dev/notes", "")
	for name, err := range map[string]error{"page": pageErr, "folder": folderErr} {
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "keeps no history") {
			t.Errorf("%s moved across stores: %v, want refused as keeping no history", name, err)
		}
	}
	if _, _, err := pg.CheckRename(alice, "main/c", "main/d", yesTo(pg, alice, "main/c", "main/d")); err != nil {
		t.Errorf("a page renamed within main: %v", err)
	}
	if _, err := pg.checkFolderPages(alice, "main/notes", "main/kept", folderYes(pg, alice, "main/notes", "main/kept")); err != nil {
		t.Errorf("a folder moved within main: %v", err)
	}
}

// movedAcrossWaitsLocked: do under the page writes' lock, taken for it
// alone, as a door takes it (HoldPages holds it to the test's end).
func movedAcrossWaitsLocked(pg *Pages, do func(ph shared.PagesHeld) error) error {
	var err error
	pg.WithPagesLocked(func(ph shared.PagesHeld) { err = do(ph) })
	return err
}

// movedAcrossWaitsRename: alice's rename of slug to newSlug, as
// movedAcrossRename, under movedAcrossWaitsLocked.
func movedAcrossWaitsRename(pg *Pages, slug, newSlug string) error {
	alice := access.AsUser("alice")
	return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		_, _, err := pg.RenamePageOp(ph, alice, slug, newSlug, "", yesTo(pg, alice, slug, newSlug))
		return err
	})
}

// movedAcrossWaitsStopped: the move first stopped after its gain in
// main, before dev's loss (a kill), dev's loss pending for the start.
func movedAcrossWaitsStopped(t *testing.T, pg *Pages, first func() error) {
	t.Helper()
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := first(); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	pg.Steps = nil
}

// movedAcrossWaitsRefused: again, a move out of dev while its loss is
// pending, refused in the fixed words, nothing written in main or dev.
func movedAcrossWaitsRefused(t *testing.T, pg *Pages, again func() error) {
	t.Helper()
	heads := []string{movedAcrossHead(t, pg, "main"), movedAcrossHead(t, pg, "dev")}
	if err := again(); !errors.Is(err, ErrMoveWaitsForStart) || err.Error() != msgMoveWaitsForStart.With().String() {
		t.Errorf("a move out of dev before the start answers %v, want %q", err, msgMoveWaitsForStart)
	}
	if movedAcrossHead(t, pg, "main") != heads[0] || movedAcrossHead(t, pg, "dev") != heads[1] {
		t.Error("the refused move committed")
	}
	if err := pg.FinishSequences(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// A page moved out of dev into main while dev's loss of an earlier
// move of it is pending (stopped before it) is refused, nothing
// written: main has the page once after the start, and a move out of
// dev then lands.
func TestMoveAcrossStoresWaitsForAPendingLoss(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	movedAcrossWaitsStopped(t, pg, func() error { return movedAcrossWaitsRename(pg, "dev/a", "main/a") })
	movedAcrossWaitsRefused(t, pg, func() error { return movedAcrossWaitsRename(pg, "dev/a", "main/a2") })
	if storePage(pg, "main/a.md") == "" || storePage(pg, "main/a2.md") != "" || storePage(pg, "dev/a.md") != "" {
		t.Errorf("after the start main/a %q, main/a2 %q, dev/a %q: want main/a alone", storePage(pg, "main/a.md"), storePage(pg, "main/a2.md"), storePage(pg, "dev/a.md"))
	}
	if err := movedAcrossWaitsRename(pg, "dev/x", "main/x2"); err != nil || storePage(pg, "main/x2.md") == "" {
		t.Errorf("a move out of dev after the start: %v", err)
	}
}

// The same of a folder moved out of dev into main.
func TestMoveFolderAcrossStoresWaitsForAPendingLoss(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/notes/n": "# N\n", "dev/later/l": "# L\n"})
	alice := access.AsUser("alice")
	move := func(from, to string) error {
		return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
			_, _, _, err := pg.MoveFolderOp(ph, alice, from, to, "", folderYes(pg, alice, from, to))
			return err
		})
	}
	movedAcrossWaitsStopped(t, pg, func() error { return move("dev/notes", "main/notes") })
	movedAcrossWaitsRefused(t, pg, func() error { return move("dev/notes", "main/notes2") })
	if storePage(pg, "main/notes/n.md") == "" || storePage(pg, "main/notes2/n.md") != "" || storePage(pg, "dev/notes/n.md") != "" {
		t.Errorf("after the start main/notes/n %q, main/notes2/n %q, dev/notes/n %q: want main/notes/n alone",
			storePage(pg, "main/notes/n.md"), storePage(pg, "main/notes2/n.md"), storePage(pg, "dev/notes/n.md"))
	}
	if err := move("dev/later", "main/later"); err != nil || storePage(pg, "main/later/l.md") == "" {
		t.Errorf("a folder move out of dev after the start: %v", err)
	}
}

// Inside dev, while its loss of dev/a is pending, a rename of dev/a is
// refused in the same words, nothing written, so the page can't stay in
// dev and main both.
func TestMoveAcrossStoresWaitsRenameInsideTheStore(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	movedAcrossWaitsStopped(t, pg, func() error { return movedAcrossWaitsRename(pg, "dev/a", "main/a") })
	movedAcrossWaitsRefused(t, pg, func() error { return movedAcrossWaitsRename(pg, "dev/a", "dev/a2") })
	if storePage(pg, "main/a.md") == "" || storePage(pg, "dev/a2.md") != "" || storePage(pg, "dev/a.md") != "" {
		t.Errorf("after the start main/a %q, dev/a2 %q, dev/a %q: want main/a alone", storePage(pg, "main/a.md"), storePage(pg, "dev/a2.md"), storePage(pg, "dev/a.md"))
	}
}

// A move whose old copy was left (changed by hand between the parts:
// kept, for an admin) holds back a move of that old copy out of its
// store, in its own words, nothing written; another page of that store
// moves.
func TestMoveAcrossStoresWaitsForALeftCopy(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	pg.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			pg.Steps = nil
			return os.WriteFile(filepath.Join(pg.Cfg.Data, "dev", "a.md"), []byte("# A by hand\n"), 0o600)
		}
		return nil
	}
	if _, err := Partly(movedAcrossWaitsRename(pg, "dev/a", "main/a")); err != nil {
		t.Fatal(err)
	}
	head := movedAcrossHead(t, pg, "main")
	if err := movedAcrossWaitsRename(pg, "dev/a", "main/a2"); !errors.Is(err, ErrMoveCopiesLeft) || err.Error() != msgMoveCopiesLeft.With(msgMoveCopyAt.With("dev/a").String()).String() {
		t.Errorf("a move of the old copy left in dev answers %v, want it named", err)
	} else if !strings.Contains(err.Error(), "Carry its change over to the new copy before you remove it") {
		t.Errorf("%q tells to remove the only copy of the edit", err)
	}
	// dev/a's edit by hand is saved first, as before any rename; nothing moves
	if movedAcrossHead(t, pg, "main") != head || storePage(pg, "main/a2.md") != "" || storePage(pg, "dev/a.md") != "# A by hand\n" {
		t.Error("the refused move moved something")
	}
	if err := movedAcrossWaitsRename(pg, "dev/x", "main/x2"); err != nil || storePage(pg, "main/x2.md") == "" {
		t.Errorf("a move of another page out of dev: %v", err)
	}
}

// movedAcrossWaitsFolder: alice's move of folder to newFolder, as
// movedAcrossWaitsRename.
func movedAcrossWaitsFolder(pg *Pages, folder, newFolder string) error {
	alice := access.AsUser("alice")
	return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		_, _, _, err := pg.MoveFolderOp(ph, alice, folder, newFolder, "", folderYes(pg, alice, folder, newFolder))
		return err
	})
}

// A page or a folder moved to another store, its move hit after its gain
// landed, before its loss; then the old copy moved again, out of its store
// or inside it, or not; then a start. What was moved is in its new place from the
// gain on, whatever comes after. At its old place it stays while its loss
// is pending, which the start lands, or for good where a hand changed it
// there, with the hand's text; so long the second move is refused, saying
// why, nothing written. Another page moves out of that store once nothing
// is pending in it.
func TestMovesAcrossStoresHitBetweenPartsThenStart(t *testing.T) {
	const moved, byHand, other = "# A\n", "# A by hand\n", "# O\n"
	kinds := []struct {
		name       string
		slug, page string // what is moved, in its space; the page looked at in it
		move       func(pg *Pages, from, to string) error
		away, here commitwords.Word
	}{
		{"a page", "a", "", movedAcrossWaitsRename, commitwords.PageMovedAway, commitwords.PageMovedHere},
		{"a folder", "notes", "/n", movedAcrossWaitsFolder, commitwords.FolderMovedAway, commitwords.FolderMovedHere},
	}
	hits := []struct {
		name    string
		at      func(t *testing.T, pg *Pages, old string) error // old: the old copy's file
		fails   bool                                            // the move answers an error
		note    string                                          // what its answer says, %s the old name
		oldText string                                          // the old copy after it
		left    bool                                            // the start leaves the old copy
		refused error                                           // the second move
		says    func(old string) string                         // its whole words, old the old page
	}{
		{name: "a kill", fails: true, oldText: moved, refused: ErrMoveWaitsForStart,
			at:   func(*testing.T, *Pages, string) error { return errors.New("killed") }, // stands for the process ended
			says: func(string) string { return msgMoveWaitsForStart.With().String() }},
		{name: "the old copy changed by hand", note: "old copy is still at “%s”", oldText: byHand, left: true, refused: ErrMoveCopiesLeft,
			at: func(t *testing.T, pg *Pages, old string) error { putFile(t, pg, old, []byte(byHand)); return nil },
			says: func(old string) string {
				return msgMoveCopiesLeft.With(msgMoveCopyAt.With(old).String()).String()
			}},
		{name: "a removal that fails", note: "old copy at “%s” is taken away at Zonewiki's next start", oldText: moved, refused: ErrMoveWaitsForStart,
			at: func(_ *testing.T, pg *Pages, _ string) error { // the folder it sets the file aside in can't be made
				return errors.Join(os.RemoveAll(pg.StatePath("aside")), os.WriteFile(pg.StatePath("aside"), nil, 0o600))
			},
			says: func(string) string { return msgMoveWaitsForStart.With().String() }},
	}
	for _, k := range kinds {
		for _, hit := range hits {
			for _, way := range [][2]storage.StoreKey{{"main", "dev"}, {"dev", "main"}} {
				for _, again := range []storage.StoreKey{"nowhere", way[0], way[1]} { // nowhere: no second move
					from, to := string(way[0]), string(way[1])
					t.Run(fmt.Sprintf("%s from %s to %s, %s, then to %s", k.name, from, to, hit.name, again), func(t *testing.T) {
						old, now, second := from+"/"+k.slug, to+"/"+k.slug, string(again)+"/again"
						otherOld, otherNow := from+"/other", to+"/other"
						pg := movedAcrossWiki(t, map[string]string{old + k.page: moved, otherOld + k.page: other})
						holds := func(when string, intents int, want map[string]string) {
							t.Helper()
							for at, text := range want {
								if got := storePage(pg, at+k.page+".md"); got != text {
									t.Errorf("%s: %s holds %q, want %q", when, at+k.page, got, text)
								}
							}
							if open := movedAcrossIntents(t, pg); len(open) != intents {
								t.Errorf("%s: intents %q, want %d", when, open, intents)
							}
						}
						moveOther := func(when string, intents int) {
							t.Helper()
							if err := k.move(pg, otherOld, otherNow); err != nil {
								t.Errorf("%s: another move out of %s: %v", when, from, err)
							}
							holds(when+" and another move", intents, map[string]string{otherOld: "", otherNow: other})
						}

						pg.Steps = func(step store.Step, _ store.Landing) error {
							if step != store.StepPart {
								return nil
							}
							pg.Steps = nil
							return hit.at(t, pg, old+k.page+".md")
						}
						note, err := Partly(k.move(pg, old, now))
						if (err != nil) != hit.fails {
							t.Fatalf("the move answers %v, want an error: %t", err, hit.fails)
						}
						if want := strings.ReplaceAll(hit.note, "%s", old); !strings.Contains(note, want) {
							t.Errorf("the move's note is %q, want it to say %q", note, want)
						}
						pg.Steps = nil
						holds("after the move", 1, map[string]string{old: hit.oldText, now: moved})

						if again != "nowhere" {
							heads := [2]string{movedAcrossHead(t, pg, way[0]), movedAcrossHead(t, pg, way[1])}
							err = k.move(pg, old, second)
							if want := hit.says(old + k.page); !errors.Is(err, hit.refused) || err.Error() != want {
								t.Errorf("the second move answers %v, want %q", err, want)
							} else if hit.left && !strings.Contains(want, "Carry its change over to the new copy before you remove it") {
								t.Errorf("%q tells to remove the only copy of the edit", want)
							}
							holds("after the second move", 1, map[string]string{old: hit.oldText, now: moved, second: ""})
							// a hand's change at the old place is saved first, as before any move
							if movedAcrossHead(t, pg, way[1]) != heads[1] || !hit.left && movedAcrossHead(t, pg, way[0]) != heads[0] {
								t.Error("the refused second move committed")
							}
						}
						if hit.left {
							moveOther("before the start", 1)
						}

						_ = os.Remove(pg.StatePath("aside")) // no longer in the way
						if err := pg.FinishSequences(t.Context()); err != nil {
							t.Fatal(err)
						}
						if hit.left {
							holds("after the start", 1, map[string]string{old: byHand, now: moved, second: ""})
							return
						}
						holds("after the start", 0, map[string]string{old: "", now: moved, second: ""})
						movedAcrossSaid(t, pg, way[0], way[1], k.away.Say(old), k.here.Say(now))
						moveOther("after the start", 0)
					})
				}
			}
		}
	}
}

// A move refused as it would move an old copy left behind a new copy
// not landed whole names the copy and tells to check the new copy
// first; the refusal is ErrMoveCopiesNotWhole to a door.
func TestMoveAcrossWaitsNamesACopyNotWhole(t *testing.T) {
	err := moveWaits(fmt.Errorf("refused: %w", &storage.LeftCopyError{Rel: "dev/a.md", NotWhole: true}))
	if !errors.Is(err, ErrMoveCopiesNotWhole) || errors.Is(err, ErrMoveCopiesLeft) || err.Error() != msgMoveCopiesNotWhole.With(msgMoveCopyAt.With("dev/a").String()).String() {
		t.Errorf("moveWaits answers %v, want the copy dev/a named, not whole", err)
	}
	var l *LinksLeft
	if !errors.As(oldCopiesKept(store.SequenceLanded{ID: "x", Stopped: true}, "dev/a"), &l) || !l.oldNotWhole {
		t.Error("a move stopped by a failed write beside it isn't said not whole")
	}
}

// A move refused as it would move an old copy whose removal was taken back
// only in part says that taking it away failed, not that it changed.
func TestMoveAcrossWaitsNamesACopyTakenBack(t *testing.T) {
	err := moveWaits(fmt.Errorf("refused: %w", &storage.LeftCopyError{Rel: "dev/a.md", TakenBack: true}))
	if !errors.Is(err, ErrMoveCopiesTakenBack) || errors.Is(err, ErrMoveCopiesLeft) || err.Error() != msgMoveCopiesTakenBack.With(msgMoveCopyAt.With("dev/a").String()).String() {
		t.Errorf("moveWaits answers %v, want the copy dev/a named, taken back", err)
	}
}

// A copy of an upload that lies in the new space already, the same bytes
// in no version yet (a move cut off before left it), goes into the move's
// commit; a file there with other bytes stays uncommitted.
func TestMoveAcrossStoresCommitsTheCopyFoundThere(t *testing.T) {
	const shows = "# A\n\n![p](/spaces/dev/_assets/p.png)\n"
	pg := movedAcrossWiki(t, map[string]string{"dev/a": shows})
	putFile(t, pg, "dev/_assets/p.png", []byte("png"))
	putFile(t, pg, "main/_assets/p.png", []byte("png"))
	putFile(t, pg, "main/_assets/q.png", []byte("other"))
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	un, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Under("main/_assets")})
	if err != nil || len(un) != 1 || !strings.HasSuffix(un[0].Rel, "_assets/q.png") {
		t.Errorf("uncommitted in main: %+v, %v; want q.png alone", un, err)
	}
}
