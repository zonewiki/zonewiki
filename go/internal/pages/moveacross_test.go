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
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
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
	accesstest.Groups(t, pg.Access, nil, "alice:dev", "bob")
	movesHistoryOn(t, pg)
	accesstest.WriteSpace(t, pg.Access, "later", "members = alice:owns\n") // its store made with it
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
	accesstest.PutFile(t, pg.Access, "dev/_assets/p.png", []byte("png"))
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, "main/a.md"); !strings.Contains(got, "# A") || !strings.Contains(got, "](/_assets/p.png)") {
		t.Errorf("main/a holds %q, want the page with its upload pointed into main", got)
	}
	if got := accesstest.Text(pg.Access, "dev/a.md"); got != "" {
		t.Errorf("dev/a is still there: %q", got)
	}
	if b, err := os.ReadFile(filepath.Join(pg.Cfg.Data, "main", "_assets", "p.png")); err != nil || string(b) != "png" {
		t.Errorf("the upload not copied into main: %q, %v", b, err)
	}
	if got := accesstest.Text(pg.Access, "main/c.md"); !strings.Contains(got, "[[/main/a]]") {
		t.Errorf("main/c holds %q, its link not re-pointed", got)
	}
	movedAcrossSaid(t, pg, "dev", "main", commitwords.PageMovedAway.Words("dev/a"), commitwords.PageMovedHere.Words("main/a"))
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
		if accesstest.Text(pg.Access, "dev/notes/"+n+".md") == "" {
			t.Errorf("dev/notes/%s not there", n)
		}
		if got := accesstest.Text(pg.Access, "main/notes/"+n+".md"); got != "" {
			t.Errorf("main/notes/%s is still there: %q", n, got)
		}
	}
	movedAcrossSaid(t, pg, "main", "dev", commitwords.FolderMovedAway.Words("main/notes"), commitwords.FolderMovedHere.Words("dev/notes"))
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

// A page moved, a folder, a note filed or appended, whose new copy isn't
// committed and whose old one waits for the next start: the answer is the
// failed commit and, beside it, where the old copy still is; so too with a
// task's link re-pointed in the move's landing, whose file is in place (Filed
// is told of the task).
func TestMoveAcrossStoresUncommittedSaysTheOldCopyToo(t *testing.T) {
	const old = "~/alice/home/notes/n"
	alice := access.AsUser("alice")
	for name, c := range map[string]struct {
		at   string
		move func(pg *Pages) error
	}{
		"a page": {old, func(pg *Pages) error {
			yes := yesTo(pg, alice, old, "dev/n")
			return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
				_, _, err := pg.RenamePageOp(ph, alice, old, "dev/n", "", yes)
				return err
			})
		}},
		"a folder": {"~/alice/home/notes", func(pg *Pages) error {
			yes := folderYes(pg, alice, "~/alice/home/notes", "dev/notes")
			return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
				_, _, _, err := pg.MoveFolderOp(ph, alice, "~/alice/home/notes", "dev/notes", "", yes)
				return err
			})
		}},
		"a note filed": {noteAcrossNote, func(pg *Pages) error {
			_, err := noteAcrossFile(pg, noteAcrossNote, "dev", "idea")
			return err
		}},
		"a note appended": {noteAcrossNote, func(pg *Pages) error {
			return noteAcrossAppend(pg, noteAcrossNote, "dev/x", noteAcrossAppendYes(pg, alice, noteAcrossNote, "dev/x", "Idea"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			pg := movedAcrossWiki(t, map[string]string{old: "# N\n", noteAcrossNote: "# Idea\n"})
			accesstest.ByHandAt(t, pg.Access, filepath.Join(pg.Cfg.Data, "dev/_tasks/tasks.json"), `[{"id": "t", "title": "T", "description": "[[/`+old+`]] [[/`+noteAcrossNote+`]]", "created_at": "2026-01-02T10:00:00"}]`)
			told := map[string]bool{}
			pg.TaskFiles.CatchUp = nil // the test's own write is no one's to commit first
			pg.TaskFiles.Filed = func(ids map[string]bool) { maps.Copy(told, ids) }
			branchlocktest.Lock(t, filepath.Join(pg.Cfg.Data, "dev"))
			pg.Steps = func(step store.Step, _ store.Landing) error {
				if step != store.StepPart {
					return nil
				}
				pg.Steps = nil
				return errors.Join(os.RemoveAll(pg.StatePath("aside")), os.WriteFile(pg.StatePath("aside"), nil, 0o600))
			}
			note, err := Partly(c.move(pg))
			if !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) || errors.As(err, new(*LinksLeft)) {
				t.Errorf("answers %v, want not committed", err)
			}
			if !strings.Contains(note, "its old copy at “"+c.at+"” is taken away at Zonewiki's next start") {
				t.Errorf("the note is %q, want it to say the old copy", note)
			}
			if !told["t"] {
				t.Errorf("Filed is told of %v, want the task whose link was re-pointed", told)
			}
		})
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
			at: func(t *testing.T, pg *Pages, old string) error {
				accesstest.PutFile(t, pg.Access, old, []byte(byHand))
				return nil
			},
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
					then := "then to " + string(again)
					if again == "nowhere" {
						then = "no second move"
					}
					t.Run(fmt.Sprintf("%s from %s to %s, %s, %s", k.name, from, to, hit.name, then), func(t *testing.T) {
						old, now, second := from+"/"+k.slug, to+"/"+k.slug, string(again)+"/again"
						otherOld, otherNow := from+"/other", to+"/other"
						pg := movedAcrossWiki(t, map[string]string{old + k.page: moved, otherOld + k.page: other})
						holds := func(when string, intents int, want map[string]string) {
							t.Helper()
							for at, text := range want {
								if got := accesstest.Text(pg.Access, at+k.page+".md"); got != text {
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
							t.Fatalf("the move answers %v, want it stopped: %t", err, hit.fails)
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
						} else if err := k.move(pg, otherOld, otherNow); !errors.Is(err, ErrMoveWaitsForStart) {
							t.Errorf("another move out of %s while a loss is pending: %v, want it refused until the start", from, err)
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
						movedAcrossSaid(t, pg, way[0], way[1], k.away.Words(old), k.here.Words(now))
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
	accesstest.PutFile(t, pg.Access, "dev/_assets/p.png", []byte("png"))
	accesstest.PutFile(t, pg.Access, "main/_assets/p.png", []byte("png"))
	accesstest.PutFile(t, pg.Access, "main/_assets/q.png", []byte("other"))
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	un, err := pg.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Under("main/_assets")})
	if err != nil || len(un) != 1 || !strings.HasSuffix(un[0].Rel, "_assets/q.png") {
		t.Errorf("uncommitted in main: %+v, %v; want q.png alone", un, err)
	}
}
