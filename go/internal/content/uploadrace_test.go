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
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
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
// or deletes it waits for that write, and is asked again after it: the task
// it was sent to is there no more, so it is refused and nothing of it is
// written anywhere, neither in the task's new space, whoever sees it there,
// nor with another task of the id.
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
	deletedOfTwo := func(t *testing.T, cn *Content, id string) error {
		return cn.DeleteTask(access.AsUser("alice"), place.TaskRefText(id, taskmodel.SharedOwner()), commitwords.TaskDeleted.Say())
	}
	for name, c := range map[string]struct {
		sender string
		write  func(t *testing.T, cn *Content, id string) error
		store  storing
		twin   bool // garden has a task of the id too
	}{
		"a person's file":                            {"alice", toGarden, person, false},
		"an assistant's":                             {"alice", toGarden, assistant, false},
		"over a file that went along":                {"alice", toGarden, over, false},
		"a sender not in the new space":              {"carol", toGarden, person, false},
		"an assistant's sender not in the new space": {"carol", toGarden, assistant, false},
		"the task deleted":                           {"alice", deleted, person, false},
		"the task deleted, garden's stays":           {"alice", deletedOfTwo, person, true},
	} {
		t.Run(name, func(t *testing.T) {
			cn := taskMoveWiki(t)
			storetest.GitOn(t, cn.Store)
			var id string
			cn.WithPagesLocked(func(ph shared.PagesHeld) { id = newTestTask(t, ph, cn, "alice", "Sow", false, "list", "board").ID })
			garden := place.SpaceFolder("garden")
			accesstest.ByHand(t, cn.Access, layouttest.TaskUpload(layouttest.Main, id, "plan.png"), plaintest.TextPtr("plan"))

			sender := access.AsUser(c.sender)
			if c.twin {
				accesstest.ByHand(t, cn.Access, layouttest.TasksFile(garden), plaintest.TextPtr(`[{"id":"`+id+`","title":"Sow","created_at":"2026-01-01T00:00:00Z"}]`))
			}
			at, err := cn.TaskUploadPlace(sender, place.TaskRefText(id, taskmodel.SharedOwner()), false)
			if err != nil {
				t.Fatalf("%s doesn't see the task before it moves: %v", c.sender, err)
			}
			seen, there, err := cn.SeeUpload(at, "plan.png")
			if err != nil || !there {
				t.Fatalf("the task's file: %v %v", there, err)
			}
			file := &uploadRaceFile{Reader: strings.NewReader("late"), asked: make(chan struct{})}
			asked := file.asked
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
					cn.WithPagesLocked(func(ph shared.PagesHeld) { _, refused = c.store(cn, ph, sender, at, file, seen) })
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
					if got := uploadLandingFile(t, cn, layouttest.TaskUpload(space, id, n)); got == "late" {
						t.Errorf("%s in %s holds %q", n, space, got)
					}
				}
			}
			if pe, ok := refusal.RefusalOf(refused); !ok || pe.Kind != refusal.RefusedNotFound || !strings.Contains(pe.Text(), "moved or deleted meanwhile") {
				t.Errorf("answered %v", refused)
			}
		})
	}
}
