package tasks

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
)

// followKeptWiki: alice follows the shared list team; its task by bob, with
// a comment of his she hasn't seen.
func followKeptWiki(t *testing.T) (tk *Tasks, alice access.Asker, id string) {
	t.Helper()
	tk, alice = membersWiki(t), access.AsUser("alice")
	ph := sharedtest.HoldPages(t, tk)
	teamList(t, ph, tk, "alice")
	if _, err := tk.FollowListOp(alice, "team", true); err != nil {
		t.Fatal(err)
	}
	id = newTestTask(t, ph, tk, "bob", "Sow the beans", false, "list", "team").ID
	if _, err := tk.AddComment(access.AsUser("bob"), id, "Which ones?", "Comment"); err != nil {
		t.Fatal(err)
	}
	return tk, alice, id
}

// followKeptData: the fields in text (JSON), as the API reads them.
func followKeptData(t *testing.T, text string) jsonobj.Obj {
	t.Helper()
	var data jsonobj.Obj
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		t.Fatal(err)
	}
	return data
}

// followKeptUnread: the file at path can't be read (a link that leads to
// itself) until mend.
func followKeptUnread(t *testing.T, path string) (mend func()) {
	t.Helper()
	aside := path + "-aside"
	if err := errors.Join(os.Rename(path, aside), os.Symlink(path, path)); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := errors.Join(os.Remove(path), os.Rename(aside, path)); err != nil {
			t.Fatal(err)
		}
	}
}

func followKeptUnfollowed(tk *Tasks, id string) bool {
	return slices.Contains(tk.WatchesOf("alice").Unfollowed, id)
}

// followKeptTask: the task id as alice reads it.
func followKeptTask(t *testing.T, tk *Tasks, id string) *access.Task {
	t.Helper()
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, _, task, err := tk.findForWriteLocked(access.AsUser("alice"), id)
	if err != nil {
		t.Fatal(err)
	}
	return task
}

// A write that is refused, or whose files the store doesn't place, leaves
// what the user follows and has seen as it was.
func TestAWriteNotMadeKeepsNoFollowAndNoLook(t *testing.T) {
	for _, c := range []struct{ name, data string }{
		{"unfollow", `{"follow": false`},
		{"look", `{"seen": true`},
	} {
		for how, rest := range map[string]string{"refused": `, "start_date": "garbage"}`, "not placed": `, "title": "Sow the peas"}`} {
			t.Run(c.name+" "+how, func(t *testing.T) {
				tk, alice, id := followKeptWiki(t)
				if how == "not placed" {
					tk.TaskFiles.Land = func(string, commitwords.Subject, taskfiles.PartWords, taskfiles.Touches, storage.Landing) (storage.Landed, error) {
						return storage.Landed{}, errors.New("disk full")
					}
				}
				if _, err := tk.UpdateTask(alice, id, followKeptData(t, c.data+rest), ""); err == nil {
					t.Fatal("not refused")
				}
				if _, looked := tk.seenOf(id)["alice"]; looked || followKeptUnfollowed(tk, id) {
					t.Errorf("looked %v, unfollowed %v", looked, followKeptUnfollowed(tk, id))
				}
			})
		}
	}
	// To follow the task itself is a look at it too.
	tk, _, id := followKeptWiki(t)
	if _, err := tk.UpdateTask(access.AsUser("dana"), id, followKeptData(t, `{"follow": true, "start_date": "garbage"}`), ""); err == nil {
		t.Fatal("not refused")
	}
	if _, looked := tk.seenOf(id)["dana"]; looked {
		t.Error("a refused follow noted a look")
	}
}

// A write placed and not committed is in the task's file: what it says of
// following and the look is kept with it.
func TestAWriteNotCommittedKeepsTheFollowAndTheLook(t *testing.T) {
	tk, alice, id := followKeptWiki(t)
	land := tk.TaskFiles.Land
	tk.TaskFiles.Land = func(user string, message commitwords.Subject, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		d, err := land(user, message, in, tasks, l)
		return d, errors.Join(err, storage.ErrNotCommitted)
	}
	_, err := tk.UpdateTask(alice, id, followKeptData(t, `{"follow": false, "seen": true, "title": "Sow the peas"}`), "")
	if !errors.Is(err, storage.ErrNotCommitted) {
		t.Fatalf("%v, want not committed", err)
	}
	if _, looked := tk.seenOf(id)["alice"]; !looked || !followKeptUnfollowed(tk, id) {
		t.Errorf("looked %v, unfollowed %v", looked, followKeptUnfollowed(tk, id))
	}
}

// The look is noted after the task's own change is written: it names the
// last entry and comment the file has then. The entry's name is as 0.10.0
// wrote it, whose looks are in the users' files.
func TestALookIsOfTheTaskAsWritten(t *testing.T) {
	tk, alice, id := followKeptWiki(t)
	comment := "The broad ones"
	if _, err := tk.ChangeTask(alice, id, tasklogic.TaskChange{Data: followKeptData(t, `{"seen": true, "due_date": "2031-05-01"}`), Comment: &comment}); err != nil {
		t.Fatal(err)
	}
	now, look := followKeptTask(t, tk, id), tk.seenOf(id)["alice"]
	if want := lookAfter(id, now.History[len(now.History)-1]); look.After != want || look.Comment != now.Comments[1].ID {
		t.Errorf("the look is after %q and the comment %q, want %q and %q", look.After, look.Comment, want, now.Comments[1].ID)
	}
	given := HistoryEntry{At: "2026-11-15T09:30", Event: "assigned", From: "carol", To: "alice", By: "bob"}
	if got, kept := lookAfter("t1", given), "53ec7520fbcf"; got != kept {
		t.Errorf("a look names the entry %q, 0.10.0 wrote %q", got, kept)
	}
}

// An unfollow whose watch file can't be read, or a look taken back whose
// file can't, isn't said done: the error says what wasn't kept, and that
// the rest of the change is saved, as it is.
func TestAFollowOrUnreadNotKeptIsSaid(t *testing.T) {
	for _, c := range []struct {
		name, data string
		path       func(tk *Tasks) string
		want       error
	}{
		{"unfollow", `{"follow": false, "title": "Sow the peas"}`, func(tk *Tasks) string { return tk.WatchPath("alice") }, errFollowNotKept},
		{"unread", `{"seen": false, "title": "Sow the peas"}`, func(tk *Tasks) string { return tk.SeenPath("alice") }, errUnreadNotKept},
	} {
		t.Run(c.name, func(t *testing.T) {
			tk, alice, id := followKeptWiki(t)
			if _, err := tk.UpdateTask(alice, id, followKeptData(t, `{"seen": true}`), ""); err != nil {
				t.Fatal(err)
			}
			mend := followKeptUnread(t, c.path(tk))
			tk.WatchStore.By, tk.seenStore.by = nil, nil // as at a start
			_, err := tk.UpdateTask(alice, id, followKeptData(t, c.data), "")
			if said, ok := OwnNotKept(err); err != c.want || !ok || said == "" {
				t.Errorf("%v (%q), want %v", err, said, c.want)
			}
			if left := pagefiles.LandingLeftBy(err); !left.NotCommitted || !left.NotMade {
				t.Errorf("not read as saved in part: %+v", left)
			}
			if got := followKeptTask(t, tk, id).Title; got != "Sow the peas" {
				t.Errorf("the task's own change is lost: %q", got)
			}
			mend()
			if _, err := tk.UpdateTask(alice, id, followKeptData(t, c.data), ""); err != nil {
				t.Errorf("tried again: %v", err)
			}
		})
	}
}

// A look noted in passing that can't be kept is no error to who opened the
// task.
func TestALookInPassingNotKeptIsNoError(t *testing.T) {
	tk, alice, id := followKeptWiki(t)
	if _, err := tk.UpdateTask(alice, id, followKeptData(t, `{"seen": true}`), ""); err != nil {
		t.Fatal(err)
	}
	followKeptUnread(t, tk.SeenPath("alice"))
	tk.seenStore.by = nil
	if _, err := tk.UpdateTask(alice, id, followKeptData(t, `{"seen": true}`), ""); err != nil {
		t.Error(err)
	}
}

// Of several parts to keep each is tried, whichever fails, and the write's
// own error stays the one that is told first.
func TestOwnKeepsEachPart(t *testing.T) {
	kept := 0
	own := Own{func() error { kept++; return errFollowNotKept }, func() error { kept++; return nil }}
	if err := own.Keep(); err != errFollowNotKept || kept != 2 {
		t.Errorf("%v, %d kept", err, kept)
	}
	failed := fmt.Errorf("%w: the disk", storage.ErrTakeBack)
	if err := own.KeepAfter(failed); err != failed || kept != 2 {
		t.Errorf("after a write not made whole: %v, %d kept", err, kept)
	}
	if err := own.KeepAfter(storage.ErrNotCommitted); !errors.Is(err, storage.ErrNotCommitted) || !errors.Is(err, errFollowNotKept) || kept != 4 {
		t.Errorf("after one not committed: %v, %d kept", err, kept)
	}
}

// Following a list, or no longer, with a watch file that can't be read or
// written isn't said done, and the next try isn't either while it can't.
func TestAListsFollowNotKeptIsRefused(t *testing.T) {
	tk, alice, _ := followKeptWiki(t)
	path := tk.WatchPath("alice")
	mend := followKeptUnread(t, path)
	tk.WatchStore.By = nil
	for _, on := range []bool{false, true} {
		if _, err := tk.FollowListOp(alice, "team", on); !pagefiles.NothingChanged(err) {
			t.Errorf("unread, on %v: %v", on, err)
		}
	}
	mend()
	tk.WatchStore.By = nil
	tk.WatchesOf("alice")
	// Its place taken by a folder: read before, and no write goes there.
	if err := errors.Join(os.Remove(path), os.MkdirAll(filepath.Join(path, "x"), 0o755)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := tk.FollowListOp(alice, "team", false); !pagefiles.NothingChanged(err) {
			t.Errorf("not written: %v", err)
		}
	}
	if err := errors.Join(os.Remove(filepath.Join(path, "x")), os.Remove(path)); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.FollowListOp(alice, "team", false); err != nil {
		t.Errorf("mended: %v", err)
	}
}

// A look, or one taken back, that can't be written doesn't count: the looks
// in memory, by user and by task, are as the file had them, and what counts
// are kept by stays. Tried again once the file can be written, it is kept.
func TestALookNotWrittenDoesNotCount(t *testing.T) {
	for _, seen := range []string{"true", "false"} {
		t.Run("seen "+seen, func(t *testing.T) {
			tk, alice, id := followKeptWiki(t)
			if _, err := tk.UpdateTask(alice, id, followKeptData(t, `{"seen": true}`), ""); err != nil {
				t.Fatal(err)
			}
			news := func() { // again, to look at
				if seen == "false" {
					return
				}
				if _, err := tk.AddComment(access.AsUser("bob"), id, "And the peas?", "Comment"); err != nil {
					t.Fatal(err)
				}
			}
			news()
			data := followKeptData(t, `{"seen": `+seen+`}`)
			looks := func() string {
				b, err := json.Marshal([]any{tk.seenStore.by["alice"], tk.seenStore.byTask[id], tk.seenVersion("alice")})
				if err != nil {
					t.Fatal(err)
				}
				return string(b)
			}
			path := tk.SeenPath("alice")
			blocks := filepath.Join(path, "x") // a folder in the file's place
			failsOnce := func(when string) {
				t.Helper()
				if err := errors.Join(os.Remove(path), os.MkdirAll(blocks, 0o755)); err != nil {
					t.Fatal(err)
				}
				said := plaintest.StderrOf(t, func() {
					for range 3 {
						if _, err := tk.UpdateTask(alice, id, data, ""); (err != nil) != (seen == "false") {
							t.Errorf("%s: answered %v", when, err)
						}
					}
				})
				if n := strings.Count(said, "what alice has seen could not be written"); n != 1 {
					t.Errorf("%s: logged %d times, want once:\n%s", when, n, said)
				}
			}
			before := looks()
			failsOnce("broken")
			if got := looks(); got != before {
				t.Errorf("it counts:\n%s, was\n%s", got, before)
			}
			if err := errors.Join(os.Remove(blocks), os.Remove(path)); err != nil {
				t.Fatal(err)
			}
			if _, err := tk.UpdateTask(alice, id, data, ""); err != nil || looks() == before {
				t.Errorf("tried again: %v, %s", err, looks())
			}
			news()
			failsOnce("broken again once written") // the same fault, said again
		})
	}
}
