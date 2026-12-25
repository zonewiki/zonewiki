package content

import (
	"io"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// uploadRaceFile: an upload's bytes that say when they are first asked
// for: once its place's folder is chosen (StoreUpload's size).
type uploadRaceFile struct {
	*strings.Reader
	asked chan struct{}
}

// Seek: the bytes' own, the first one told.
func (f *uploadRaceFile) Seek(offset int64, whence int) (int64, error) {
	if f.asked != nil {
		close(f.asked)
		f.asked = nil
	}
	return f.Reader.Seek(offset, whence)
}

// An upload to a task sent while a write moves the task to another space
// or deletes it waits for that write, and is asked again after it: it
// lands beside the task's other files in its new space, or is refused as
// for a task its sender doesn't see, nothing of it written anywhere. One
// over a file that went along asks "replace?" again.
func TestAnUploadWaitsForItsTasksMove(t *testing.T) {
	uploadRaceOnStore(t)
}

// TestAnUploadWaitsForItsTasksMove on the SQLite store.
func TestOnSQLiteAnUploadWaitsForItsTasksMove(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	uploadRaceOnStore(t)
}

// uploadRaceOnStore: each upload sent as the first step of the write's
// landing is taken, on the store the test's wikis are kept in.
func uploadRaceOnStore(t *testing.T) {
	toGarden := func(t *testing.T, cn *Content, id string) error {
		return moveTask(cn, "alice", id, "garden/beds", sharedtest.ConfirmOf(t, moveTask(cn, "alice", id, "garden/beds", ""), "garden/beds"))
	}
	deleted := func(t *testing.T, cn *Content, id string) error {
		return cn.DeleteTask(access.AsUser("alice"), id, commitwords.TaskDeleted.Say())
	}
	type storing func(cn *Content, ph shared.PagesHeld, user access.Asker, at place.Place, f io.ReadSeeker, seen shared.UploadSeen) (string, error)
	person := func(cn *Content, ph shared.PagesHeld, user access.Asker, at place.Place, f io.ReadSeeker, _ shared.UploadSeen) (string, error) {
		return "scan.png", cn.StoreUpload(ph, user, at, "scan.png", f, "", shared.UploadSeen{})
	}
	over := func(cn *Content, ph shared.PagesHeld, user access.Asker, at place.Place, f io.ReadSeeker, seen shared.UploadSeen) (string, error) {
		return "plan.png", cn.StoreUpload(ph, user, at, "plan.png", f, "", seen)
	}
	assistant := func(cn *Content, ph shared.PagesHeld, user access.Asker, at place.Place, f io.ReadSeeker, _ shared.UploadSeen) (string, error) {
		return cn.StoreFreeUpload(ph, user, at, "plan.png", f, "")
	}
	landed := func(err error) bool { return err == nil }
	unseen := func(err error) bool { // as a task its sender doesn't see
		pe, ok := refusal.RefusalOf(err)
		return ok && pe.Kind == refusal.RefusedNotFound && pe.Text() == "No such task"
	}
	for name, c := range map[string]struct {
		sender string
		write  func(t *testing.T, cn *Content, id string) error
		store  storing
		lands  string // its name in the new space's folder; "": not written
		answer func(err error) bool
	}{
		"a person's file goes to the new space":             {"alice", toGarden, person, "scan.png", landed},
		"an assistant's takes a name free in the new space": {"alice", toGarden, assistant, "plan-2.png", landed},
		"over a file that went along: asked again":          {"alice", toGarden, over, "", pages.UploadedMeanwhile},
		"a sender not in the new space":                     {"carol", toGarden, person, "", unseen},
		"an assistant's sender not in the new space":        {"carol", toGarden, assistant, "", unseen},
		"the task deleted":                                  {"alice", deleted, person, "", unseen},
	} {
		t.Run(name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			storetest.GitOn(t, cn.Store)
			var id string
			cn.WithPagesLocked(func(ph shared.PagesHeld) { id = newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board").ID })
			garden := place.SpaceFolder("garden")
			accesstest.ByHand(t, cn.Access, layouttest.TaskUpload(layouttest.Main, id, "plan.png"), plaintest.TextPtr("plan"))

			sender := access.AsUser(c.sender)
			at, ok := cn.TaskUploadPlace(sender, id, false)
			if !ok {
				t.Fatalf("%s doesn't see the task before it moves", c.sender)
			}
			seen, there, err := cn.SeeUpload(at, "plan.png")
			if err != nil || !there {
				t.Fatalf("the task's file: %v %v", there, err)
			}
			file := &uploadRaceFile{Reader: strings.NewReader("late"), asked: make(chan struct{})}
			asked := file.asked
			var stored string
			var refused error
			done := make(chan struct{})
			sent := false
			cn.Steps = func(store.Step, store.Landing) error {
				if sent {
					return nil
				}
				sent = true
				go func() {
					defer close(done)
					cn.WithPagesLocked(func(ph shared.PagesHeld) { stored, refused = c.store(cn, ph, sender, at, file, seen) })
				}()
				select {
				case <-asked:
					t.Error("the upload chose its folder while the task's write was landing")
				case <-time.After(200 * time.Millisecond): // it waits
				}
				return nil
			}
			if err := c.write(t, cn, id); err != nil {
				t.Fatal(err)
			}
			if !sent {
				t.Fatal("the write landed without a step")
			}
			<-done

			for _, space := range []string{layouttest.Main, garden} {
				for _, n := range []string{"scan.png", "plan.png", "plan-2.png"} {
					if got := uploadLandingFile(t, cn, layouttest.TaskUpload(space, id, n)); (got == "late") != (c.lands == n && space == garden) {
						t.Errorf("%s in %s holds %q", n, space, got)
					}
				}
			}
			if !c.answer(refused) || c.lands != "" && stored != c.lands {
				t.Errorf("stored as %q (%v), want %q", stored, refused, c.lands)
			}
		})
	}
}
