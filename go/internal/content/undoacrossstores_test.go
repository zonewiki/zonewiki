package content

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// undoAcrossLand: rel written with text by alice, in a landing of its
// store's own; that store's newest version, it.
func undoAcrossLand(t *testing.T, cn *Content, rel, text, message string) storage.VersionAt {
	t.Helper()
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject(message),
		Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	key := storage.StoreKey(strings.SplitN(rel, "/", 2)[0])
	return storage.VersionAt{Store: key, ID: versionsPrintedHead(t, cn, key)}
}

// undoAcrossFile: the file rel's text ("" where it isn't there).
func undoAcrossFile(cn *Content, rel string) string {
	b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// undoAcrossLog: the store key's newest commit's message, whole.
func undoAcrossLog(t *testing.T, cn *Content, key storage.StoreKey) string {
	t.Helper()
	h, err := cn.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	head, err := h.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c, err := h.Change(context.Background(), head)
	if err != nil {
		t.Fatal(err)
	}
	return c.Message
}

// Bob, who sees main and not dev, asking to undo main's change with
// dev's is answered for dev's word for word as for a change dev never
// had, whichever comes first: never as a second space, nothing undone.
func TestUndoUnseenStoreStillNoChange(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main", "bob:main")
	bob := access.AsUser("bob")
	devEdit := storage.VersionAt{Store: "dev", ID: devHead}
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	if err := cn.CheckUndo(bob, []storage.VersionAt{mainEdit}); err != nil {
		t.Fatalf("bob's undo of main's change alone: %v", err)
	}
	madeUp := storage.VersionAt{Store: "dev", ID: storage.Version(strings.Repeat("e", len(devHead)))}
	ph := sharedtest.HoldPages(t, cn)
	for _, order := range [][2]storage.VersionAt{{mainEdit, devEdit}, {devEdit, mainEdit}} {
		_, err := cn.UndoChangesOp(ph, bob, order[:], "", nil)
		vsNone := [2]storage.VersionAt{order[0], order[1]}
		for i := range vsNone {
			if vsNone[i] == devEdit {
				vsNone[i] = madeUp
			}
		}
		_, none := cn.UndoChangesOp(ph, bob, vsNone[:], "", nil)
		rf, ok := refusal.RefusalOf(err)
		switch {
		case err == nil || none == nil:
			t.Fatalf("bob's undo of %v: %v; for no change: %v", order, err, none)
		case errors.Is(err, storage.ErrAcrossStores) || !ok || rf.Kind != refusal.RefusedNotFound:
			t.Errorf("bob's undo of %v: %v; want as no change", order, err)
		case strings.ReplaceAll(err.Error(), devEdit.String(), madeUp.String()) != none.Error():
			t.Errorf("bob's undo of %v: %q; for no change %q", order, err, none)
		}
	}
	for key, want := range map[storage.StoreKey]storage.Version{"dev": devHead, "main": mainEdit.ID} {
		if now := versionsPrintedHead(t, cn, key); now != want {
			t.Errorf("%s's head moved to %s: undone", key, now)
		}
	}
}

// Changes of two spaces asked together are refused before anything is
// planned, by the operation and by Changes' check, whatever they changed
// and whichever comes first, in words naming no space: no store has a new
// commit. Each space's by themselves are undone.
func TestAnUndoOfChangesInTwoSpacesIsRefused(t *testing.T) {
	cn, devPage := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	mainPage := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	upload := func(key string) storage.VersionAt {
		undoAcrossLand(t, cn, layouttest.Uploads(key, "x.bin"), "one", "Upload")
		return undoAcrossLand(t, cn, layouttest.Uploads(key, "x.bin"), "two", "Upload again")
	}
	devUpload, mainUpload := upload("dev"), upload("main")
	inDev, _ := undoAcrossDevTask(t, ph, cn, "", "In dev")
	devTask := undoAcrossRetitle(t, cn, inDev.ID, "In dev again", "dev")
	inMain := newTestTask(t, ph, cn, "alice", "In main", false)
	mainTask := undoAcrossRetitle(t, cn, inMain.ID, "In main again", "main")
	devEdit := storage.VersionAt{Store: "dev", ID: devPage}
	heads := map[storage.StoreKey]storage.Version{"dev": devTask.ID, "main": mainTask.ID}
	for name, vs := range map[string][]storage.VersionAt{
		"a page each":           {devEdit, mainPage},
		"main's first":          {mainPage, devEdit},
		"an upload each":        {devUpload, mainUpload},
		"a task each":           {devTask, mainTask},
		"two of dev, one there": {devEdit, devTask, mainUpload},
	} {
		_, undoErr := cn.UndoChangesOp(ph, alice, vs, "", func([]string) error { t.Errorf("%s: planned", name); return nil })
		for door, err := range map[string]error{"UndoChangesOp": undoErr, "CheckUndo": cn.CheckUndo(alice, vs)} {
			if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedConflict || err.Error() != "These changes are in more than one space: undo the changes of each space by themselves." {
				t.Errorf("%s of %s: %v; want them undone a space at a time", door, name, err)
			}
		}
	}
	for key, head := range heads {
		if now := versionsPrintedHead(t, cn, key); now != head {
			t.Errorf("%s's head moved to %s: undone", key, now)
		}
	}
	for _, vs := range [][]storage.VersionAt{{devEdit, devUpload, devTask}, {mainTask, mainPage, mainUpload, mainPage}} {
		if _, err := cn.UndoChangesOp(ph, alice, vs, "", nil); err != nil {
			t.Errorf("the undo of %v, one space's: %v", vs, err)
		}
	}
	for rel, want := range map[string]string{"dev/b.md": "# B\n", "main/a.md": "# A\n",
		layouttest.Uploads("dev", "x.bin"): "one", layouttest.Uploads("main", "x.bin"): "one"} {
		if got := undoAcrossFile(cn, rel); got != want {
			t.Errorf("%s after each space's undo: %q; want %q", rel, got, want)
		}
	}
	if open := openByID(cn, "alice"); open[inDev.ID] == nil || open[inDev.ID].Title != "In dev" || open[inMain.ID] == nil || open[inMain.ID].Title != "In main" {
		t.Errorf("the tasks after each space's undo: %+v, %+v; want their titles back", open[inDev.ID], open[inMain.ID])
	}
}

// undoAcrossDevTask: a task titled title in a dev list of alice's,
// committed in dev; the list made first where list is "" (its ref
// handed back, for the next).
func undoAcrossDevTask(t *testing.T, ph shared.PagesHeld, cn *Content, list, title string) (*access.Task, string) {
	t.Helper()
	alice := access.AsUser("alice")
	if list == "" {
		var err error
		if list, err = cn.CreateListOp(ph, alice, "devboard", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	}
	data := jsonobj.Obj{}
	data.Set("title", title)
	data.Set("list", list)
	task, err := cn.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	return task, list
}

// undoAcrossRetitle: alice's edit of the task id's title; the head of
// the store key after it.
func undoAcrossRetitle(t *testing.T, cn *Content, id, title string, key storage.StoreKey) storage.VersionAt {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	if _, err := cn.UpdateTask(access.AsUser("alice"), id, data, ""); err != nil {
		t.Fatal(err)
	}
	return storage.VersionAt{Store: key, ID: versionsPrintedHead(t, cn, key)}
}

// laterPartTakenBack: Steps failing a sequence's later part as the git
// store answers a landing taken back in part.
func laterPartTakenBack(step store.Step, _ store.Landing) error {
	if step != store.StepLand {
		return nil
	}
	return pagefiles.NotCommitted(fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack))
}
