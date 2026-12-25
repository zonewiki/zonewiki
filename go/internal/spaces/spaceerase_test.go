package spaces

// A closed space deleted for good (DeleteSpaceOp), and one a stop left
// finished at the start, on git and on SQLite: at every step the space is
// whole and closed or gone, and no list's name of it is ever shown.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// deleteStep: a step of a deletion a test stops at; git: git's alone.
type deleteStep struct {
	at  store.Step
	git bool
}

// deleteSteps: every step of a deletion, in their order.
var deleteSteps = []deleteStep{{stepEraseIntent, false}, {"erase-folder", false}, {"erase-list", true}, {stepEraseFile, false},
	{stepEraseTaken, false}, {stepEraseGone, false}, {stepErasePlaces, false}, {stepEraseClean, false}, {"erase-bytes", false}}

// errDeleteStop: a test's stop.
var errDeleteStop = errors.New("stopped by the test")

// deleteWiki: a wiki with the admin dana and the users alice and bob; and
// file, alice's made space shed or a private one of hers, closed, with a
// page and the list attic, in git's store or SQLite's.
func deleteWiki(t *testing.T, sqlite bool, file string) (wk *spacesTestWiki, folder string) {
	t.Helper()
	if sqlite && !storetest.KeptWhole() {
		wk = spacesOnSQLite(t)
	} else {
		wk = testSpaces(t, nil)
	}
	wk.Settings().Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}, "dana": {Name: "dana", Role: "admin"}}
	storetest.FileSettings(t, wk.Store.ConfigPath(), wk.Store.Settings())
	folder, text := file, "title = The shed\nmembers = alice:owns\n"
	if private, ok := strings.CutPrefix(file, "~"); ok {
		folder, text = "~/"+private, "title = Quillwort\n"
	}
	spacesWriteSpace(t, wk, file, text)
	spacesWriteSpace(t, wk, "yard", "title = Yard\nmembers = alice:owns, bob:writes\n")
	wk.PageStore() // opened before the first landing, after the stores are read again
	page, lists := "# Plan\n", `{"lists":[{"name":"attic"}]}`
	spacesSQLiteLand(t, wk, "alice", "yard/other.md", &page)
	spacesSQLiteLand(t, wk, "alice", folder+"/plan.md", &page)
	spacesSQLiteLand(t, wk, "alice", folder+"/_tasks/lists.json", &lists)
	spacesWriteSpace(t, wk, file, text+"ended = yes\n")
	return wk, folder
}

// onDeleteStores: run on git's store and on SQLite's.
func onDeleteStores(t *testing.T, run func(t *testing.T, sqlite bool)) {
	if !storetest.KeptWhole() { // else the suite runs on SQLite
		t.Run("git", func(t *testing.T) { run(t, false) })
	}
	t.Run("sqlite", func(t *testing.T) { run(t, true) })
}

// deleteSearch: the search's part of a deletion where a test has no search.
func deleteSearch(storage.StoreKey) error { return nil }

// deleteYes: file deleted for good by user, its question answered with yes.
func deleteYes(t *testing.T, wk *spacesTestWiki, user, file, typed string) (answer string, err error) {
	t.Helper()
	return deleteYesWith(t, wk, user, file, typed, deleteSearch)
}

// deleteYesWith: deleteYes with this part of the search.
func deleteYesWith(t *testing.T, wk *spacesTestWiki, user, file, typed string, search func(storage.StoreKey) error) (answer string, err error) {
	t.Helper()
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		if _, err = wk.DeleteSpaceOp(ph, access.AsUser(user), file, "", "", search); !errors.As(err, &ask) {
			return
		}
		answer, err = wk.DeleteSpaceOp(ph, access.AsUser(user), file, typed, ask.Digest(), search)
	})
	return answer, err
}

// deleteStart: what the next start does of it; its log.
func deleteStart(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	return deleteStartWith(t, wk, deleteSearch)
}

// deleteStartWith: deleteStart with this part of the search.
func deleteStartWith(t *testing.T, wk *spacesTestWiki, search func(storage.StoreKey) error) string {
	t.Helper()
	return plaintest.StderrOf(t, func() { wk.WithPagesLocked(func(ph shared.PagesHeld) { wk.FinishSpaceMove(ph, search) }) })
}

// deleteHides: whether a message naming the list attic is hidden from every
// user of the wiki.
func deleteHides(wk *spacesTestWiki) bool {
	for _, user := range []string{"alice", "bob", "dana"} {
		if strings.Contains(wk.HideCommitNames(access.AsUser(user), storage.VersionAt{}, "Rename #attic to x", nil), "attic") {
			return false
		}
	}
	return true
}

// deletePageThere: a page or a version of the space in folder is there.
func deletePageThere(t *testing.T, wk *spacesTestWiki, sqlite bool, folder string) bool {
	t.Helper()
	sqlite = sqlite || storetest.KeptWhole()
	there := false
	if err := wk.PageStore().Names(t.Context(), storage.Under(folder), func(string) bool { there = true; return true }); err != nil && sqlite {
		t.Fatal(err)
	}
	if sqlite {
		return there || wk.FolderHasHistory(folder)
	}
	_, err := os.Lstat(wk.Cfg.Data + "/" + folder)
	return err == nil
}

// deleteNewRepository: the space's folder is there and holds nothing but
// what a new repository does: its .gitignore, empty, and one commit.
func deleteNewRepository(t *testing.T, wk *spacesTestWiki, folder string) bool {
	t.Helper()
	in, err := os.ReadDir(wk.Cfg.Data + "/" + folder)
	if err != nil || len(in) != 2 || in[0].Name() != ".git" || in[1].Name() != place.StoreIgnoreFile {
		return false
	}
	return strings.TrimSpace(storetest.GitIn(t, wk.Store, folder, "rev-list", "--all", "--count").Stdout) == "1"
}

// deleteGone: t fails unless nothing is left of the space file but, for a
// made one, its tombstone and its one line in the log, and yard is whole.
func deleteGone(t *testing.T, wk *spacesTestWiki, sqlite bool, file, folder string) {
	t.Helper()
	if open, err := os.ReadDir(wk.StatePath("sequences")); err != nil || len(open) > 0 {
		t.Errorf("left open: %v, %v", open, err)
	}
	if deletePageThere(t, wk, sqlite, folder) {
		t.Error("something of it is still there")
	}
	if _, listed, err := wk.RepoFirstCommit(storage.StoreKey(folder)); err != nil || listed {
		t.Errorf("on the list of the repositories: %v, %v", listed, err)
	}
	b, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, file))
	log, _ := os.ReadFile(wk.StatePath(people.SpacesLogName))
	if file == "shed" {
		if string(b) != "ended = erased\nlists = attic\n" || strings.Count(string(log), `"deleted":true`) != 1 {
			t.Errorf("its file: %q, %v; the log: %s", b, err, log)
		}
		if !deleteHides(wk) || !wk.SpaceNameTaken("shed") {
			t.Error("its list's name is shown, or its name is free")
		}
	} else if !errors.Is(err, os.ErrNotExist) || strings.Contains(string(log), "journal") {
		t.Errorf("its file: %q, %v; the log: %s", b, err, log)
	}
	if page, err := spacesPageText(t, wk, "yard/other"); err != nil || page != "# Plan\n" {
		t.Errorf("another space's page: %q, %v", page, err)
	}
}

// A stop after any step: before its folder or rows go the space is whole
// and closed, afterwards it is gone, never half; Reopen is refused, a made
// one's list's name is hidden at every step, and the next start finishes
// it, once.
func TestADeletionStoppedAnywhereIsFinishedAtTheStartOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, file := range []string{"shed", "~alice/journal"} {
			for _, step := range deleteSteps {
				if sqlite && step.git {
					continue
				}
				t.Run(fmt.Sprintf("%s %s", file, step.at), func(t *testing.T) {
					wk, folder := deleteWiki(t, sqlite, file)
					stop, stopped := true, false
					wk.Steps = func(at store.Step, _ store.Landing) error {
						if !strings.HasPrefix(string(at), "erase-") {
							return nil
						}
						if file == "shed" && !deleteHides(wk) {
							t.Errorf("at %s its list's name is shown", at)
						}
						if stop && at == step.at {
							stopped = true
							return errDeleteStop
						}
						return nil
					}
					calls := 0
					search := func(key storage.StoreKey) error {
						calls++
						deleteAtCall(t, wk, key, file, folder)
						return nil
					}
					answer, err := deleteYesWith(t, wk, "alice", file, folder[strings.LastIndex(folder, "/")+1:], search)
					late := slices.Contains([]store.Step{stepErasePlaces, stepEraseClean, "erase-bytes"}, step.at)
					if !stopped || late != (err == nil) || late && !strings.Contains(answer, "goes on with it at its next start") ||
						!late && !strings.Contains(err.Error(), "can't be undone, but a step failed") {
						t.Fatalf("stopped %v: %q, %v", stopped, answer, err)
					}
					if there := deletePageThere(t, wk, sqlite, folder); there != (step.at == stepEraseIntent) {
						t.Errorf("something of it there: %v", there)
					}
					if step.at != stepEraseIntent && slices.Contains(wk.HistoryKeys(), storage.StoreKey(folder)) {
						t.Error("its store is still in the table")
					}
					if file == "shed" && !deleteHides(wk) {
						t.Error("stopped, its list's name is shown")
					}
					if err := restoreLocked(wk, access.AsUser("alice"), file, ""); err == nil || errors.As(err, new(*shared.AskError)) {
						t.Errorf("reopened: %v", err)
					}
					stop = false
					if said := deleteStartWith(t, wk, search); !strings.Contains(said, "is finished") {
						t.Errorf("the start: %q", said)
					}
					want := 1
					if step.at == stepErasePlaces { // the stage is still gone: once more
						want = 2
					}
					if calls != want {
						t.Errorf("what other places keep dropped %d times, want %d", calls, want)
					}
					deleteGone(t, wk, sqlite, file, folder)
					if said := deleteStart(t, wk); said != "" {
						t.Errorf("the start after: %q", said)
					}
				})
			}
		}
	})
}

// A deletion 0.9.0 left open, whose intent may name folders an adopt of the
// space replaced, is finished by the start: the space goes, with every
// archive of its key, one the intent doesn't name too, and no other's. On
// git: 0.9.0's adopt was the git store's alone.
func TestADeletionOf090WithArchivesIsFinished(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("0.9.0 adopted nothing into a store that keeps the wiki whole")
	}
	const id = "0123456789abcdef"
	for file, c := range map[string]struct{ owner, archive string }{"shed": {"", "shed"}, "~alice/journal": {"alice", "~-alice-journal"}} {
		t.Run(file, func(t *testing.T) {
			wk, folder := deleteWiki(t, false, file)
			lists := `"attic"`
			if c.owner != "" {
				lists = ""
			}
			intent := fmt.Sprintf(`{"format": 2, "id": "%s", "kind": "space", "user": "alice", "at": "2026-12-20T10:00:00Z", "key": "%s", "direction": "erase",
				"erase": {"owner": "%s", "lists": [%s], "archives": ["%s-1790000000"]}, "stage": ""}`, id, folder, c.owner, lists, c.archive)
			archive := func(name string) string { return wk.StatePath("archive", "adopted", name) }
			own := []string{archive(c.archive + "-1790000000"), archive(c.archive + "-1790000001")}
			others := []string{archive("yard-1790000000"), archive(c.archive + "-old-1790000000"), archive("~-bob-journal-1790000000")}
			for _, dir := range append(slices.Clone(own), others...) {
				mustDo(t, os.MkdirAll(dir, 0o700))
				mustDo(t, os.WriteFile(dir+"/page.md", []byte("# Once\n"), 0o600))
			}
			mustDo(t, os.MkdirAll(wk.StatePath("sequences", id), 0o700))
			mustDo(t, os.WriteFile(wk.StatePath("sequences", id, "intent.json"), []byte(intent), 0o600))
			if said := deleteStart(t, wk); !strings.Contains(said, "is finished") {
				t.Errorf("the start: %q", said)
			}
			deleteGone(t, wk, false, file, folder)
			for _, dir := range own {
				if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
					t.Errorf("its archive %s: %v", dir, err)
				}
			}
			for _, dir := range others {
				if b, err := os.ReadFile(dir + "/page.md"); string(b) != "# Once\n" {
					t.Errorf("another space's archive %s: %q, %v", dir, b, err)
				}
			}
		})
	}
}

// deleteAtCall: t fails unless, as a deletion of the space file asks for the
// search's part of key, no lock but the page lock is held (eraseLocked has
// every other), and the space's file is in effect as it is left: a door that
// waits for the page lock finds no space there.
func deleteAtCall(t *testing.T, wk *spacesTestWiki, key storage.StoreKey, file, folder string) {
	t.Helper()
	if string(key) != folder {
		t.Errorf("asked to drop %s, want %s", key, folder)
	}
	had := make(chan error, 1)
	go func() {
		_, err := wk.eraseLocked(string(key), 0, func() (store.SpaceIntent, error) { return store.SpaceIntent{}, errDeleteStop })
		had <- err
	}()
	select {
	case err := <-had:
		if !errors.Is(err, errDeleteStop) {
			t.Errorf("the locks: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a lock beside the page lock is held")
	}
	if file == "shed" {
		if sp := wk.Settings().Spaces().Space("shed"); sp == nil || !sp.Erased {
			t.Errorf("its tombstone isn't in effect: %+v", sp)
		}
	} else if wk.Settings().Spaces().PrivateKept("alice", "journal") != nil {
		t.Error("its file is still in effect")
	}
}

// What other places keep of a space that can't be dropped keeps its deletion
// open at the stage gone, told as the space deleted and a rest left; at a
// start too, which finishes another deletion all the same. Mended, the next
// one finishes it.
func TestADeletionWhoseOtherPlacesFailGoesOnOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, folder := deleteWiki(t, sqlite, "shed")
		spacesWriteSpace(t, wk, "yard", "title = Yard\nmembers = alice:owns, bob:writes\nended = yes\n")
		fails := map[storage.StoreKey]bool{"shed": true, "yard": true}
		search := func(key storage.StoreKey) error {
			if fails[key] {
				return errDeleteStop
			}
			return nil
		}
		open := func() (keys []string) {
			intents, err := wk.OpenSpaceIntents()
			mustDo(t, err)
			for _, si := range intents {
				if keys = append(keys, string(si.Key)); si.Stage != store.SpaceStageGone {
					t.Errorf("%s waits at the stage %q", si.Key, si.Stage)
				}
			}
			slices.Sort(keys)
			return keys
		}
		for _, name := range []string{"shed", "yard"} {
			answer, err := deleteYesWith(t, wk, "alice", name, name, search)
			if err != nil || !strings.Contains(answer, "is deleted for good") || !strings.Contains(answer, "goes on with it at its next start") {
				t.Errorf("%s: %q, %v", name, answer, err)
			}
			if deletePageThere(t, wk, sqlite, name) {
				t.Errorf("%s: something of it is still there", name)
			}
		}
		if got := open(); !slices.Equal(got, []string{"shed", "yard"}) {
			t.Errorf("open: %q", got)
		}
		delete(fails, "yard")
		said := deleteStartWith(t, wk, search)
		if !strings.Contains(said, "the space shed (") || !strings.Contains(said, `waits, at the stage "gone": `+errDeleteStop.Error()) || !strings.Contains(said, "the space yard, left open by an earlier run, is finished") {
			t.Errorf("the log: %q", said)
		}
		if got := open(); !slices.Equal(got, []string{"shed"}) {
			t.Errorf("open after a start: %q", got)
		}
		if said := deleteStart(t, wk); !strings.Contains(said, "the space shed, left open by an earlier run, is finished") || len(open()) > 0 || deletePageThere(t, wk, sqlite, folder) {
			t.Errorf("mended: %q", said)
		}
	})
}

// Deleted in one go: asked first, the word typed, then gone; a private
// name is free again for its user, who starts with nothing.
func TestDeleteSpaceForGoodOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, file := range []string{"shed", "~alice/journal"} {
			wk, folder := deleteWiki(t, sqlite, file)
			name := folder[strings.LastIndex(folder, "/")+1:]
			if _, err := deleteYes(t, wk, "alice", file, "The shed"); err == nil || !strings.HasSuffix(err.Error(), "type "+name+".") {
				t.Errorf("%s, another word typed: %v", file, err)
			}
			if _, err := deleteYes(t, wk, "bob", file, name); err != refusal.ErrNotFound {
				t.Errorf("%s, by bob: %v", file, err)
			}
			if !deletePageThere(t, wk, sqlite, folder) {
				t.Fatalf("%s: gone too early", file)
			}
			answer, err := deleteYes(t, wk, "alice", file, name)
			if err != nil || !strings.HasSuffix(answer, " is deleted for good.") {
				t.Fatalf("%s: %q, %v", file, answer, err)
			}
			deleteGone(t, wk, sqlite, file, folder)
			if _, err := deleteYes(t, wk, "alice", file, name); err != refusal.ErrNotFound {
				t.Errorf("%s again: %v", file, err)
			}
			if file == "shed" {
				continue
			}
			wk.WithPagesLocked(func(ph shared.PagesHeld) {
				_, err = wk.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "New")
			})
			if err != nil || deletePageThere(t, wk, sqlite, folder) && sqlite {
				t.Errorf("made anew: %v", err)
			}
		}
	})
}

// A deleted space whose file is emptied afterwards gets no readers again: a
// list set by an admin or the host is refused, the file stays as it is and
// its list's name hidden. A living space's emptied file is mended.
func TestADeletedSpacesEmptiedFileTakesNoListOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, what := range []string{"members", "members, on host"} {
			wk, folder := deleteWiki(t, sqlite, "shed")
			if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err != nil {
				t.Fatal(err)
			}
			deleteGone(t, wk, sqlite, "shed", folder)
			for _, name := range []string{"shed", "yard"} {
				mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, name), nil, 0o600))
			}
			wk.TakeSpacesNow()
			want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName("shed"), people.MsgSpaceFileEmpty)
			if err := spaceGoneDo(spaceGoneOps(wk, "shed")[what]); err == nil || err.Error() != want.Error() {
				t.Errorf("%s: answered %v", what, err)
			}
			if b, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "shed")); err != nil || len(b) > 0 || !deleteHides(wk) {
				t.Errorf("%s: the file is %q, %v, or its list's name is shown", what, b, err)
			}
			if err := spaceGoneDo(spaceGoneOps(wk, "yard")[what]); err != nil {
				t.Errorf("%s, a living space: %v", what, err)
			}
		}
	})
}

// What isn't closed, the main space and a home of a user aren't there to
// delete, for an admin neither; an admin deletes another's closed one, told
// its name and owner alone, in the log too.
func TestWhoDeletesASpace(t *testing.T) {
	wk, _ := deleteWiki(t, false, "~alice/journal")
	spacesWriteSpace(t, wk, "~alice/open", "title = Foxglove\n")
	for _, file := range []string{"yard", "main", "~alice", "~alice/open", "~alice/home", "~nobody", "~", "~alice/", "nothere", "../x", "~../x"} {
		for _, user := range []string{"alice", "bob", "dana"} {
			if _, err := deleteYes(t, wk, user, file, "x"); err != refusal.ErrNotFound || wk.DeletesSpace(access.AsUser(user), file) {
				t.Errorf("%s by %s: %v", file, user, err)
			}
		}
	}
	for _, user := range []access.Asker{{Name: "dana", ReadOnly: true}, {Name: "alice", ReadOnly: true}, access.AsUser("bob")} {
		if wk.DeletesSpace(user, "~alice/journal") {
			t.Errorf("%+v deletes it", user)
		}
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.DeleteSpaceOp(ph, access.AsUser("dana"), "~alice/journal", "", "", deleteSearch)
		if err == nil || !strings.HasPrefix(err.Error(), "Delete the private space journal of alice for good? ") || strings.Contains(err.Error(), "Quillwort") {
			t.Errorf("dana is asked: %v", err)
		}
	})
	var answer string
	var err error
	said := plaintest.StderrOf(t, func() { answer, err = deleteYes(t, wk, "dana", "~alice/journal", "journal") })
	if err != nil || answer != "The private space journal of alice is deleted for good." || !strings.Contains(said, "dana deleted the space ~alice/journal for good") ||
		strings.Contains(said, "Quillwort") || strings.Contains(said, "attic") {
		t.Errorf("by dana: %q, %v; the log: %q", answer, err, said)
	}
}

// A removed user's private space, open too, and their home are an admin's
// to delete; not once the settings file has the user again; and a deletion
// begun is finished at the start though they are back, and though who asked
// for it is gone.
func TestARemovedUsersSpacesAreDeletedOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, file := range []string{"~alice/journal", "~alice"} {
			wk, _ := deleteWiki(t, sqlite, "~alice/journal")
			spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\n") // open
			page, folder, typed := "# Mine\n", "~/alice/journal", "journal"
			spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
			if file == "~alice" {
				folder, typed = "~/alice/home", "alice"
			}
			alice := wk.Settings().Users["alice"]
			delete(wk.Settings().Users, "alice")
			if wk.DeletesSpace(access.AsUser("bob"), file) || !wk.DeletesSpace(access.AsUser("dana"), file) {
				t.Fatalf("%s: bob %v, dana %v", file, wk.DeletesSpace(access.AsUser("bob"), file), wk.DeletesSpace(access.AsUser("dana"), file))
			}
			mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("alice")), 0o600))
			if _, err := deleteYes(t, wk, "dana", file, typed); !spacesRefusedWith(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "nothing changed") {
				t.Errorf("%s, alice in the file again: %v", file, err)
			}
			mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
			wk.Steps = func(at store.Step, _ store.Landing) error {
				if at == stepEraseIntent {
					return errDeleteStop
				}
				return nil
			}
			if _, err := deleteYes(t, wk, "dana", file, typed); err == nil || !deletePageThere(t, wk, sqlite, folder) {
				t.Fatalf("%s: %v", file, err)
			}
			wk.Steps = nil
			delete(wk.Settings().Users, "dana")
			wk.Settings().Users["alice"] = alice
			said := deleteStart(t, wk)
			back := file == "~alice" && !sqlite && !storetest.KeptWhole() && deleteNewRepository(t, wk, folder) // her new home
			if deletePageThere(t, wk, sqlite, folder) && !back || !strings.Contains(said, "is finished") {
				t.Errorf("%s after the start: %q", file, said)
			}
			if there, err := wk.SpaceFileThere("~alice/journal"); err != nil || there != (file == "~alice") {
				t.Errorf("%s: journal's file there: %v, %v", file, there, err)
			}
		}
	})
}

// A start that can't finish a deletion keeps it, says why and what waits,
// and holds its name; mended, the next one finishes it. Here the space's
// file is damaged, so its list's name can't be kept: it is hidden still.
func TestAStartThatCantFinishADeletionKeepsItOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, folder := deleteWiki(t, sqlite, "shed")
		wk.Steps = func(at store.Step, _ store.Landing) error {
			if at == "erase-folder" {
				return errDeleteStop
			}
			return nil
		}
		if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err == nil {
			t.Fatal("not stopped")
		}
		wk.Steps = nil
		path := wk.StatePath(people.SpaceFilesDir, "shed")
		mustDo(t, os.WriteFile(path, []byte("ended = perhaps\n"), 0o600))
		for range 2 {
			said := deleteStart(t, wk)
			if !strings.Contains(said, "the space shed") || !strings.Contains(said, "waits, at the stage \"\"") || !strings.Contains(said, "hidden from everyone") {
				t.Errorf("the log: %q", said)
			}
			if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageStart {
				t.Fatalf("not kept: %+v, %v", open, err)
			}
			if !deleteHides(wk) || !wk.SpaceNameTaken("shed") {
				t.Error("its list's name is shown, or its name is free")
			}
		}
		mustDo(t, os.WriteFile(path, []byte("ended = yes\n"), 0o600))
		deleteStart(t, wk)
		deleteGone(t, wk, sqlite, "shed", folder)
	})
}

// An intent of a made space that doesn't say its lists finishes nothing
// of its file: their names would be shown.
func TestADeletionThatDoesntSayItsListsWaits(t *testing.T) {
	wk, _ := deleteWiki(t, false, "shed")
	_, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "alice", Key: "shed", Direction: store.SpaceErase, Erase: &store.SpaceErased{}})
	mustDo(t, err)
	if said := deleteStart(t, wk); !strings.Contains(said, "doesn't say the names of its lists") || !deleteHides(wk) {
		t.Errorf("the log: %q, hidden %v", said, deleteHides(wk))
	}
}

// Nothing is written where what must be known before the intent isn't: the
// lists' registry, the folder of the spaces' files, or an open change.
func TestADeletionRefusedChangesNothing(t *testing.T) {
	spacesOnDiskOnly(t, "the list of the repositories and a folder's files only a disk has")
	for what, harm := range map[string]func(t *testing.T, wk *spacesTestWiki){
		"registry":  func(t *testing.T, wk *spacesTestWiki) { spacesByHand(t, wk, "shed/_tasks/lists.json", "[[[") },
		"sequences": func(t *testing.T, wk *spacesTestWiki) { closeOpenWrite(t, wk, "{") },
		"files": func(t *testing.T, wk *spacesTestWiki) {
			mustDo(t, os.Rename(wk.StatePath(people.SpaceFilesDir), wk.StatePath("away")))
		},
		"off the list": func(t *testing.T, wk *spacesTestWiki) { mustDo(t, os.Remove(wk.StatePath(store.ReposListName))) },
	} {
		wk, _ := deleteWiki(t, false, "shed")
		harm(t, wk)
		before, _ := os.ReadDir(wk.StatePath("sequences"))
		_, err := deleteYes(t, wk, "alice", "shed", "shed")
		after, _ := os.ReadDir(wk.StatePath("sequences"))
		if !spacesRefusedWith(err, refusal.RefusedConflict) || len(before) != len(after) {
			t.Errorf("%s: %v, %d open", what, err, len(after))
		}
		if what == "sequences" && !strings.Contains(fmt.Sprint(err), "the record of an unfinished change can't be read") {
			t.Errorf("%s: said as %v", what, err)
		}
		if _, err := os.Stat(wk.Cfg.Data + "/shed/plan.md"); err != nil {
			t.Errorf("%s: its page: %v", what, err)
		}
	}
}

// Who may is asked again once the locks are had: an admin no admin any more
// by then neither reopens nor deletes, a made space or another's private
// one.
func TestARightLostWhileWaitingEndsNothing(t *testing.T) {
	for _, file := range []string{"shed", "~alice/journal"} {
		for _, step := range []string{"reopen", "delete"} {
			wk, _ := deleteWiki(t, false, file)
			dana := access.AsUser("dana")
			var ask *shared.AskError
			do := func(yes string) (err error) {
				if step == "reopen" {
					return restoreLocked(wk, dana, file, yes)
				}
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					_, err = wk.DeleteSpaceOp(ph, dana, file, file[strings.LastIndex(file, "/")+1:], yes, deleteSearch)
				})
				return err
			}
			if err := do(""); !errors.As(err, &ask) {
				t.Fatalf("%s %s: %v", step, file, err)
			}
			h, err := wk.LockSettings()
			mustDo(t, err)
			done := make(chan error)
			go func() { done <- do(ask.Digest()) }()
			time.Sleep(100 * time.Millisecond) // past the first look, waiting for the lock
			users := map[string]*people.User{"alice": {Name: "alice"}, "dana": {Name: "dana"}}
			wk.Current.Store(wk.Settings().WithUsers(users))
			h.Unlock()
			if err := <-done; err != refusal.ErrNotFound {
				t.Errorf("%s %s: %v", step, file, err)
			}
			if b, _ := os.ReadFile(wk.StatePath(people.SpaceFilesDir, file)); !strings.Contains(string(b), "ended = yes") {
				t.Errorf("%s %s: its file %q", step, file, b)
			}
		}
	}
}

// Reopen and Delete for good at once: one of them wins, whole, and neither
// waits on the other for good: Reopen takes the task lock under the
// settings lock, a deletion the other way round, both under the page lock.
func TestReopenAgainstDelete(t *testing.T) {
	for range 8 {
		wk, folder := deleteWiki(t, false, "shed")
		alice := access.AsUser("alice")
		var restore *shared.AskError
		if err := restoreLocked(wk, alice, "shed", ""); !errors.As(err, &restore) {
			t.Fatal(err)
		}
		reopened, deleted := make(chan error, 1), make(chan error, 1)
		go func() { reopened <- restoreLocked(wk, alice, "shed", restore.Digest()) }()
		go func() { _, err := deleteYes(t, wk, "alice", "shed", "shed"); deleted <- err }()
		var errs [2]error
		for i, c := range []chan error{reopened, deleted} {
			select {
			case errs[i] = <-c:
			case <-time.After(20 * time.Second):
				t.Fatal("they wait on each other")
			}
		}
		if (errs[0] == nil) == (errs[1] == nil) {
			t.Fatalf("Reopen: %v; Delete: %v", errs[0], errs[1])
		}
		if there := deletePageThere(t, wk, false, folder); there != (errs[0] == nil) {
			t.Errorf("reopened %v, its page there %v", errs[0] == nil, there)
		}
	}
}

// Where the stores can't be read again once the space is gone, the stage
// gone isn't noted, as the tombstone isn't known to be in effect: every
// list's name stays hidden, and the next start finishes it.
func TestADeletionWhoseStoresCantBeReadStaysAtItsStart(t *testing.T) {
	spacesOnDiskOnly(t, "the list of the repositories only a disk has")
	wk, folder := deleteWiki(t, false, "shed")
	list := wk.StatePath(store.ReposListName)
	var whole []byte
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == stepEraseFile {
			whole, _ = os.ReadFile(list)
			mustDo(t, os.WriteFile(list, []byte("shed\n"), 0o600))
		}
		return nil
	}
	if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err == nil || !strings.Contains(err.Error(), "a step failed") {
		t.Errorf("answers %v", err)
	}
	wk.Steps = nil
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 1 || open[0].Stage != store.SpaceStageStart || !deleteHides(wk) {
		t.Errorf("open: %+v, %v", open, err)
	}
	mustDo(t, os.WriteFile(list, whole, 0o600))
	deleteStart(t, wk)
	deleteGone(t, wk, false, "shed", folder)
}

// A space certain to go is read by nobody while its deletion waits, a user
// added again under its name neither: not before the start, nor after one
// that can't finish it; once it is finished the name is theirs, empty. A
// made space opened again by hand too.
func TestASpaceCertainToGoIsReadByNobodyOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, file := range []string{"~alice/journal", "~alice", "shed"} {
			wk, folder := deleteWiki(t, sqlite, map[bool]string{true: "shed", false: "~alice/journal"}[file == "shed"])
			page, by, typed := "# Mine\n", "dana", "journal"
			spacesSQLiteLand(t, wk, "alice", "~/alice/home/plan.md", &page)
			alice := wk.Settings().Users["alice"]
			switch file {
			case "shed":
				by, typed = "alice", "shed"
			case "~alice":
				folder, typed = "~/alice/home", "alice"
				fallthrough
			default:
				spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\n") // open
				if !wk.CanSee(access.AsUser("alice"), folder+"/plan") {
					t.Fatalf("%s: alice doesn't see it before", file)
				}
				delete(wk.Settings().Users, "alice")
				mustDo(t, os.WriteFile(wk.ConfigPath(), []byte(homeLeftFile("bob", "dana")), 0o600))
			}
			wk.Steps = func(at store.Step, _ store.Landing) error {
				if at == stepEraseIntent {
					return errDeleteStop
				}
				return nil
			}
			if _, err := deleteYes(t, wk, by, file, typed); err == nil || !strings.Contains(err.Error(), "can't be undone") {
				t.Fatalf("%s: %v", file, err)
			}
			wk.Settings().Users["alice"] = alice
			if file == "shed" {
				spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns, bob:reads\n")
			}
			unread := func(when string) {
				t.Helper()
				if !deletePageThere(t, wk, sqlite, folder) {
					t.Fatalf("%s, %s: it is gone", file, when)
				}
				for _, user := range []string{"alice", "bob", "dana"} {
					u := access.AsUser(user)
					if wk.CanSee(u, folder+"/plan") || wk.CanSeeInHistory(u, folder+"/plan.md") || wk.CanWrite(u, folder+"/plan") {
						t.Errorf("%s, %s: %s sees it", file, when, user)
					}
				}
			}
			unread("stopped")
			wk.TakeSpacesNow()
			unread("read again")
			if said := deleteStart(t, wk); !strings.Contains(said, "waits") {
				t.Errorf("%s: %s", file, said)
			}
			unread("after a start that can't finish it")
			if file == "shed" {
				spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\nended = yes\n") // a tombstone is written over a closed one
			}
			wk.Steps = nil
			deleteStart(t, wk)
			back := file == "~alice" && !sqlite && !storetest.KeptWhole() && deleteNewRepository(t, wk, folder) // her new home
			if deletePageThere(t, wk, sqlite, folder) && !back || len(wk.Settings().Spaces().Going()) > 0 {
				t.Errorf("%s: not finished, or still going: %v", file, wk.Settings().Spaces().Going())
			}
			if file == "~alice" && (!wk.CanSee(access.AsUser("alice"), "~/alice/home/new") || !wk.CanSee(access.AsUser("alice"), "~/alice/journal/plan")) {
				t.Error("alice's new home, or her journal, isn't hers")
			}
		}
	})
}

// A deletion taken back leaves its space as it was seen.
func TestADeletionTakenBackIsSeenAgain(t *testing.T) {
	wk, folder := deleteWiki(t, false, "~alice/journal")
	spacesWriteSpace(t, wk, "~alice/journal", "title = Quillwort\n")
	si, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "dana", Key: "~/alice/journal", Direction: store.SpaceErase, Erase: &store.SpaceErased{Owner: "alice"}})
	mustDo(t, err)
	wk.TakeSpacesNow()
	if wk.CanSee(access.AsUser("alice"), folder+"/plan") {
		t.Error("seen while it is certain to go")
	}
	mustDo(t, os.RemoveAll(wk.StatePath("sequences", si.ID)))
	wk.TakeSpacesNow()
	if !wk.CanSee(access.AsUser("alice"), folder+"/plan") {
		t.Error("not seen once the intent is gone")
	}
}

// A yes is none once the space has changed: its list, or its newest page;
// asked again it goes. One whose newest version can't be told isn't deleted.
func TestAYesIsNoneOnceTheSpaceChangedOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for _, change := range []string{"a page", "its list", "a private page"} {
			file, typed := "shed", "shed"
			if change == "a private page" {
				file, typed = "~alice/journal", "journal"
			}
			wk, folder := deleteWiki(t, sqlite, file)
			var ask *shared.AskError
			op := func(yes string) (err error) {
				wk.WithPagesLocked(func(ph shared.PagesHeld) {
					_, err = wk.DeleteSpaceOp(ph, access.AsUser("alice"), file, typed, yes, deleteSearch)
				})
				return err
			}
			if err := op(""); !errors.As(err, &ask) {
				t.Fatal(err)
			}
			old, page := ask.Digest(), "# New since\n"
			switch change {
			case "its list":
				spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns, bob:owns\nended = yes\n")
			case "a page":
				spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
				spacesSQLiteLand(t, wk, "alice", folder+"/new.md", &page)
				spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\nended = yes\n")
			default:
				spacesWriteSpace(t, wk, file, "title = Quillwort\n")
				spacesSQLiteLand(t, wk, "alice", folder+"/new.md", &page)
				spacesWriteSpace(t, wk, file, "title = Quillwort\nended = yes\n")
			}
			if err := op(old); !errors.As(err, &ask) || !deletePageThere(t, wk, sqlite, folder) {
				t.Errorf("%s: the old yes: %v", change, err)
			}
			if err := op(ask.Digest()); err != nil {
				t.Errorf("%s: asked again: %v", change, err)
			}
		}
	})
}
