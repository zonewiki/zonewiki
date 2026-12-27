package tasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// twinWiki: the team list's file with alice's tasks kept and beside, her
// private one hers, a closed one shut, and another task a hand then put in
// with kept's id, in no version: in the open file, or closed (in closed.json,
// which the history has).
type twinWiki struct {
	*Tasks
	kept, beside, hers *access.Task
	open, closed       string // the list's files
}

const twinText = "Copied by hand"

func newTwinWiki(t *testing.T, closed bool) *twinWiki {
	t.Helper()
	tk := importOpContent(t)
	ph := sharedtest.HoldPages(t, tk)
	w := &twinWiki{Tasks: tk, kept: newTestTask(t, ph, tk, "alice", "kept", false), beside: newTestTask(t, ph, tk, "alice", "beside", false),
		hers: newTestTask(t, ph, tk, "alice", "hers", true)}
	w.open, w.closed = tk.TaskFiles.PathIn(w.kept.Owner, w.kept.List, "tasks.json"), tk.TaskFiles.PathIn(w.kept.Owner, w.kept.List, "closed.json")
	if err := w.set(newTestTask(t, ph, tk, "alice", "shut", false).ID, "completed", true); err != nil || !accesstest.Has(tk.Access, w.closed) {
		t.Fatalf("a closed task: %v, its file there: %v", err, accesstest.Has(tk.Access, w.closed))
	}
	twin := w.kept.Clone()
	twin.Title = twinText
	if closed {
		twin.ClosedAt = "2020-01-02T10:00:00"
		w.byHand(t, w.closed, twin)
	} else {
		w.byHand(t, w.open, twin)
	}
	if w.versionsWith(t, twinText) != 0 {
		t.Fatal("the hand edit is in a version already")
	}
	return w
}

// set: the task's key set to v by alice.
func (w *twinWiki) set(id, key string, v any) error {
	d := jsonobj.Obj{}
	d.Set(key, v)
	_, err := w.UpdateTask(access.AsUser("alice"), id, d, "")
	return err
}

// byHand: add put last in the file at path, in no version; no writer noted.
func (w *twinWiki) byHand(t *testing.T, path string, add *access.Task) {
	t.Helper()
	tasks, ok := taskmodel.Parse([]byte(accesstest.File(t, w.Tasks.Access, path)))
	text, err := taskmodel.Encode(append(tasks, add))
	if err != nil || !ok {
		t.Fatalf("%s: read %v, %v", path, ok, err)
	}
	if storetest.KeptWhole() {
		_, err = w.LandWrites(t.Context(), store.Landing{Draft: true, Writes: []storage.Write{{Rel: accesstest.Rel(w.Tasks.Access, path), Text: &text}}})
	} else {
		err = os.WriteFile(path, []byte(text), 0o666)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// versionsWith: how many versions of the list's files hold text.
func (w *twinWiki) versionsWith(t *testing.T, text string) (n int) {
	t.Helper()
	for _, path := range []string{w.open, w.closed} {
		rel := accesstest.Rel(w.Tasks.Access, path)
		_, h, err := w.HistoryOfRel(rel)
		if err != nil {
			t.Fatal(err)
		}
		var all []storage.Version
		if err := h.Log(t.Context(), storage.LogAsk{Rel: rel}, func(c storage.Change) bool { all = append(all, c.ID); return true }); err != nil {
			t.Fatal(err)
		}
		for _, v := range all {
			if now, err := h.TextAt(t.Context(), v, rel); err == nil && strings.Contains(now, text) {
				n++
			}
		}
	}
	return n
}

// inFiles: the list's files hold text now.
func (w *twinWiki) inFiles(t *testing.T, text string) bool {
	t.Helper()
	return strings.Contains(accesstest.File(t, w.Tasks.Access, w.open)+accesstest.File(t, w.Tasks.Access, w.closed), text)
}

// Of two different tasks a hand left with one id, in no version, every write
// that drops one has it in the history first and tells the log, once, on
// either store.
func TestADroppedTwinIsInTheHistory(t *testing.T) {
	for _, c := range []struct {
		name   string
		closed bool // the twin is in closed.json
		write  func(t *testing.T, w *twinWiki) error
	}{
		{"an edit of it", false, func(t *testing.T, w *twinWiki) error { return w.set(w.kept.ID, "description", "x") }},
		{"an edit of another", false, func(t *testing.T, w *twinWiki) error { return w.set(w.beside.ID, "description", "x") }},
		{"an edit of a private one", false, func(t *testing.T, w *twinWiki) error { return w.set(w.hers.ID, "description", "x") }},
		{"a create", false, func(t *testing.T, w *twinWiki) error {
			d := jsonobj.Obj{}
			d.Set("title", "new")
			d.Set("list", w.kept.List)
			_, err := w.CreateTask(access.AsUser("alice"), d, "Add")
			return err
		}},
		{"its close", false, func(t *testing.T, w *twinWiki) error { return w.set(w.kept.ID, "completed", true) }},
		{"its delete", false, func(t *testing.T, w *twinWiki) error {
			return w.DeleteTask(access.AsUser("alice"), w.kept.ID, "Delete")
		}},
		{"an edit of it, the other closed", true, func(t *testing.T, w *twinWiki) error { return w.set(w.kept.ID, "description", "x") }},
		{"an edit of another, the other closed", true, func(t *testing.T, w *twinWiki) error { return w.set(w.beside.ID, "description", "x") }},
		{"a start, the other closed", true, func(t *testing.T, w *twinWiki) error { w.FileEndedMonths(); return nil }},
	} {
		t.Run(c.name, func(t *testing.T) {
			onEachStore(t, func(t *testing.T) {
				w := newTwinWiki(t, c.closed)
				var err error
				said := plaintest.StderrOf(t, func() { err = c.write(t, w) })
				if err != nil || w.inFiles(t, twinText) {
					t.Fatalf("the write: %v; the other still in the files: %v", err, w.inFiles(t, twinText))
				}
				if n := w.versionsWith(t, twinText); n != 1 {
					t.Errorf("%d versions hold the dropped text, want one", n)
				}
				if strings.Count(said, "different tasks had the one id "+w.kept.ID) != 1 || !strings.Contains(said, "is in the space's history") || strings.Contains(said, twinText) {
					t.Errorf("the log: %q", said)
				}
				again := plaintest.StderrOf(t, func() { err = w.set(w.beside.ID, "description", "again") })
				if err != nil || strings.Contains(again, "different tasks") {
					t.Errorf("the next write: %v, the log %q", err, again)
				}
			})
		})
	}
}

// Where git makes no commit, a write that would drop one is refused and a
// start leaves the file, both logged, nothing changed; once it does again the
// write is made.
func TestADroppedTwinThatCantBeCommittedRefusesTheWrite(t *testing.T) {
	w := newTwinWiki(t, true) // closed in a month that ended, which a start files
	text := func() string {
		return accesstest.File(t, w.Tasks.Access, w.open) + accesstest.File(t, w.Tasks.Access, w.closed)
	}
	was := text()
	refuseCommits(t, w.Tasks)
	for name, write := range map[string]func() error{
		"an edit": func() error { return w.set(w.beside.ID, "description", "x") },
		"a start": func() error { w.FileEndedMonths(); return nil },
	} {
		var err error
		said := plaintest.StderrOf(t, func() { err = write() })
		if (err == nil) != (name == "a start") || !strings.Contains(said, "a write that would drop one is refused") {
			t.Errorf("%s: %v, the log %q", name, err, said)
		}
		if now := text(); now != was {
			t.Errorf("%s changed the file: %s", name, now)
		}
	}
	allowCommits(t, w.Tasks)
	if err := w.set(w.beside.ID, "description", "x"); err != nil || w.versionsWith(t, twinText) != 1 {
		t.Errorf("git back: %v, %d versions with the text", err, w.versionsWith(t, twinText))
	}
}

// Where the newest version has both texts, the write makes no version but its
// own; in a wiki without a history it is made, and the log says the text is
// gone.
func TestADroppedTwinNeedsNoVersionOfItsOwn(t *testing.T) {
	versions := func(w *twinWiki) int { return w.versionsWith(t, `"id"`) }
	t.Run("in the newest version", func(t *testing.T) {
		onEachStore(t, func(t *testing.T) {
			w := newTwinWiki(t, false)
			if err := w.LandTaskDrafts(map[string][]string{"": {w.open}}, false); err != nil || w.versionsWith(t, twinText) != 1 {
				t.Fatalf("the hand edit committed: %v, %d versions", err, w.versionsWith(t, twinText))
			}
			before := versions(w)
			var err error
			said := plaintest.StderrOf(t, func() { err = w.set(w.beside.ID, "description", "x") })
			if err != nil || versions(w) != before+1 || !strings.Contains(said, "is in the space's history") {
				t.Errorf("the write: %v, %d versions more, the log %q", err, versions(w)-before, said)
			}
		})
	})
	t.Run("no history", func(t *testing.T) {
		w := newTwinWiki(t, false)
		w.Cfg.Caps.History = false
		var err error
		said := plaintest.StderrOf(t, func() { err = w.set(w.beside.ID, "description", "x") })
		if err != nil || w.inFiles(t, twinText) || !strings.Contains(said, "isn't kept is gone") {
			t.Errorf("the write: %v, the log %q", err, said)
		}
	})
}

// A history that can't be read is never taken for one that has the text: the
// write is refused, the file as it was.
func TestADroppedTwinWithAnUnreadableHistoryRefusesTheWrite(t *testing.T) {
	storetest.OnDiskOnly(t, "a repository whose HEAD can't be read")
	w := newTwinWiki(t, false)
	was := accesstest.File(t, w.Tasks.Access, w.open)
	head := filepath.Join(w.Cfg.Data, "main", ".git", "HEAD")
	if err := os.WriteFile(head, []byte("damaged\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if kept, err := w.keepTaskText(map[string][]*access.Task{w.open: {w.kept}}); kept || err == nil {
		t.Errorf("the text: kept %v, %v", kept, err)
	}
	if err := w.set(w.beside.ID, "description", "x"); err == nil || accesstest.File(t, w.Tasks.Access, w.open) != was {
		t.Errorf("the write: %v, the file %s", err, accesstest.File(t, w.Tasks.Access, w.open))
	}
}
