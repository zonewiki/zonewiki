package content

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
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

// An undo of alice's change in dev and her change in main lands in both
// stores, a part each (a sequence, Zone-Step), each part saying only the
// change made in its store; Changes' check lets it through, and the
// version it answers is the first part's, dev's (key order).
func TestUndoChangesAcrossStores(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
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
		if want := commitwords.ChangeUndone.Say(c.ID.Short(), subject); !strings.HasPrefix(msg, string(want+"\n")) {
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

// An undo that would put back an upload's bytes in dev and another's in
// main is refused whole, by the operation and by Changes' check, in
// words naming no space: they are undone one space at a time.
func TestUndoTwoUploadPartsRefused(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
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
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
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

// An undo that takes away a task alice made in dev and puts back her
// edit of a main task names the dev task in dev's part alone: main's
// history never names a task of dev's.
func TestUndoAcrossStoresTaskGoneNamedInItsStoreAlone(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	ph := sharedtest.HoldPages(t, cn)
	secret, _ := undoAcrossDevTask(t, ph, cn, "", "Secret")
	made := storage.VersionAt{Store: "dev", ID: versionsPrintedHead(t, cn, "dev")}
	shared := newTestTask(t, ph, cn, "alice", "Shared", false)
	edit := undoAcrossRetitle(t, cn, shared.ID, "Shared again", "main")
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), []storage.VersionAt{made, edit}, "", nil); err != nil {
		t.Fatalf("UndoChangesOp: %v", err)
	}
	if msg := undoAcrossLog(t, cn, "main"); strings.Contains(msg, secret.ID) || !strings.Contains(msg, "Task: "+shared.ID) {
		t.Errorf("main's part: %q; want its own task named, never dev's %s", msg, secret.ID)
	}
	if msg := undoAcrossLog(t, cn, "dev"); !strings.Contains(msg, "Task: "+secret.ID) {
		t.Errorf("dev's part: %q; want %s named", msg, secret.ID)
	}
}

// An undo of a dev task's edit and two edits of a main task, the first
// change asked being dev's, orders the main task's two by main's own
// history: undone, both tasks as before.
func TestUndoAcrossStoresTaskChangedTwiceInAnotherStore(t *testing.T) {
	cn, _ := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	ph := sharedtest.HoldPages(t, cn)
	x, _ := undoAcrossDevTask(t, ph, cn, "", "X")
	y := newTestTask(t, ph, cn, "alice", "Y", false)
	vs := []storage.VersionAt{undoAcrossRetitle(t, cn, x.ID, "X2", "dev"),
		undoAcrossRetitle(t, cn, y.ID, "Y2", "main"), undoAcrossRetitle(t, cn, y.ID, "Y3", "main")}
	if _, err := cn.UndoChangesOp(ph, access.AsUser("alice"), vs, "", nil); err != nil {
		t.Fatalf("UndoChangesOp: %v", err)
	}
	open := openByID(cn, "alice")
	if open[x.ID] == nil || open[x.ID].Title != "X" || open[y.ID] == nil || open[y.ID].Title != "Y" {
		t.Errorf("after the undo: %+v, %+v; want X and Y", open[x.ID], open[y.ID])
	}
}

// An undo whose second part (main's) fails to land after dev's did is
// answered as made, with dev's version, saying the rest is undone at
// the next start: never as a failure, which would have it asked again. One
// placed whose sync failed holds the undone text, uncommitted, which is said:
// the start doesn't finish it, and main's page to go stays, named as not undone.
func TestUndoAcrossStoresMadeInPartIsAnsweredDone(t *testing.T) {
	for step, rest := range map[storage.Step]history.UndoRest{store.StepLand: history.UndoRestUnfinished, storage.StepSync: history.UndoRestUnsure} {
		t.Run(string(step), func(t *testing.T) { undoAcrossInPart(t, step, rest) })
	}
}

// undoAcrossInPart: TestUndoAcrossStoresMadeInPartIsAnsweredDone, main's part
// failing at the step at, rest said of it.
func undoAcrossInPart(t *testing.T, at storage.Step, rest history.UndoRest) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	mainMade := undoAcrossLand(t, cn, "main/c.md", "# C\n", "Make c")
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == at && slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == "main/a.md" }) {
			return errors.New("the disk is full")
		}
		return nil
	}
	done, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []storage.VersionAt{{Store: "dev", ID: devHead}, mainEdit, mainMade}, "", nil)
	cn.Steps = nil
	if err != nil || done == nil || done.Sha.Store != "dev" || done.Sha.ID != versionsPrintedHead(t, cn, "dev") || done.Rest == "" {
		t.Fatalf("a part-done undo: %+v, %v; want done in dev, the rest said", done, err)
	}
	text, left := "# A\n\nmore\n", []string(nil)
	if rest == history.UndoRestUnsure {
		text, left = "# A\n", []string{"main/c"}
	}
	if done.Rest != rest || !slices.Equal(done.Left, left) {
		t.Errorf("a part-done undo's rest: %q, left %q; want %q, %q", done.Rest, done.Left, rest, left)
	}
	if a, c := undoAcrossFile(cn, "main/a.md"), undoAcrossFile(cn, "main/c.md"); a != text || c != "# C\n" {
		t.Errorf("after the part-done undo main/a %q, main/c %q; want %q and c there", a, c, text)
	}
	if got := undoAcrossFile(cn, "dev/b.md"); got != "# B\n" {
		t.Errorf("dev/b after the part-done undo: %q", got)
	}
}

// An undo whose first part isn't committed and whose second waits for the
// next start answers both: the failed commit, and the rest unfinished.
func TestUndoAcrossStoresUncommittedAndInPartSaysBoth(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, "dev"))
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepLand && strings.Contains(string(l.Message), "Edit a") {
			return errors.New("the disk is full")
		}
		return nil
	}
	done, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []storage.VersionAt{{Store: "dev", ID: devHead}, mainEdit}, "", nil)
	if !errors.Is(err, storage.ErrNotCommitted) || done == nil || done.Rest != history.UndoRestUnfinished {
		t.Errorf("answered %+v, %v; want not committed, the rest unfinished", done, err)
	}
}

// undoRest says of a sequence's parts not made what becomes of them: left
// where a file there changed, else unfinished; nothing of a landing made
// whole (committed or not), or of one not a sequence. Beside a rest, a part
// not committed, the first or one after it, is said too (partUncommitted).
func TestUndoRestOfASequence(t *testing.T) {
	inPart := pagefiles.MadeInPart("a change across stores made in part", errors.New("killed"))
	uncommitted := pagefiles.NotCommitted(storage.ErrNotCommitted)
	middle := errors.Join(inPart, uncommitted)
	for _, c := range []struct {
		seq  store.SequenceLanded
		made string
		err  error
		want history.UndoRest
	}{
		{store.SequenceLanded{ID: "s"}, "v", pagefiles.MadeInPart("a part made", storage.ErrChanged), history.UndoRestLeft},
		{store.SequenceLanded{ID: "s"}, "v", pagefiles.MadeInPart("a part made", fmt.Errorf("%w: %w", storage.ErrChanged, storage.ErrUnsure)), history.UndoRestUnsure},
		{store.SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, "v", pagefiles.MadeInPart("a loss left, one unsure", errors.Join(storage.ErrChanged, storage.ErrUnsure)), history.UndoRestLeft},
		{store.SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, "v", inPart, history.UndoRestLeft},
		{store.SequenceLanded{ID: "s", Pending: []storage.StoreKey{"main"}}, "v", inPart, history.UndoRestUnfinished},
		{store.SequenceLanded{ID: "s"}, "v", nil, ""},
		{store.SequenceLanded{ID: "s"}, "v", errors.New("refused"), ""},
		{store.SequenceLanded{ID: "s"}, "", inPart, history.UndoRestUnfinished},
		{store.SequenceLanded{ID: "s", Pending: []storage.StoreKey{"main"}}, "", uncommitted, history.UndoRestUnfinished},
		{store.SequenceLanded{ID: "s", Left: []storage.StoreKey{"main"}}, "", uncommitted, history.UndoRestLeft},
		{store.SequenceLanded{ID: "s"}, "", uncommitted, ""},
		{store.SequenceLanded{}, "v", inPart, ""},
		{store.SequenceLanded{ID: "s", Pending: []storage.StoreKey{"main"}}, "v", middle, history.UndoRestUnfinished},
		{store.SequenceLanded{ID: "s"}, "v", uncommitted, history.UndoRestUnfinished}, // in place whole: the rest says it
	} {
		if said := partUncommitted(c.seq, c.err) != nil; said != (len(c.seq.Pending)+len(c.seq.Left) > 0 && errors.Is(c.err, storage.ErrNotCommitted)) {
			t.Errorf("partUncommitted(%+v, %v) says it: %t", c.seq, c.err, said)
		}
		if got := undoRest(c.seq, c.made, c.err); got != c.want {
			t.Errorf("undoRest(%+v, %q, %v) = %q, want %q", c.seq, c.made, c.err, got, c.want)
		}
	}
}

// An undo whose part in main is left, as main/a changed after dev's part
// landed and before main's, says main/a not undone, by name, and doesn't
// list it as undone: the user sees which change is still to undo.
func TestUndoAcrossStoresLeftPartNamedNotUndone(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepPart && strings.Contains(string(l.Message), "Edit b") {
			return os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "a.md"), []byte("# A\n\nchanged meanwhile\n"), 0o644)
		}
		return nil
	}
	done, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []storage.VersionAt{{Store: "dev", ID: devHead}, mainEdit}, "", nil)
	cn.Steps = nil
	if err != nil || done == nil || done.Sha.Store != "dev" {
		t.Fatalf("an undo whose main part is left: %+v, %v; want done in dev", done, err)
	}
	if done.Rest != history.UndoRestLeft || !slices.Equal(done.Left, []string{"main/a"}) || slices.Contains(done.Back, "main/a") {
		t.Errorf("an undo whose main part is left: rest %q, left %q, back %q; want main/a left alone", done.Rest, done.Left, done.Back)
	}
	if says := history.UndoneSays(done); !strings.Contains(says, "meanwhile: main/a.") || strings.Contains(says, "main/a as before") {
		t.Errorf("UndoneSays: %q; want main/a named as not undone", says)
	}
}

// Changes' "Undone:" of an undo in two stores (UndoneSaid, of the parts
// the web's undoneOnTop groups by their Step) says the parts its reader
// sees whole and may undo, and drops one they don't (a part Changes only
// tells them of, CommitSaid's told row, which keeps its Step): the
// sentence of the rest stays, never lost for the whole undo, and never
// names what is in the part dropped.
func TestUndoneSaidDropsAPartItsReaderMayNotUndo(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	alice := access.AsUser("alice")
	if _, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), alice, []storage.VersionAt{{Store: "dev", ID: devHead}, mainEdit}, "", nil); err != nil {
		t.Fatal(err)
	}
	parts := []string{
		storage.VersionAt{Store: "dev", ID: versionsPrintedHead(t, cn, "dev")}.String(),
		storage.VersionAt{Store: "main", ID: versionsPrintedHead(t, cn, "main")}.String(),
	}
	if said := cn.UndoneSaid(alice, "", parts...); !strings.Contains(said, "dev/b") || !strings.Contains(said, "main/a") {
		t.Fatalf("UndoneSaid of both parts: %q; want both named", said)
	}
	accesstest.Groups(t, cn.Access, nil, "alice:main")
	if said := cn.UndoneSaid(alice, "", parts...); !strings.Contains(said, "main/a") || strings.Contains(said, "dev/b") {
		t.Errorf("UndoneSaid with dev's part no longer alice's to undo: %q; want main/a alone", said)
	}
	if said := cn.UndoneSaid(alice, "", parts[0]); said != "" {
		t.Errorf("UndoneSaid of dev's part alone: %q; want nothing", said)
	}
}

// laterPartTakenBack: Steps failing a sequence's later part as the git
// store answers a landing taken back in part.
func laterPartTakenBack(step store.Step, _ store.Landing) error {
	if step != store.StepLand {
		return nil
	}
	return pagefiles.NotCommitted(fmt.Errorf("%w: %w: denied", storage.ErrNotCommitted, storage.ErrTakeBack))
}

// An undo whose second part (main's) is taken back in part says main/a
// not undone, as where it changed: never that the next start undoes it.
func TestUndoAcrossStoresLaterPartTakenBackIsLeft(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	cn.Steps = laterPartTakenBack
	done, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []storage.VersionAt{{Store: "dev", ID: devHead}, mainEdit}, "", nil)
	cn.Steps = nil
	if err != nil || done == nil || done.Rest != history.UndoRestLeft || !slices.Equal(done.Left, []string{"main/a"}) {
		t.Fatalf("an undo whose main part is taken back in part: %+v, %v; want main/a left", done, err)
	}
}
