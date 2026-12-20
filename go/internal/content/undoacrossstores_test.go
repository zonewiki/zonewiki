package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// undoAcrossLand: rel written with text by alice, in a landing of its
// store's own; that store's newest version, it.
func undoAcrossLand(t *testing.T, cn *Content, rel, text, message string) storage.VersionAt {
	t.Helper()
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: message,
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

// An undo of alice's change in dev and her change in main lands in both
// stores, a part each (a sequence, Zone-Step), each part saying only the
// change made in its store; Changes' check lets it through, and the
// version it answers is the first part's, dev's (key order).
func TestUndoChangesAcrossStores(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main")
	devEdit := storage.VersionAt{Store: "dev", ID: devHead}
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	alice, vs := access.AsUser("alice"), []storage.VersionAt{mainEdit, devEdit}
	if err := cn.CheckUndo(alice, vs); err != nil {
		t.Fatalf("CheckUndo of a change in each store: %v", err)
	}
	done, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), alice, vs, "", nil)
	if err != nil {
		t.Fatalf("UndoChangesOp of a change in each store: %v", err)
	}
	for rel, want := range map[string]string{"dev/b.md": "# B\n", "main/a.md": "# A\n"} {
		if got := undoAcrossFile(cn, rel); got != want {
			t.Errorf("%s after the undo: %q; want %q", rel, got, want)
		}
	}
	ids := map[string]bool{}
	for key, c := range map[storage.StoreKey]storage.VersionAt{"dev": devEdit, "main": mainEdit} {
		msg := undoAcrossLog(t, cn, key)
		subject := map[storage.StoreKey]string{"dev": "Edit b", "main": "Edit a"}[key]
		if want := commitwords.ChangeUndone.Say(c.ID.Short(), subject); !strings.HasPrefix(msg, want+"\n") {
			t.Errorf("%s's undo says %q; want %q", key, msg, want)
		}
		m := history.CommitMarkOfMessage(msg)
		if m.Step == "" || m.Move != "" {
			t.Errorf("%s's undo marked %+v; want a Zone-Step", key, m)
		}
		ids[m.Step] = true
	}
	if len(ids) != 1 {
		t.Errorf("the parts name %d sequences; want one", len(ids))
	}
	if done.Sha.Store != "dev" || done.Sha.ID != versionsPrintedHead(t, cn, "dev") {
		t.Errorf("the undo answers %v; want dev's new head", done.Sha)
	}
}

// Bob, who sees main and not dev, asking to undo main's change with
// dev's is answered for dev's word for word as for a change dev never
// had, whichever comes first: never as a second space, nothing undone.
func TestUndoUnseenStoreStillNoChange(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main", "bob:main")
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

// An undo that would put back an upload's bytes in dev and another's in
// main is refused whole, by the operation and by Changes' check, in
// words naming no space: they are undone one space at a time.
func TestUndoTwoUploadPartsRefused(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	var vs []storage.VersionAt
	for _, key := range []string{"dev", "main"} {
		rel := layouttest.Uploads(key, "x.bin")
		undoAcrossLand(t, cn, rel, "one", "Upload")
		vs = append(vs, undoAcrossLand(t, cn, rel, "two", "Upload again"))
	}
	heads := map[storage.StoreKey]storage.Version{"dev": vs[0].ID, "main": vs[1].ID}
	ph := sharedtest.HoldPages(t, cn)
	_, undoErr := cn.UndoChangesOp(ph, alice, vs, "", nil)
	for name, err := range map[string]error{"UndoChangesOp": undoErr, "CheckUndo": cn.CheckUndo(alice, vs)} {
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedConflict || err.Error() != "These changes put back uploads in more than one space: undo these one space at a time." {
			t.Errorf("%s of an upload in dev and one in main: %v; want them undone one space at a time", name, err)
		}
	}
	for key, head := range heads {
		if now := versionsPrintedHead(t, cn, key); now != head {
			t.Errorf("%s's head moved to %s: undone", key, now)
		}
		if got := undoAcrossFile(cn, layouttest.Uploads(string(key), "x.bin")); got != "two" {
			t.Errorf("%s's upload: %q", key, got)
		}
	}
	// One space at a time, each is undone.
	for _, v := range vs {
		if _, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{v}, "", nil); err != nil {
			t.Errorf("the undo of %v alone: %v", v, err)
		}
	}
}

// An undo of alice's edit of a dev task and her edit in main names the
// task in dev's part alone (its trailer), whose task file it writes;
// main's part names none. The task is as before the edit.
func TestUndoChangesAcrossStoresNameEachPartsTasks(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	withGroups(t, cn, nil, "alice:dev,main")
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, alice, "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	data := jsonobj.Obj{}
	data.Set("title", "Before")
	data.Set("list", ref)
	task, err := cn.CreateTask(alice, data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	edit := jsonobj.Obj{}
	edit.Set("title", "After")
	if _, err := cn.UpdateTask(alice, task.ID, edit, ""); err != nil {
		t.Fatal(err)
	}
	vs := []storage.VersionAt{{Store: "dev", ID: versionsPrintedHead(t, cn, "dev")}, undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")}
	if _, err := cn.UndoChangesOp(ph, alice, vs, "", nil); err != nil {
		t.Fatalf("UndoChangesOp of a task's edit in dev and a page's in main: %v", err)
	}
	trailer := "Task: " + task.ID
	if msg := undoAcrossLog(t, cn, "dev"); !strings.Contains(msg, trailer) {
		t.Errorf("dev's part: %q; want it naming %s", msg, trailer)
	}
	if msg := undoAcrossLog(t, cn, "main"); strings.Contains(msg, "Task:") {
		t.Errorf("main's part: %q; want no task named", msg)
	}
	if got := openByID(cn, "alice")[task.ID]; got == nil || got.Title != "Before" {
		t.Errorf("the task after the undo: %+v; want its title back", got)
	}
}
