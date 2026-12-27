package spaces

// What holds a deletion for good back before its intent, takes it back, or
// keeps it for the next start: each check of it alone.

import (
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// deleteOpen: the open deletions' number.
func deleteOpen(t *testing.T, wk *spacesTestWiki) int {
	t.Helper()
	open, err := wk.OpenSpaceIntents()
	mustDo(t, err)
	return len(open)
}

// deleteRefusedAs: err is a refusal in the words said, and nothing of the
// space in folder changed.
func deleteRefusedAs(t *testing.T, wk *spacesTestWiki, sqlite bool, err error, said, folder string) {
	t.Helper()
	if !spacesRefusedWith(err, refusal.RefusedConflict) || err.Error() != said {
		t.Errorf("answers %v, want %q", err, said)
	}
	if n := deleteOpen(t, wk); n != 0 || !deletePageThere(t, wk, sqlite, folder) {
		t.Errorf("%d open, its page there %v", n, deletePageThere(t, wk, sqlite, folder))
	}
}

// A removed user's space and home are nobody's to delete over a connection
// that reaches less than its admin, or that only reads.
func TestALesserConnectionDeletesNoRemovedUsersSpace(t *testing.T) {
	wk, _ := deleteWiki(t, false, "~alice/journal")
	page := "# Mine\n"
	spacesSQLiteLand(t, wk, "alice", "~/alice/home/mine.md", &page)
	delete(wk.Settings().Users, "alice")
	dana := access.AsUser("dana")
	readOnly := dana
	readOnly.ReadOnly = true
	narrowed := dana.WithSpaces([]string{"yard"})
	if !wk.MayMakePrivateSpace(narrowed) {
		t.Fatal("the narrowed connection lacks more than its spaces")
	}
	for _, file := range []string{"~alice/journal", "~alice"} {
		if !wk.DeletesSpace(dana, file) || wk.DeletesSpace(narrowed, file) || wk.DeletesSpace(readOnly, file) {
			t.Errorf("%s: dana %v, narrowed %v, read-only %v", file, wk.DeletesSpace(dana, file), wk.DeletesSpace(narrowed, file), wk.DeletesSpace(readOnly, file))
		}
	}
}

// A space reopened or deleted by hand, its file not taken up yet, isn't
// there to delete.
func TestASpaceReopenedByHandIsntDeleted(t *testing.T) {
	for _, file := range []string{"shed", "~alice/journal"} {
		for _, text := range []string{"title = Open\n", "ended = erased\n"} {
			if file != "shed" && text != "title = Open\n" {
				continue // no private one is a tombstone
			}
			wk, folder := deleteWiki(t, false, file)
			mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, file), []byte(text), 0o600))
			if _, err := deleteYes(t, wk, "alice", file, "x"); err != refusal.ErrNotFound {
				t.Errorf("%s, %q: %v", file, text, err)
			}
			if deleteOpen(t, wk) != 0 || !deletePageThere(t, wk, false, folder) {
				t.Errorf("%s, %q: begun", file, text)
			}
		}
	}
}

// Who a change of a closed space's list takes off its owners, written and
// not in effect yet, deletes it no more, to the question as it is asked now
// neither; who owns it still, and an admin whatever the list says, do.
func TestWhoDeletesASpaceIsAskedOfItsFile(t *testing.T) {
	for name, c := range map[string]struct {
		user, list string
		deletes    bool
	}{
		"taken off":      {"alice", "bob:owns", false},
		"lowered":        {"alice", "alice:writes, bob:owns", false},
		"an owner still": {"alice", "alice:owns, bob:owns", true},
		"an admin":       {"dana", "bob:owns", true},
	} {
		wk, folder := deleteWiki(t, false, "shed")
		text := "title = The shed\nmembers = " + c.list + "\nended = yes\n"
		mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, "shed"), []byte(text), 0o600))
		_, err := deleteYes(t, wk, c.user, "shed", "shed")
		if c.deletes && err != nil || !c.deletes && err != refusal.ErrNotFound {
			t.Errorf("%s: %v", name, err)
		}
		if deletePageThere(t, wk, false, folder) == c.deletes {
			t.Errorf("%s: its page there: %v", name, !c.deletes)
		}
	}
}

// The yes to deleting a user's closed private space is none once the user
// is removed: another question is asked then.
func TestAYesIsNoneOnceItsUserIsRemoved(t *testing.T) {
	wk, _ := deleteWiki(t, false, "~alice/journal")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		dana := access.AsUser("dana")
		var ask, again *shared.AskError
		if _, err := wk.DeleteSpaceOp(ph, dana, "~alice/journal", "", "", deleteSearch); !errors.As(err, &ask) {
			t.Fatal(err)
		}
		delete(wk.Settings().Users, "alice")
		if _, err := wk.DeleteSpaceOp(ph, dana, "~alice/journal", "journal", ask.Digest(), deleteSearch); !errors.As(err, &again) || !strings.Contains(again.Text(), "added again under the name alice") {
			t.Errorf("answers %v", err)
		}
	})
}

// While the space's repository is packed a deletion waits a short time
// alone, then says so, nothing changed; a start waits longer and finishes.
func TestADeletionWaitsShortlyForAPackOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, folder := deleteWiki(t, sqlite, "shed")
		if wk.packWait != 5*time.Second {
			t.Errorf("waits %v", wk.packWait)
		}
		wk.packWait = 100 * time.Millisecond
		pack := func() (end func()) { // as a pack does, its repository claimed
			end, err := wk.ClaimSpacePack(storage.StoreKey(folder), time.Second, func() (func(), error) { return func() {}, nil })
			mustDo(t, err)
			return end
		}
		end := pack()
		_, err := deleteYes(t, wk, "alice", "shed", "shed")
		deleteRefusedAs(t, wk, sqlite, err, "The shed isn't deleted, and nothing changed: its history is being packed. Try again later.", folder)
		end()
		wk.Steps = func(at store.Step, _ store.Landing) error {
			if at == stepEraseIntent {
				return errDeleteStop
			}
			return nil
		}
		if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err == nil || deleteOpen(t, wk) != 1 {
			t.Fatalf("not stopped: %v", err)
		}
		wk.Steps = nil
		time.AfterFunc(5*wk.packWait, pack())
		if said := deleteStart(t, wk); !strings.Contains(said, "is finished") {
			t.Errorf("the start: %q", said)
		}
		deleteGone(t, wk, sqlite, "shed", folder)
	})
}

// A lock that can't be had is a refusal in words, its cause in the log.
func TestADeletionWithoutItsLocksIsRefusedInWords(t *testing.T) {
	wk, folder := deleteWiki(t, false, "shed")
	lock := wk.ConfigPath() + ".lock"
	mustDo(t, os.RemoveAll(lock))
	mustDo(t, os.Mkdir(lock, 0o700))
	var err error
	said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "alice", "shed", "shed") })
	deleteRefusedAs(t, wk, false, err, msgSpaceNotDeleted.With("The shed").String(), folder)
	if !strings.Contains(said, "the space shed isn't deleted for good") || !strings.Contains(said, ".lock") {
		t.Errorf("the log: %q", said)
	}
}

// A deletion whose space's folder can't be renamed is taken back, by the
// operation and by a start: told as nothing changed, never as certain to
// go; where that can't be synced, told as one that may come back.
func TestADeletionTakenBackIsToldSo(t *testing.T) {
	spacesOnDiskOnly(t, "a folder that can't be renamed only a disk has")
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	for _, synced := range []bool{true, false} {
		for _, start := range []bool{false, true} {
			wk, folder := deleteWiki(t, false, "shed")
			data := wk.Cfg.Data
			t.Cleanup(func() { _ = os.Chmod(data, 0o700) })
			shut := func() {
				mustDo(t, os.Chmod(data, 0o500))
				if f, err := os.CreateTemp(data, "probe"); err == nil {
					f.Close()
					t.Skip("the process writes where it may not (root)")
				}
				if !synced {
					atomicfile.SyncFile = func(*os.File) error { return errors.New("not synced") }
				}
			}
			wk.Steps = func(at store.Step, _ store.Landing) error {
				if at != stepEraseIntent {
					return nil
				}
				if !start {
					shut()
					return nil
				}
				return errDeleteStop
			}
			var err error
			said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "alice", "shed", "shed") })
			if start {
				if deleteOpen(t, wk) != 1 {
					t.Fatalf("not stopped: %v", err)
				}
				wk.Steps = nil
				shut()
				said = deleteStart(t, wk)
				if strings.Contains(said, "waits, at the stage") {
					t.Errorf("synced %v, the start: %q", synced, said)
				}
			}
			atomicfile.SyncFile = was
			mustDo(t, os.Chmod(data, 0o700))
			if going := wk.Settings().Spaces().Going(); len(going) > 0 {
				t.Errorf("synced %v, at a start %v: still seen by nobody: %v", synced, start, going)
			}
			want, words := "isn't deleted", msgSpaceNotDeleted
			if !synced {
				want, words = "The next start may still delete it", msgSpaceNotDeletedUnsynced
			}
			if !strings.Contains(said, want) || synced && strings.Contains(said, "may still delete") {
				t.Errorf("synced %v, at a start %v, the log: %q", synced, start, said)
			}
			if !start {
				deleteRefusedAs(t, wk, false, err, words.With("The shed").String(), folder)
			} else if deleteOpen(t, wk) != 0 || !deletePageThere(t, wk, false, folder) {
				t.Errorf("synced %v, at a start: open, or its page gone", synced)
			}
		}
	}
}

// An intent that can't be synced, nor its removal, may
// come back: the answer and the log say so, not that nothing is left.
func TestADeletionWhoseIntentMayStayIsToldSo(t *testing.T) {
	wk, folder := deleteWiki(t, false, "shed")
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	written := false
	var mu sync.Mutex
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		if es, err := os.ReadDir(wk.StatePath("sequences")); err == nil && len(es) == 1 {
			_, err := os.Stat(wk.StatePath("sequences", es[0].Name(), "intent.json"))
			written = written || err == nil
		}
		if written {
			return errors.New("not synced")
		}
		return was(f)
	}
	var err error
	said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "alice", "shed", "shed") })
	atomicfile.SyncFile = was
	deleteRefusedAs(t, wk, false, err, msgSpaceNotDeletedUnsynced.With("The shed").String(), folder)
	if !strings.Contains(said, "The next start may still delete it") || !strings.Contains(said, moveIntentsFolder+"/") {
		t.Errorf("the log: %q", said)
	}
}

// A start before anything opened the pages' store opens it for an open
// deletion; one that can't be opened keeps the deletion, the log saying why.
func TestAStartOpensThePagesStoreForADeletionOnEveryStore(t *testing.T) {
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		wk, folder := deleteWiki(t, sqlite, "shed")
		wk.Steps = func(at store.Step, _ store.Landing) error {
			if at == stepEraseIntent {
				return errDeleteStop
			}
			return nil
		}
		if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err == nil {
			t.Fatal("not stopped")
		}
		wk.Steps = nil
		if o := storetest.OpenerInUse(); o != nil {
			wk.ClosePages()
			storetest.UseStore(&store.Opener{Caps: o.Caps, Open: func(string, storage.NameRules, bool) (storage.Store, error) {
				return nil, errors.New("the disk is away")
			}})
			said := deleteStart(t, wk)
			if !strings.Contains(said, "the space shed") || !strings.Contains(said, "waits") || !strings.Contains(said, "the disk is away") || deleteOpen(t, wk) != 1 {
				t.Errorf("not opened: %q, %d open", said, deleteOpen(t, wk))
			}
			storetest.UseStore(o)
		}
		wk.ClosePages()
		if said := deleteStart(t, wk); !strings.Contains(said, "is finished") {
			t.Errorf("the start: %q", said)
		}
		deleteGone(t, wk, sqlite, "shed", folder)
	})
}

// A space whose newest version can't be told, its history damaged, isn't
// deleted and isn't asked about.
func TestASpaceWhoseNewestVersionCantBeToldIsntDeleted(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("git's history is damaged here")
	}
	wk, folder := deleteWiki(t, false, "shed")
	head := wk.Cfg.Data + "/shed/.git/HEAD"
	whole, err := os.ReadFile(head)
	mustDo(t, err)
	mustDo(t, os.WriteFile(head, []byte("0123456789012345678901234567890123456789\n"), 0o600))
	said := plaintest.StderrOf(t, func() { _, err = deleteYes(t, wk, "alice", "shed", "shed") })
	deleteRefusedAs(t, wk, false, err, msgSpaceNotDeleted.With("The shed").String(), folder)
	if !strings.Contains(said, "its newest version can't be told") {
		t.Errorf("the log: %q", said)
	}
	mustDo(t, os.WriteFile(head, whole, 0o600))
	if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err != nil {
		t.Errorf("mended: %v", err)
	}
}

// Whether the copy from before the change of format is there can't be
// told: the space isn't deleted, whether asked or answered with a yes, and
// the reason is the log's, not that something changed since the question.
func TestADeletionThatCantLookForTheOldCopyIsRefused(t *testing.T) {
	wk, folder := deleteWiki(t, false, "shed")
	archive := wk.StatePath("archive")
	refused := func(when string, err error, said string) {
		t.Helper()
		deleteRefusedAs(t, wk, false, err, msgSpaceNotDeleted.With("The shed").String(), folder)
		if !strings.Contains(said, "the space shed isn't deleted for good") || !strings.Contains(said, "whether the copy of the wiki from before its change of format is there") || !strings.Contains(said, "before-format-4: ") {
			t.Errorf("%s, the log: %q", when, said)
		}
	}
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		alice := access.AsUser("alice")
		_, err := wk.DeleteSpaceOp(ph, alice, "shed", "", "", deleteSearch)
		var ask *shared.AskError
		if !errors.As(err, &ask) {
			t.Fatalf("not asked: %v", err)
		}
		mustDo(t, os.WriteFile(archive, nil, 0o600)) // a file in the folder's place
		said := plaintest.StderrOf(t, func() { _, err = wk.DeleteSpaceOp(ph, alice, "shed", "shed", ask.Digest(), deleteSearch) })
		refused("after the yes", err, said)
		said = plaintest.StderrOf(t, func() { _, err = wk.DeleteSpaceOp(ph, alice, "shed", "", "", deleteSearch) })
		refused("asked", err, said)
	})
	mustDo(t, os.Remove(archive))
	if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err != nil {
		t.Errorf("mended: %v", err)
	}
}
