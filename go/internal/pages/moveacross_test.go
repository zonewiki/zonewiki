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
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"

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

// movedAcrossIntents: the records in the wiki's .zone/sequences.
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
// re-pointed, and one in a third store; who watches it watches it there;
// main's commit says it came in, dev's that it left, each
// naming its own store's name alone.
func TestMovePageAcrossStores(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n\n![p](/spaces/dev/_assets/p.png)\n", "main/c": "# C\n\n[[/dev/a]]\n", "~/alice/journal/j": "# J\n\n[[/dev/a]]\n"})
	accesstest.PutFile(t, pg.Access, "dev/_assets/p.png", []byte("png"))
	pg.ChangeWatches("alice", func(w *shared.Watched) bool { w.Watch = map[string]int64{"dev/a": 1}; return true })
	if err := movedAcrossRename(t, pg, "dev/a", "main/a"); err != nil {
		t.Fatal(err)
	}
	if got := slices.Collect(maps.Keys(pg.WatchesOf("alice").Watch)); !slices.Equal(got, []string{"main/a"}) {
		t.Errorf("alice watches %q, want main/a", got)
	}
	if got := accesstest.Text(pg.Access, "~/alice/journal/j.md"); !strings.Contains(got, "[[/main/a]]") {
		t.Errorf("a link in a third store holds %q, not re-pointed", got)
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

// A move that stopped (SequenceLanded.Stopped: the store's
// TestSequenceStopKeepsTheOldCopies) is answered with why and what to do, a
// name told only to who sees where it lies; one that didn't stop with nothing.
func TestMoveAcrossStoresInBothNamesWhatItsMoverSees(t *testing.T) {
	const old = "~/alice/home/notes/n"
	pg := movedAcrossWiki(t, map[string]string{old: "# N\n"})
	across := pg.movedAcross(false, old, "dev/n")
	for user, lead := range map[string]string{
		"alice": "the page is at both “" + old + "” and “dev/n”, as ",
		"bob":   "the page is at both its old place and its new place, as ",
	} {
		for why, rest := range map[storage.LeftWhy]string{storage.LeftUncommitted: "commit it; only then delete the old one", storage.LeftNewChanged: "the new copy was changed", storage.LeftOldChanged: "the old copy was changed", storage.LeftFailed: "a write failed"} {
			err := pg.inBoth(access.AsUser(user), store.SequenceLanded{ID: "m", Stopped: true, Why: why}, across)
			if !errors.Is(err, taskfiles.ErrInBoth) || pagefiles.WrittenAnyway(err) || !strings.Contains(err.Error(), lead) || !strings.Contains(err.Error(), rest) {
				t.Errorf("%s, %s: %v", user, why, err)
			}
		}
	}
	if err := pg.inBoth(access.AsUser("alice"), store.SequenceLanded{ID: "m"}, across); err != nil {
		t.Errorf("not stopped: %v, want nil", err)
	}
}

// movedAcrossDoor: a door that moves the page at to dev, move as alice does it.
type movedAcrossDoor struct {
	at   string
	move func(pg *Pages) error
}

// movedAcrossOld: alice's page, in a folder, that movedAcrossDoors move.
const movedAcrossOld = "~/alice/home/notes/n"

// movedAcrossDoors: the doors of pages that move between stores, by name.
func movedAcrossDoors() map[string]movedAcrossDoor {
	alice := access.AsUser("alice")
	return map[string]movedAcrossDoor{
		"a page": {movedAcrossOld, func(pg *Pages) error {
			yes := yesTo(pg, alice, movedAcrossOld, "dev/n")
			return movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
				_, _, err := pg.RenamePageOp(ph, alice, movedAcrossOld, "dev/n", "", yes)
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
	}
}

// A page moved, a folder, a note filed or appended, whose new copy isn't
// committed: the answer is that it is in both places, never that it is saved;
// so too with a
// task's link re-pointed in the move's landing, whose file is in place (Filed
// is told of the task).
func TestMoveAcrossStoresUncommittedIsInBoth(t *testing.T) {
	const old = movedAcrossOld
	for name, c := range movedAcrossDoors() {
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
			pg.ChangeWatches("alice", func(w *shared.Watched) bool {
				w.Watch = map[string]int64{old: 1, noteAcrossNote: 1}
				return true
			})
			if err := c.move(pg); !errors.Is(err, taskfiles.ErrInBoth) || pagefiles.WrittenAnyway(err) || !strings.Contains(err.Error(), "“"+c.at+"”") || !strings.Contains(err.Error(), "couldn't be committed") {
				t.Errorf("answers %v, want that it is in both places, not committed", err)
			}
			if got := slices.Sorted(maps.Keys(pg.WatchesOf("alice").Watch)); !slices.Equal(got, slices.Sorted(slices.Values([]string{old, noteAcrossNote}))) {
				t.Errorf("alice watches %q, want the originals", got)
			}
			if !told["t"] {
				t.Errorf("Filed is told of %v, want the task whose link was re-pointed", told)
			}
		})
	}
}

// Each of those doors is refused, nothing written, where dev's git ignores a
// file it would put there, and names that file.
func TestMoveAcrossStoresNamesTheIgnoredFile(t *testing.T) {
	for name, ignored := range map[string]string{"a page": "dev/n.md", "a folder": "dev/notes/n.md", "a note filed": "dev/idea.md", "a note appended": "dev/_assets/p.png"} {
		t.Run(name, func(t *testing.T) {
			pg := movedAcrossWiki(t, map[string]string{movedAcrossOld: "# N\n", noteAcrossNote: "# Idea\n\n![p](/spaces/~alice/_assets/p.png)\n"})
			accesstest.PutFile(t, pg.Access, "~/alice/home/_assets/p.png", []byte("png"))
			accesstest.PutFile(t, pg.Access, "dev/.gitignore", []byte(path.Base(ignored)+"\n"))
			was := accesstest.Text(pg.Access, "dev/x.md")
			c := movedAcrossDoors()[name]
			err := c.move(pg)
			if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "a .gitignore names “"+ignored+"”") {
				t.Errorf("answers %v, want a refusal that names %s", err, ignored)
			}
			if _, serr := os.Lstat(filepath.Join(pg.Cfg.Data, filepath.FromSlash(ignored))); !errors.Is(serr, os.ErrNotExist) || accesstest.Text(pg.Access, c.at+".md") == "" && name != "a folder" || accesstest.Text(pg.Access, "dev/x.md") != was {
				t.Errorf("something is written: %s %v", ignored, serr)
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
// main, before dev's loss (a kill).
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
// gain on, whatever comes after. At its old place it stays for good, and the
// answer says so, killed,
// changed by a hand or where taking it away failed: no record is kept, a start
// changes nothing, and it may be moved as any page, as may another.
func TestMovesAcrossStoresHitBetweenPartsThenStart(t *testing.T) {
	const moved, byHand, other = "# A\n", "# A by hand\n", "# O\n"
	kinds := []struct {
		name       string
		slug, page string // what is moved, in its space; the page looked at in it
		move       func(pg *Pages, from, to string) error
	}{
		{"a page", "a", "", movedAcrossWaitsRename},
		{"a folder", "notes", "/n", movedAcrossWaitsFolder},
	}
	hits := []struct {
		name    string
		at      func(t *testing.T, pg *Pages, old string) error // old: the old copy's file
		says    string                                          // the reason in its answer; "": killed, none
		oldText string                                          // the old copy after it
	}{
		{name: "a kill", oldText: moved,
			at: func(*testing.T, *Pages, string) error { return errors.New("killed") }}, // stands for the process ended
		{name: "the old copy changed by hand", says: "as the old copy was changed meanwhile", oldText: byHand,
			at: func(t *testing.T, pg *Pages, old string) error {
				accesstest.PutFile(t, pg.Access, old, []byte(byHand))
				return nil
			}},
		{name: "a removal that fails", says: "as a write failed", oldText: moved,
			at: func(_ *testing.T, pg *Pages, _ string) error { // the folder it sets the file aside in can't be made
				return errors.Join(os.RemoveAll(pg.StatePath("aside")), os.WriteFile(pg.StatePath("aside"), nil, 0o600))
			}},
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
						holds := func(when string, want map[string]string) {
							t.Helper()
							for at, text := range want {
								if got := accesstest.Text(pg.Access, at+k.page+".md"); got != text {
									t.Errorf("%s: %s holds %q, want %q", when, at+k.page, got, text)
								}
							}
							if open := movedAcrossIntents(t, pg); len(open) != 0 {
								t.Errorf("%s: records %q, want none", when, open)
							}
						}
						pg.Steps = func(step store.Step, _ store.Landing) error {
							if step != store.StepPart {
								return nil
							}
							pg.Steps = nil
							return hit.at(t, pg, old+k.page+".md")
						}
						err := k.move(pg, old, now)
						if want := "“" + old + "” and “" + now + "”, " + hit.says; err == nil || errors.Is(err, taskfiles.ErrInBoth) != (hit.says != "") || hit.says != "" && !strings.Contains(err.Error(), want) {
							t.Fatalf("the move answers %v, want in both places %s", err, want)
						}
						pg.Steps = nil
						_ = os.Remove(pg.StatePath("aside")) // no longer in the way
						holds("after the move", map[string]string{old: hit.oldText, now: moved})
						after := map[string]string{old: hit.oldText, now: moved, second: ""}
						if again != "nowhere" {
							if err := k.move(pg, old, second); err != nil {
								t.Errorf("the second move: %v", err)
							}
							after = map[string]string{old: "", now: moved, second: hit.oldText}
						}
						if err := k.move(pg, otherOld, otherNow); err != nil {
							t.Errorf("another move out of %s: %v", from, err)
						}
						after[otherOld], after[otherNow] = "", other
						holds("after another move", after)
						if err := pg.DropSequences(); err != nil {
							t.Fatal(err)
						}
						holds("after the start", after)
					})
				}
			}
		}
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
