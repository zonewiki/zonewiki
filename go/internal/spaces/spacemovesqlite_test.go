package spaces

// Share… and Make private on a wiki kept whole in the SQLite store: the
// space's entries moved to the new key in one version, the past left at
// the old names, every stop finished by a start.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// spaceMoveSQLitePut: rel written with text by user (LandWrites).
func spaceMoveSQLitePut(t *testing.T, wk *spacesTestWiki, user, rel, text string) error {
	t.Helper()
	_, err := wk.LandWrites(context.Background(), store.Landing{User: user, Message: "Write " + rel, Writes: []storage.Write{{Rel: rel, Text: &text}}})
	return err
}

// spaceMoveSQLiteWiki: a wiki on SQLite with alice and bob, the made
// space dev (alice alone, owning) and alice's private spaces garden and
// notes, as spaceMoveWiki's; in dev and garden each a page naming its own
// address, one showing an upload, an upload no page shows, a page deleted
// since, and a list with a task; notes and main name both; alice watches
// a page of each and follows dev's list.
func spaceMoveSQLiteWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	wk := spacesOnSQLite(t)
	pw := people.HashPassword("pw")
	spacesConfigOn(t, wk, "[user alice]\npassword = "+pw+"\nrole = editor\n\n[user bob]\npassword = "+pw+"\nrole = editor\n")
	if err := wk.StartFolder(wk.Settings()); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.WriteWikiFormat(store.ReposFormat); err != nil { // named, as a start with users leaves it
		t.Fatal(err)
	}
	wk.PageStore()
	spacesWriteSpace(t, wk, "dev", "title = Dev\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "~alice/garden", "title = Garden\n")
	spacesWriteSpace(t, wk, "~alice/notes", "title = Notes\n")
	elsewhere := "# N\n\n[[/dev/plan]] [[/~/alice/garden/plan]]\n\n" + spaceMoveListsElsewhere
	puts := [][2]string{{"main/index.md", "# M\n"}, {"~/alice/notes/n.md", elsewhere}, {"main/n.md", elsewhere},
		{"~/alice/garden/index.md", access.PrivateSpaceHomeText("Garden")},
		{"dev/lists.md", "[[tasks: list=board]] [[tasks: list=dev/board]]\n"}, {"~/alice/garden/lists.md", "[[tasks: list=private/garden/todo]]\n"}}
	for _, key := range []string{"dev", "~/alice/garden"} {
		puts = append(puts, [][2]string{{key + "/plan.md", "# Old secret\n"}, {key + "/plan.md", "# Plan\n\n[[/" + key + "/plan]]\n"},
			{key + "/pic.md", "![](_assets/x.png)\n"}, {key + "/_assets/x.png", "png"}, {key + "/_assets/unshown.pdf", "pdf"}, {key + "/gone.md", "# Gone\n"}}...)
	}
	for _, p := range puts {
		if err := spaceMoveSQLitePut(t, wk, "alice", p[0], p[1]); err != nil {
			t.Fatalf("%s: %v", p[0], err)
		}
	}
	spacesSQLiteLand(t, wk, "alice", "dev/gone.md", nil)
	spacesSQLiteLand(t, wk, "alice", "~/alice/garden/gone.md", nil)
	spaceMoveSQLiteTask(t, wk, taskmodel.SpaceOwner("dev"), "board", []string{"alice"},
		&access.Task{ID: "d1", Title: "see [[/dev/plan]]", List: "board", Assignee: "alice", Followers: []string{"alice"}, CreatedAt: "2026-01-01T10:00:00"})
	spaceMoveSQLiteTask(t, wk, taskmodel.PrivateSpaceOwner("alice", "garden"), "todo", nil,
		&access.Task{ID: "g1", Title: "see [[/~/alice/garden/plan]]", List: "todo", CreatedAt: "2026-01-01T10:00:00"})
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Watch = map[string]int64{"dev/plan": 1, "~/alice/garden/plan": 1}
		w.Lists = map[string]string{shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "board"): "2026-01-01T10:00:00"}
		return true
	})
	return wk
}

// spaceMoveSQLiteTask: owner's list name (owned by owners) holding task.
func spaceMoveSQLiteTask(t *testing.T, wk *spacesTestWiki, owner access.Owner, name string, owners []string, task *access.Task) {
	t.Helper()
	l := &taskfiles.List{Name: name, Owner: owner}
	if owners != nil {
		l.SetOwners(owners)
	}
	wk.TaskFiles.Lock()
	_, err := pendingListsLanded(wk.TaskFiles, owner, &taskfiles.Registry{Lists: []*taskfiles.List{l}})
	wk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	spacesTasksByHand(t, wk, filepath.Join(wk.TaskFiles.Dir(owner), "lists", name, "tasks.json"), task)
}

// spaceMoveSQLiteInner: the names of the entries under key, inside it.
func spaceMoveSQLiteInner(t *testing.T, wk *spacesTestWiki, key string) []string {
	t.Helper()
	var in []string
	for _, rel := range spacesEntriesUnder(t, wk, key) {
		in = append(in, strings.TrimPrefix(rel, key+"/"))
	}
	slices.Sort(in)
	return in
}

// spaceMoveSQLiteVersions: how many versions the wiki has.
func spaceMoveSQLiteVersions(t *testing.T, wk *spacesTestWiki) (n int) {
	t.Helper()
	err := wk.HistoriesIn(storage.LogAsk{In: storage.Whole()}, func(h storage.History) error {
		return h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true })
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// spaceMoveSQLiteAt: the move old → new is whole: no intent open, every
// one of inner at new and nothing at old.
func spaceMoveSQLiteAt(t *testing.T, wk *spacesTestWiki, old, new string, inner []string) {
	t.Helper()
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents left open: %+v, %v", open, err)
	}
	if got := spaceMoveSQLiteInner(t, wk, old); len(got) != 0 {
		t.Errorf("%s still holds %q", old, got)
	}
	if got := spaceMoveSQLiteInner(t, wk, new); !slices.Equal(got, inner) {
		t.Errorf("%s holds %q, want %q", new, got, inner)
	}
	if got := spacesTextOf(t, wk, new+"/_assets/unshown.pdf"); got != "pdf" {
		t.Errorf("the upload no page shows: %q", got)
	}
}

// spaceMoveSQLitePast: the messages of the versions of rel user is shown.
func spaceMoveSQLitePast(t *testing.T, wk *spacesTestWiki, user, rel string) (said []string) {
	t.Helper()
	asker := access.AsUser(user)
	asker.Under = wk.LatestSettings()
	log, err := wk.PageLog(asker, false, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s's log of %s: %v", user, rel, err)
	}
	for _, l := range log {
		said = append(said, l.Msg)
	}
	return said
}

// Share… moves every page, upload (shown or not), list and task to the
// made space's folder; the question says that the files go and the
// earlier versions stay. bob, let in, reads the page as it is now and
// none of its past, and no message names alice's private place.
func TestSpaceMoveSQLiteShare(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	inner := spaceMoveSQLiteInner(t, wk, "~/alice/garden")
	versions := spaceMoveSQLiteVersions(t, wk)
	said := spaceMoveGuardAsk(t, wk, "garden").Error()
	if strings.Contains(said, "Deleted Pages") || !strings.Contains(said, "Their earlier versions stay with") || !strings.Contains(said, "also those no page shows") {
		t.Errorf("the question: %q", said)
	}
	if err := spaceMoveShareWith(t, wk, "garden", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}); err != nil {
		t.Fatal(err)
	}
	spaceMoveSQLiteAt(t, wk, "~/alice/garden", "garden", inner)
	if n := spaceMoveSQLiteVersions(t, wk); n != versions+3 {
		t.Errorf("%d versions more, want 3: the move, the space's own, the links elsewhere", n-versions)
	}
	if got := spacesTextOf(t, wk, "garden/index.md"); got != spaceHomeText("Garden") {
		t.Errorf("the home: %q", got)
	}
	if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, "~alice", "garden")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the private file: %v", err)
	}
	spaceMoveElsewhereAt(t, wk, "~/alice/garden", "garden",
		"[[tasks: list=dev/board]] [[tasks: list=garden/todo]] [t](/tasks?list=dev/board)\n", "[[tasks: list=todo]]\n")
	spaceMoveListAt(t, wk, taskmodel.SpaceOwner("garden"), "todo", []string{"alice"}, "alice", nil, "garden")
	bob := access.AsUser("bob")
	bob.Under = wk.LatestSettings()
	if !wk.CanSee(bob, "garden/plan") || wk.CanSeeInHistory(bob, "~/alice/garden/plan.md") || wk.CanSeeInHistory(bob, "~/alice/garden/gone.md") {
		t.Error("bob doesn't see the page, or sees its past at alice's")
	}
	past := spaceMoveSQLitePast(t, wk, "bob", "garden/plan.md")
	if len(past) == 0 {
		t.Error("bob is shown no version of the page, not even the move's")
	}
	for _, m := range past {
		if strings.Contains(m, "Write") || strings.Contains(m, "~/alice") {
			t.Errorf("bob is shown the version %q", m)
		}
	}
	for _, rel := range []string{"~/alice/garden/plan.md", "~/alice/garden/gone.md"} {
		if got := spaceMoveSQLitePast(t, wk, "bob", rel); len(got) != 0 {
			t.Errorf("bob is shown %s's past: %q", rel, got)
		}
	}
}

// Make private moves them the other way: bob reads nothing of it; a
// connection's limit lets go of dev; Share… back is refused as taken, as
// nothing proves there that the ended space was this one.
func TestSpaceMoveSQLiteMakePrivate(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	spaceMoveGuardGrant(t, wk, "devonly", false, "dev")
	inner := spaceMoveSQLiteInner(t, wk, "dev")
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	spaceMoveSQLiteAt(t, wk, "dev", "~/alice/dev", inner)
	if text, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "dev")); err != nil || !strings.Contains(string(text), people.EndedPrivate) {
		t.Errorf("dev's file: %q, %v", text, err)
	}
	spaceMoveElsewhereAt(t, wk, "dev", "~/alice/dev",
		"[[tasks: list=private/dev/board]] [[tasks: list=private/garden/todo]] [t](/tasks?list=private/dev/board)\n",
		"[[tasks: list=board]] [[tasks: list=board]]\n")
	spaceMoveListAt(t, wk, taskmodel.PrivateSpaceOwner("alice", "dev"), "board", nil, "", nil, "~/alice/dev")
	bob := access.AsUser("bob")
	bob.Under = wk.LatestSettings()
	for _, slug := range []string{"dev/plan", "~/alice/dev/plan"} {
		if wk.CanSee(bob, slug) || wk.CanSeeInHistory(bob, slug+".md") {
			t.Errorf("bob sees %s", slug)
		}
	}
	if grants, err := wk.ReadGrants(); err != nil || len(grants) != 1 || grants[0].Spaces == nil || slices.Contains(*grants[0].Spaces, "dev") {
		t.Errorf("the connection limited to dev: %+v, %v", grants, err)
	}
	if err := spaceMoveShare(t, wk, "dev"); err == nil || !strings.Contains(err.Error(), "is taken") {
		t.Errorf("Share… back: %v, want refused as taken", err)
	}
}

// A move stopped anywhere is whole at one key, holds back writes in the
// space, and is finished by the start; a second start changes nothing.
func TestSpaceMoveSQLiteStopsFinishedByAStart(t *testing.T) {
	stop := errors.New("stopped by the test")
	for _, at := range []string{"intent", "space-folder", store.SpaceStageFiles, store.SpaceStageRenamed, store.SpaceStageOwn} {
		t.Run(at, func(t *testing.T) {
			wk := spaceMoveSQLiteWiki(t)
			inner := spaceMoveSQLiteInner(t, wk, "~/alice/garden")
			spacesSet(t, &spaceMoving, func(stage string) error {
				if stage == at {
					return stop
				}
				return nil
			})
			wk.Content.Steps = func(step store.Step, l store.Landing) error {
				moves := len(l.Writes) > 0 && l.Writes[0].From != ""
				if string(step) == at || at == "intent" && step == store.StepCommit && moves {
					return stop
				}
				return nil
			}
			if err := spaceMoveShare(t, wk, "garden"); err == nil || !strings.Contains(err.Error(), stop.Error()) {
				t.Fatalf("the move: %v, want the stop", err)
			}
			spaceMoving, wk.Content.Steps = nil, nil
			holds, empty := "garden", "~/alice/garden"
			if at == "intent" {
				holds, empty = empty, holds
			}
			if got := spaceMoveSQLiteInner(t, wk, holds); !slices.Equal(got, inner) || len(spacesEntriesUnder(t, wk, empty)) != 0 {
				t.Errorf("after the stop %s holds %q, %s %q", holds, got, empty, spacesEntriesUnder(t, wk, empty))
			}
			if err := spaceMoveSQLitePut(t, wk, "alice", "~/alice/garden/late.md", "x"); !errors.Is(err, storage.ErrSpaceMoving) {
				t.Errorf("a write at the old key: %v, want refused", err)
			}
			wk.ClosePages() // a start has opened no pages yet
			if _, err := wk.StartStores(wk.Settings()); err != nil {
				t.Fatal(err)
			}
			wk.WithPagesLocked(wk.FinishSpaceMove)
			spaceMoveSQLiteAt(t, wk, "~/alice/garden", "garden", inner)
			versions := spaceMoveSQLiteVersions(t, wk)
			wk.WithPagesLocked(wk.FinishSpaceMove)
			if n := spaceMoveSQLiteVersions(t, wk); n != versions {
				t.Errorf("a second run made %d versions", n-versions)
			}
		})
	}
}

// A power cut that lost the move's landing but kept the stage "files"
// (ZONE_SYNC off): the start moves the entries still at the old key.
func TestSpaceMoveSQLiteLandingLostAtFiles(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	inner := spaceMoveSQLiteInner(t, wk, "~/alice/garden")
	stop := errors.New("stopped by the test")
	spacesSet(t, &spaceMoving, func(string) error { return stop })
	if err := spaceMoveShare(t, wk, "garden"); !errors.Is(err, stop) {
		t.Fatalf("the move: %v", err)
	}
	spaceMoving = nil
	spaceMoveSQLiteBack(t, wk, "garden", "~/alice/garden")
	wk.WithPagesLocked(wk.FinishSpaceMove)
	spaceMoveSQLiteAt(t, wk, "~/alice/garden", "garden", inner)
}

// spaceMoveSQLiteBack: every entry under from moved under to past the
// wiki, by the database itself (no intent asked).
func spaceMoveSQLiteBack(t *testing.T, wk *spacesTestWiki, from, to string) {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenerInUse().Open(filepath.Join(wk.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	l := storage.Landing{Message: "Lost"}
	for _, rel := range spacesEntriesUnder(t, wk, from) {
		l.Writes = append(l.Writes, storage.Write{Rel: to + strings.TrimPrefix(rel, from), From: rel})
	}
	if _, err := s.Land(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// A space never written to moves by its boundary, a version of its own,
// and has its lists' file written; one emptied since, whose past stays,
// has the links to it and the watches of it carried all the same.
func TestSpaceMoveSQLiteOfAnEmptySpace(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	spacesWriteSpace(t, wk, "~alice/empty", "title = Empty\n")
	for _, rel := range spacesEntriesUnder(t, wk, "~/alice/garden") {
		spacesSQLiteLand(t, wk, "alice", rel, nil)
	}
	versions := spaceMoveSQLiteVersions(t, wk)
	if err := spaceMoveShare(t, wk, "empty"); err != nil {
		t.Fatalf("a space never written to: %v", err)
	}
	if n := spaceMoveSQLiteVersions(t, wk); n != versions+2 {
		t.Errorf("Share… of a space never written to made %d versions, want 2: the move, the space's own", n-versions)
	}
	if err := spaceMoveShare(t, wk, "garden"); err != nil {
		t.Fatalf("an emptied space: %v", err)
	}
	for _, name := range []string{"empty", "garden"} {
		if _, err := os.Stat(wk.StatePath(people.SpaceFilesDir, name)); err != nil {
			t.Errorf("%s isn't made: %v", name, err)
		}
	}
	if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 {
		t.Errorf("intents: %+v, %v", open, err)
	}
	if got := spacesTextOf(t, wk, "~/alice/notes/n.md"); !strings.Contains(got, "[[/garden/plan]]") {
		t.Errorf("the link elsewhere: %q", got)
	}
	if _, ok := wk.WatchesOf("alice").Watch["garden/plan"]; !ok {
		t.Errorf("alice's watches: %v", wk.WatchesOf("alice").Watch)
	}
}

// Something at the new key: Share… and Make private are refused before
// their intent, nothing written.
func TestSpaceMoveSQLiteNewKeyTaken(t *testing.T) {
	for _, tc := range []struct {
		key, file string
		move      func(t *testing.T, wk *spacesTestWiki) error
	}{
		{"garden", "garden", func(t *testing.T, wk *spacesTestWiki) error { return spaceMoveShare(t, wk, "garden") }},
		{"~/alice/dev", "~alice/dev", spaceMoveMakePrivate},
	} {
		wk := spaceMoveSQLiteWiki(t)
		if err := spaceMoveSQLitePut(t, wk, "", tc.key+"/_assets/stray.png", "x"); err != nil {
			t.Fatal(err)
		}
		versions := spaceMoveSQLiteVersions(t, wk)
		if err := tc.move(t, wk); err == nil {
			t.Errorf("a move to %s went over what is there", tc.key)
		}
		if open, err := wk.OpenSpaceIntents(); err != nil || len(open) != 0 || spaceMoveSQLiteVersions(t, wk) != versions {
			t.Errorf("%s: intents %+v, %v, or a version made", tc.key, open, err)
		}
		if _, err := os.Lstat(wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(tc.file))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s's space file: %v, want none", tc.file, err)
		}
	}
}

// spaceMoveSQLiteDeleted: the slugs Deleted Pages lists for asker.
func spaceMoveSQLiteDeleted(wk *spacesTestWiki, asker access.Asker, sharing bool) (slugs []string) {
	asker.Under = wk.LatestSettings()
	deleted, err := wk.DeletedPagesFor(&shared.Req{User: asker, Sharing: sharing})
	if err != nil {
		panic(err)
	}
	for _, p := range deleted {
		slugs = append(slugs, p.Slug)
		if p.NoRestore == "" {
			slugs = append(slugs, p.Slug+" restorable")
		}
	}
	return slugs
}

// After Share… the past of the private space stays in alice's Deleted
// Pages, without Restore, which is refused too; not in sharing mode, not
// for a connection without her private pages, not for bob, now in the
// space, or a visitor. While a file of the old name is there that can't
// be read, whose the place is can't be told: closed.
func TestSpaceMoveSQLiteThePastStaysTheSharersAlone(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	gone := "~/alice/garden/gone"
	if err := spaceMoveShareWith(t, wk, "garden", []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	if got := spaceMoveSQLiteDeleted(wk, alice, false); !slices.Contains(got, gone) || slices.Contains(got, gone+" restorable") {
		t.Errorf("alice's Deleted Pages: %q, want %s without Restore", got, gone)
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, p := range spacesMust(wk.ListDeletedPages(spacesMust(wk.EveryPart()), nil)) {
			if p.Slug != gone {
				continue
			}
			if _, err := wk.RestoreDeletedOp(ph, alice, gone, p.Sha, ""); err == nil {
				t.Error("restored into a place that is no one's")
			}
		}
	})
	limited := alice
	limited.NoPrivate = true
	for name, got := range map[string][]string{
		"in sharing mode":                  spaceMoveSQLiteDeleted(wk, alice, true),
		"to a connection without Private":  spaceMoveSQLiteDeleted(wk, limited, false),
		"to bob":                           spaceMoveSQLiteDeleted(wk, access.AsUser("bob"), false),
		"to a visitor":                     spaceMoveSQLiteDeleted(wk, access.AsUser(store.Visitor), false),
		"to one with no name (Zonewiki's)": spaceMoveSQLiteDeleted(wk, access.Asker{}, false),
	} {
		for _, slug := range got {
			if strings.HasPrefix(slug, "~/alice/") {
				t.Errorf("%s: %q shown", name, slug)
			}
		}
	}
	for _, slug := range []string{"garden/gone", "~/bob/garden/gone", "~/alice/garden", "main/gone", "ghost/gone", "~/ghost/x/gone"} {
		if wk.SeesOwnPast(alice, slug+".md") {
			t.Errorf("%s's past is taken for alice's own", slug)
		}
	}
	if err := os.WriteFile(wk.StatePath(people.SpaceFilesDir, "~alice", "garden"), []byte("no = \x00 such key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
	if wk.PlaceOf(gone).Kind == place.OfNoOne && wk.SeesPast(&shared.Req{User: alice}, gone) {
		t.Error("the past shown while the private space's file can't be read")
	}
}

// spaceMoveSQLiteMakeAsk: alice's question for Make private of dev.
func spaceMoveSQLiteMakeAsk(t *testing.T, wk *spacesTestWiki) *shared.AskError {
	t.Helper()
	alice := access.AsUser("alice")
	alice.Under = wk.LatestSettings()
	var ask *shared.AskError
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.MakePrivateOp(ph, alice, "dev", ""); !errors.As(err, &ask) {
			t.Fatalf("Make private asked nothing: %v", err)
		}
	})
	return ask
}

// What lies on the disk at the private space's place is no store's there
// (a folder with a page, or with a repository): Make private isn't
// refused by it, nor stopped after its landing, and leaves it. Its
// question says that not even alice can take the name again.
func TestSpaceMoveSQLiteStrayFolderIsNotAsked(t *testing.T) {
	wk := spaceMoveSQLiteWiki(t)
	stray := filepath.Join(wk.Cfg.Data, "~", "alice", "dev")
	if err := errors.Join(os.MkdirAll(filepath.Join(stray, ".git", "objects"), 0o777), os.MkdirAll(filepath.Join(stray, ".git", "refs"), 0o777),
		os.WriteFile(filepath.Join(stray, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o666),
		os.WriteFile(filepath.Join(stray, "p.md"), []byte("# Stray\n"), 0o666)); err != nil {
		t.Fatal(err)
	}
	inner := spaceMoveSQLiteInner(t, wk, "dev")
	if said := spaceMoveSQLiteMakeAsk(t, wk).Error(); !strings.Contains(said, "not even you") {
		t.Errorf("the question: %q", said)
	}
	if err := spaceMoveMakePrivate(t, wk); err != nil {
		t.Fatal(err)
	}
	spaceMoveSQLiteAt(t, wk, "dev", "~/alice/dev", inner)
	if b, err := os.ReadFile(filepath.Join(stray, "p.md")); err != nil || string(b) != "# Stray\n" {
		t.Errorf("the stray page: %q, %v", b, err)
	}
}
