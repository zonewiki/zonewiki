package taskfiles

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// landedRels: the rels a landing changes or commits: its writes', in
// their order, each once, then its Also.
func landedRels(l storage.Landing) []string {
	var rels []string
	for _, w := range l.Writes {
		for _, rel := range []string{w.Rel, w.From} {
			if rel != "" && !slices.Contains(rels, rel) {
				rels = append(rels, rel)
			}
		}
	}
	return append(rels, l.Also...)
}

// A store on a temp folder: users alice and bob, the clock at 2026-06-01,
// and its commits recorded.
type fixture struct {
	*Store
	root    string
	commits []string                   // "user|message|file file": each landing's rels
	lander  storage.Store              // the store its landings go to (Land), read through
	touched [][]string                 // the tasks each commit named, by id
	viewer  string                     // who may not write
	groups  func(user string) []string // the groups a user is in (inGroups)
	now     time.Time                  // the clock
}

// rewrittenWords and archivedWords: the commit subjects the wiki gives
// ArchiveOldClosed (its table of commit wordings), as it says them.
const (
	rewrittenWords = "Write the task files in Zonewiki's format"
	archivedWords  = "Archive closed tasks"
)

func newStore(t testing.TB, users ...string) *fixture {
	t.Helper()
	return newStoreAt(t, t.TempDir(), users...)
}

// newStoreAt: newStore on the folder root.
func newStoreAt(t testing.TB, root string, users ...string) *fixture {
	t.Helper()
	f := &fixture{root: root, groups: func(string) []string { return nil }, now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)}
	st := tasksFilesStore(t, f.root)
	f.lander = st
	f.Store = &Store{
		Root:        func() string { return f.root },
		Storage:     func() storage.Files { return st.Files() },
		Folder:      keptIn,
		FolderOwner: keeperOf,
		Users:       func() []string { return users },
		Places: func(user asker.Asker) ([]Owner, bool) {
			owners := []Owner{taskmodel.SharedOwner()}
			if slices.Contains(users, user.Name) {
				owners = append(owners, taskmodel.UserOwner(user.Name))
			}
			for _, g := range f.groups(user.Name) {
				owners = append(owners, taskmodel.SpaceOwner(g))
			}
			return owners, false
		},
		MayWrite: func(asks asker.Asker, _ ...Owner) error {
			user := asks.Name
			if user != "" && user == f.viewer {
				return errors.New("read only")
			}
			return nil
		},
		Land: func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
			f.touched = append(f.touched, tasks.IDs())
			f.commits = append(f.commits, user+"|"+string(message)+"|"+strings.Join(landedRels(l), " "))
			return st.Land(context.Background(), l)
		},
		Now: func() time.Time { return f.now },
	}
	return f
}

// inGroups: the groups there are (EveryGroup), names, and who is in them:
// users, or everyone where none is named.
func (f *fixture) inGroups(names []string, users ...string) {
	f.EveryGroup = func() []string { return names }
	f.groups = func(user string) []string {
		if len(users) > 0 && !slices.Contains(users, user) {
			return nil
		}
		return names
	}
}

// keptIn, keeperOf: where the fixture keeps an owner's files and whose a
// folder is: the shared owner's in main, a user's in ~/<user>/home, a
// group's in its space's folder. They stand in for the wiki's OwnerFolder
// and FolderOwner in a store per space (go/internal/place/folders.go), cut
// down: a user's private spaces (~/<user>/<space>) are left out, keeperOf
// says no owner for them where FolderOwner names the private space's
// owner, since no case here keeps task files there. They are copies, since
// the store knows no folder's name (place imports this package): so this
// package's cases of a user's folder against a group's (TestFileOwner)
// test these copies, and the layout's own are tested where they are, in
// go/internal/place.
func keptIn(owner Owner) string {
	if owner.Shared() {
		return "main"
	}
	if g, ok := owner.Group(); ok {
		return g
	}
	if u, ok := owner.User(); ok {
		return "~/" + u + "/home"
	}
	return ""
}

func keeperOf(folder string) (Owner, bool) {
	user, mine := strings.CutPrefix(folder, "~/")
	switch {
	case folder == "main":
		return taskmodel.SharedOwner(), true
	case mine:
		name, space, _ := strings.Cut(user, "/")
		if name != "" && space == "home" && taskmodel.UserOwner(name).Private() {
			return taskmodel.UserOwner(name), true
		}
	case folder != "" && folder != "spaces" && !strings.Contains(folder, "/") && !strings.HasPrefix(folder, "~"):
		return taskmodel.SpaceOwner(folder), true
	}
	return taskmodel.SharedOwner(), false
}

func task(id string, owner Owner, closedAt string) *Task {
	return &Task{ID: id, Title: "Task " + id, Owner: owner, ClosedAt: closedAt}
}

func ids(tasks []*Task) []string {
	out := []string{}
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	return out
}

func (f *fixture) text(t *testing.T, rel string) string {
	t.Helper()
	text, err := f.read(rel)
	if err != nil {
		return ""
	}
	return text
}

// read: the text at rel as the tests' store holds it, not read by the
// task store: on the disk where the store keeps its files there (a file
// its rules refuse too: a leftover, a hand's), else through the store.
func (f *fixture) read(rel string) (string, error) {
	if TasksFilesOnDisk {
		b, err := os.ReadFile(filepath.Join(f.root, filepath.FromSlash(rel)))
		return string(b), err
	}
	file, err := f.lander.Files().Open(context.Background(), rel)
	if err != nil {
		return "", err
	}
	defer file.Close()
	b, err := io.ReadAll(file)
	return string(b), err
}

// put writes a file as a hand on the host does, not as Zonewiki.
func (f *fixture) put(t *testing.T, rel, text string) {
	t.Helper()
	if err := TasksFilesByHand(f.lander, f.root, rel, &text); err != nil {
		t.Fatal(err)
	}
}

// holdsAt: whether anything is at rel or below it in the fixture's
// store: on the git store a file or a folder on the disk (an emptied
// folder left behind among them), on a store with no disk a file it
// holds there; a failed look fails t, never "nothing".
func (f *fixture) holdsAt(t testing.TB, rel string) bool {
	t.Helper()
	if TasksFilesOnDisk {
		_, err := os.Lstat(filepath.Join(f.root, filepath.FromSlash(rel)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return err == nil
	}
	ctx := context.Background()
	if _, err := f.lander.Files().Stat(ctx, rel); err == nil {
		return true
	} else if !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	found := false
	if err := f.lander.Files().Entries(ctx, storage.Under(rel), func(storage.Entry) bool { found = true; return false }); err != nil {
		t.Fatal(err)
	}
	return found
}

// putTasks: tasks at path (absolute, in the fixture's folder), encoded
// as the task store does: on the git store by the package's own Write,
// the disk write a command or a test makes outside a landing; on a store with no disk (TasksFilesOnDisk false) put there as a hand
// puts text (put), the one way in.
func (f *fixture) putTasks(t *testing.T, path string, tasks []*Task) {
	t.Helper()
	if TasksFilesOnDisk {
		if err := Write(path, tasks, false); err != nil {
			t.Fatal(err)
		}
		return
	}
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		t.Fatal(err)
	}
	f.put(t, f.relIn(path), text)
}

// drop removes rel by hand (put's removal).
func (f *fixture) drop(t *testing.T, rel string) {
	t.Helper()
	if err := TasksFilesByHand(f.lander, f.root, rel, nil); err != nil {
		t.Fatal(err)
	}
}

// ids: the ids of the tasks a file holds, as the file has them (parsed
// here, not by the store).
func (f *fixture) ids(t *testing.T, rel string) []string {
	t.Helper()
	raw, err := f.read(rel)
	if err != nil {
		t.Errorf("%s: %v", rel, err)
		return nil
	}
	var l []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(raw), &l); err != nil {
		t.Errorf("%s: %v", rel, err)
	}
	out := []string{}
	for _, x := range l {
		out = append(out, x.ID)
	}
	return out
}

// names: every file the tests' store holds under the folders tasks are
// kept in (every folder), sorted.
func (f *fixture) names(t *testing.T) []string {
	t.Helper()
	out := []string{}
	err := f.lander.Files().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		out = append(out, e.Rel)
		return true
	})
	if err != nil {
		t.Error(err)
	}
	slices.Sort(out)
	return out
}

// lockRead: the lock taken and every task user sees read for the write that
// follows, as each write does first. A read that fails is not told here: it
// refuses that write.
func (f *fixture) lockRead(user string) {
	f.Lock()
	_, _, _ = f.ReadForWriteLocked(asker.User(user))
}

// write writes the open and the closed tasks user sees, as a write does.
func (f *fixture) write(t *testing.T, user string, active, closed []*Task, message string) {
	t.Helper()
	f.lockRead(user)
	defer f.Unlock()
	if err := f.WriteBothLocked(asker.User(user), active, closed, commitwords.Subject(message)); err != nil {
		t.Fatal(err)
	}
}

// rewrite: a write as the server does one: the tasks user sees read for it,
// changed by change, and written, under the lock.
func (f *fixture) rewrite(t *testing.T, user, message string, change func(active, closed []*Task) ([]*Task, []*Task)) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	active, closed, err := f.ReadForWriteLocked(asker.User(user))
	if err != nil {
		t.Fatal(err)
	}
	active, closed = change(active, closed)
	if err := f.WriteBothLocked(asker.User(user), active, closed, commitwords.Subject(message)); err != nil {
		t.Fatal(err)
	}
}

// A write files each task by its owner and, closed, by its month: this
// month's in closed.json, an earlier month's (of any year) in
// closed-YYYY-MM.json; a read gives a user the shared tasks and their own,
// marked as whose they are.
func TestWriteFilesByOwnerAndMonth(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.lockRead("alice")
	active := []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}
	closed := []*Task{task("s2", taskmodel.SharedOwner(), "2026-03-01T10:00:00"), task("s3", taskmodel.SharedOwner(), "2024-05-01T10:00:00"), task("a2", taskmodel.UserOwner("alice"), "2025-01-02T10:00:00"),
		task("s4", taskmodel.SharedOwner(), "2026-06-01T09:00:00")}
	err := f.WriteBothLocked(asker.User("alice"), active, closed, "Write")
	f.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"main/_tasks/tasks.json": "s1", "~/alice/home/_tasks/tasks.json": "a1", "main/_tasks/closed.json": "s4",
		"main/_tasks/closed-2026-03.json": "s2", "main/_tasks/closed-2024-05.json": "s3", "~/alice/home/_tasks/closed-2025-01.json": "a2"} {
		if got := f.text(t, rel); !strings.Contains(got, `"id": "`+want+`"`) || strings.Count(got, `"id"`) != 1 {
			t.Errorf("%s: %q, want only %s", rel, got, want)
		}
	}
	// No file for no tasks: alice closed nothing this month, nobody has a year's file.
	if got := f.names(t); !reflect.DeepEqual(got, []string{"main/_tasks/closed-2024-05.json", "main/_tasks/closed-2026-03.json", "main/_tasks/closed.json", "main/_tasks/tasks.json",
		"~/alice/home/_tasks/closed-2025-01.json", "~/alice/home/_tasks/tasks.json"}) {
		t.Errorf("the files: %v", got)
	}
	// Owner by owner, each one's open file and then its closed ones.
	want := "alice|Write|main/_tasks/tasks.json main/_tasks/closed-2026-03.json main/_tasks/closed-2024-05.json main/_tasks/closed.json ~/alice/home/_tasks/tasks.json ~/alice/home/_tasks/closed-2025-01.json"
	if len(f.commits) != 1 || f.commits[0] != want {
		t.Errorf("commits %q,\nwant one: %q", f.commits, want)
	}
	if got := ids(f.Open(asker.User("alice"))); !reflect.DeepEqual(got, []string{"s1", "a1"}) {
		t.Errorf("alice's open tasks: %v", got)
	}
	if got := f.Open(asker.User("alice")); got[0].Owner != taskmodel.SharedOwner() || got[1].Owner != taskmodel.UserOwner("alice") {
		t.Errorf("owners: %q %q", got[0].Owner, got[1].Owner)
	}
	if got := ids(f.Open(asker.User("bob"))); !reflect.DeepEqual(got, []string{"s1"}) {
		t.Errorf("bob sees alice's: %v", got)
	}
	if got := ids(f.All(asker.User("alice"))); !reflect.DeepEqual(got, []string{"s1", "a1", "s4", "s3", "s2", "a2"}) {
		t.Errorf("all of alice's: %v", got)
	}
	for _, x := range f.All(asker.User("alice")) {
		if want := map[bool]Owner{true: taskmodel.UserOwner("alice"), false: taskmodel.SharedOwner()}[strings.HasPrefix(x.ID, "a")]; x.Owner != want {
			t.Errorf("%s is %q's, want %q's", x.ID, x.Owner, want)
		}
	}
	if got := ids(f.Every()); len(got) != 6 {
		t.Errorf("every owner's: %v", got)
	}
	open, done := f.Snapshot(asker.User("bob"))
	if !reflect.DeepEqual(ids(open), []string{"s1"}) || !reflect.DeepEqual(ids(done), []string{"s4", "s3", "s2"}) {
		t.Errorf("bob's snapshot: %v %v", ids(open), ids(done))
	}
	// Written again as it is: no file changes, nothing to commit.
	f.Lock()
	active, closed, err = f.ReadForWriteLocked(asker.User("alice"))
	if err == nil {
		err = f.WriteBothLocked(asker.User("alice"), active, closed, "Again")
	}
	f.Unlock()
	if err != nil || len(f.commits) != 1 {
		t.Errorf("an unchanged write: %v, commits %q", err, f.commits)
	}
}

// holds: a file is known to hold tasks only as long as it is the file that
// was read or written, and the tasks are those, in that order.
func TestHolds(t *testing.T) {
	s := newStore(t, "alice")
	alice := taskmodel.UserOwner("alice")
	path := s.OpenPath(alice)
	order := 1.0
	tasks := []*Task{{ID: "1", Title: "One", Tags: []string{"a"}, SortOrder: &order, Owner: alice}, {ID: "2", Title: "Two", Owner: alice}}
	if s.holds(path, nil) || s.holds(path, []*Task{}) {
		t.Error("a file that isn't there holds no tasks")
	}
	s.write(t, "alice", tasks, nil, "Make")
	if !s.holds(path, tasks) {
		t.Error("not known after a write")
	}
	// What the caller does to its tasks afterwards is not what the file holds.
	tasks[0].Tags[0] = "z"
	if s.holds(path, tasks) {
		t.Error("a tag changed in place")
	}
	tasks[0].Tags[0] = "a"
	*tasks[0].SortOrder = 2
	if s.holds(path, tasks) {
		t.Error("an order changed in place")
	}
	*tasks[0].SortOrder = 1
	read, err := s.ReadStrict(path)
	if err != nil || !s.holds(path, read) || !s.holds(path, tasks) {
		t.Errorf("not known after a read: %v", err)
	}
	if read[0].Owner != taskmodel.SharedOwner() {
		t.Errorf("a read after a write says whose the task is (%q): the file doesn't", read[0].Owner)
	}
	for what, other := range map[string][]*Task{"fewer": read[:1], "more": append(slices.Clone(read), task("3", taskmodel.SharedOwner(), "")),
		"another order": {read[1], read[0]}, "none": {}} {
		if s.holds(path, other) {
			t.Errorf("holds %s", what)
		}
	}
	read[1].Title = "Changed"
	if s.holds(path, read) {
		t.Error("holds a changed task")
	}
	// Read from a file Zonewiki didn't write (another process's cache: none).
	s.ForgetParsed()
	if s.holds(path, tasks) {
		t.Error("known without having been read")
	}
	if read, _ = s.ReadStrict(path); !s.holds(path, read) {
		t.Error("not known after the first read")
	}
	// Changed by hand: no longer the file that was read.
	rel := s.relIn(path)
	s.put(t, rel, strings.Replace(s.text(t, rel), "Two", "Two, by hand", 1))
	if s.holds(path, read) {
		t.Error("holds what a hand edit replaced")
	}
	// Unusable, empty, gone.
	for _, bad := range []string{"{", ""} {
		s.put(t, rel, bad)
		if _, err := s.ReadStrict(path); !errors.Is(err, ErrCorrupt) || s.holds(path, []*Task{}) || s.holds(path, nil) {
			t.Errorf("an unusable file (%q) holds no tasks: %v", bad, err)
		}
	}
	s.drop(t, rel)
	if s.ReadLenient(path); s.holds(path, []*Task{}) {
		t.Error("a removed file holds no tasks")
	}
}

// A file changed by hand, on the host, while Zonewiki runs: a write that reads
// after the edit keeps it (and leaves the file as the hand wrote it, when
// its tasks don't change); an edit between a write's read and its write
// refuses the write (it rests on its read: ErrChanged), the edit kept,
// nothing committed, and the next read is of that file.
func TestAFileChangedByHand(t *testing.T) {
	f := newStore(t)
	f.write(t, "", []*Task{task("o1", taskmodel.SharedOwner(), "")}, []*Task{task("c1", taskmodel.SharedOwner(), "2026-03-01T10:00:00"), task("c2", taskmodel.SharedOwner(), "2026-03-02T10:00:00"),
		task("n1", taskmodel.SharedOwner(), "2026-06-01T10:00:00")}, "Write")
	march, open := "main/_tasks/closed-2026-03.json", "main/_tasks/tasks.json"
	edit := func(rel, from, to string) string {
		t.Helper()
		text := f.text(t, rel)
		if !strings.Contains(text, from) || len(from) == len(to) {
			t.Fatalf("%s: no %q to replace by a text of another length", rel, from)
		}
		text = strings.Replace(text, from, to, 1)
		f.put(t, rel, text)
		return text
	}
	// Before a write's read: the write has the edit, and keeps it.
	byHand := edit(march, `"title": "Task c1"`, `"title":   "Task c1, by hand"`)
	edit(open, `"title": "Task o1"`, `"title": "Task o1, by hand"`)
	f.commits = nil
	f.rewrite(t, "", "Add", func(active, closed []*Task) ([]*Task, []*Task) {
		if closed[0].Title != "Task c1, by hand" || active[0].Title != "Task o1, by hand" {
			t.Errorf("the write read %q, %q", closed[0].Title, active[0].Title)
		}
		return append(active, task("o2", taskmodel.SharedOwner(), "")), closed
	})
	if got := f.text(t, march); got != byHand {
		t.Errorf("a file whose tasks didn't change was written:\n%s", got)
	}
	if !strings.Contains(f.text(t, open), "Task o1, by hand") || !reflect.DeepEqual(f.commits, []string{"|Add|main/_tasks/tasks.json"}) {
		t.Errorf("the open tasks: %q, commits %q", f.text(t, open), f.commits)
	}
	// The edited closed task changes: the file is written, with the edit.
	f.rewrite(t, "", "Tag", func(active, closed []*Task) ([]*Task, []*Task) {
		closed[1].Tags = []string{"x"}
		return active, closed
	})
	if got := f.text(t, march); !strings.Contains(got, `"title": "Task c1, by hand"`) || !strings.Contains(got, `"x"`) {
		t.Errorf("after a change to the file's tasks:\n%s", got)
	}
	// Between a write's read and its write: closed and open files alike
	// refuse it (the read is what it rests on), the edits kept.
	f.commits = nil
	f.Lock()
	active, closed, werr := f.ReadForWriteLocked(asker.User(""))
	if werr == nil {
		edit(march, `"title": "Task c2"`, `"title": "Task c2, edited meanwhile"`)
		edit(open, `"title": "Task o2"`, `"title": "Task o2, edited meanwhile"`)
		werr = f.WriteBothLocked(asker.User(""), active, closed, "Unchanged")
	}
	f.Unlock()
	if !errors.Is(werr, storage.ErrChanged) || len(f.commits) != 0 {
		t.Errorf("a write over a hand edit made after its read: %v, commits %q", werr, f.commits)
	}
	for _, rel := range []string{march, open} {
		if !strings.Contains(f.text(t, rel), "edited meanwhile") {
			t.Errorf("%s: the write overwrote the hand edit:\n%s", rel, f.text(t, rel))
		}
	}
	// What Zonewiki knows of the files is what they hold.
	forgetNothing := ids(f.All(asker.User("")))
	titles := func() []string {
		var out []string
		for _, x := range f.All(asker.User("")) {
			out = append(out, x.Title)
		}
		return out
	}
	known := titles()
	f.ForgetParsed()
	if got := titles(); !reflect.DeepEqual(got, known) || len(forgetNothing) != 5 {
		t.Errorf("Zonewiki took the files for %v, they hold %v", known, got)
	}
	// An edit that only reformats (before the read: one after it refuses
	// the write, as above): the same tasks, so the closed file stays as the
	// hand wrote it.
	f.commits = nil
	compact := edit(march, `"title": "Task c2, edited meanwhile"`, `"title":      "Task c2, edited meanwhile"`)
	f.rewrite(t, "", "Reformat", func(active, closed []*Task) ([]*Task, []*Task) { return active, closed })
	if f.text(t, march) != compact || len(f.commits) != 0 {
		t.Errorf("a reformatted closed file: commits %q", f.commits)
	}
	// A hand edit that makes a file unusable refuses the next write.
	f.put(t, march, "[{")
	f.Lock()
	_, _, err := f.ReadForWriteLocked(asker.User(""))
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) {
		t.Errorf("an unusable archive, read for a write: %v", err)
	}
}

// At the start a file in another format (edited by hand) is written as Zonewiki
// writes it, also one Zonewiki has read already; a plain write leaves a closed
// file whose tasks didn't change as it is.
func TestTheStartWritesZonesFormat(t *testing.T) {
	f := newStore(t)
	f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "Open"}]`)
	raw := `[{"id": "c1", "title": "Closed", "closed_at": "2026-03-01T10:00:00"}]`
	f.put(t, "main/_tasks/closed-2026-03.json", raw)
	f.rewrite(t, "", "Add", func(active, closed []*Task) ([]*Task, []*Task) {
		return append(active, task("o2", taskmodel.SharedOwner(), "")), closed
	})
	if f.text(t, "main/_tasks/closed-2026-03.json") != raw || !reflect.DeepEqual(f.commits, []string{"|Add|main/_tasks/tasks.json"}) {
		t.Errorf("a plain write: %q", f.commits)
	}
	f.commits = nil
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if got := f.text(t, "main/_tasks/closed-2026-03.json"); got == raw || !strings.Contains(got, "\n    \"id\": \"c1\",\n") {
		t.Errorf("after the start:\n%s", got)
	}
	if !reflect.DeepEqual(f.commits, []string{"|Write the task files in Zonewiki's format|main/_tasks/closed-2026-03.json"}) {
		t.Errorf("commits: %q", f.commits)
	}
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if len(f.commits) != 1 {
		t.Errorf("a second start: %q", f.commits)
	}
}

// A file is parsed once and handed out as copies: what a reader does to its
// tasks shows in no later read, and a file that changed (written by Zonewiki,
// or by hand) is read again.
func TestReadsAreCopiesOfAFileParsedOnce(t *testing.T) {
	s := newStore(t)
	path := s.OpenPath(taskmodel.SharedOwner())
	order := 1.0
	s.putTasks(t, path, []*Task{{ID: "1", Title: "One", Tags: []string{"a"}, SortOrder: &order}})
	first := s.ReadLenient(path)
	first[0].Title, first[0].Tags[0] = "Changed", "z"
	*first[0].SortOrder = 9
	second, err := s.ReadStrict(path)
	if err != nil || len(second) != 1 || second[0].Title != "One" || second[0].Tags[0] != "a" || *second[0].SortOrder != 1 {
		t.Errorf("a read changed the next one: %+v, %v", second[0], err)
	}
	// Written by Zonewiki: the next read has it.
	s.putTasks(t, path, []*Task{{ID: "1", Title: "Two"}})
	if got := s.ReadLenient(path); len(got) != 1 || got[0].Title != "Two" {
		t.Errorf("after a write: %+v", got)
	}
	// Changed by hand (another size): read again; and unusable then.
	rel := s.relIn(path)
	s.put(t, rel, strings.Replace(s.text(t, rel), "Two", "Three, by hand", 1))
	if got := s.ReadLenient(path); len(got) != 1 || got[0].Title != "Three, by hand" {
		t.Errorf("after a hand edit: %+v", got)
	}
	s.put(t, rel, "not json at all")
	if _, err := s.ReadStrict(path); !errors.Is(err, ErrCorrupt) {
		t.Errorf("an unusable file: %v", err)
	}
	if got := s.ReadLenient(path); len(got) != 0 {
		t.Errorf("an unusable file, read leniently: %+v", got)
	}
	// Gone: no tasks, and no error.
	s.drop(t, rel)
	if got, err := s.ReadStrict(path); err != nil || len(got) != 0 {
		t.Errorf("a missing file: %+v, %v", got, err)
	}
}

// in: a task of owner's in a list.
func in(list string, t *Task) *Task {
	t.List = list
	return t
}

// Each list's tasks are in a folder of its own, lists/<name>/, the same
// three kinds of file; the tasks in no list stay in _tasks/ itself. A write
// touches the files of the lists it changes and no other; a task that moves
// to another list moves between two files in one commit; a list's file left
// without a task goes, and its folder with it.
func TestAListsTasksAreInItsFolder(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("i1", taskmodel.SharedOwner(), ""), in("shop", task("s1", taskmodel.SharedOwner(), "")), in("shop", task("s2", taskmodel.SharedOwner(), "")),
		in("team", task("t1", taskmodel.SharedOwner(), "")), in("diary", task("d1", taskmodel.UserOwner("alice"), ""))},
		[]*Task{in("shop", task("s3", taskmodel.SharedOwner(), "2026-06-01T09:00:00")), in("shop", task("s4", taskmodel.SharedOwner(), "2025-02-01T09:00:00"))}, "Write")
	for rel, want := range map[string][]string{"main/_tasks/tasks.json": {"i1"}, "main/_tasks/lists/shop/tasks.json": {"s1", "s2"},
		"main/_tasks/lists/team/tasks.json": {"t1"}, "main/_tasks/lists/shop/closed.json": {"s3"}, "main/_tasks/lists/shop/closed-2025-02.json": {"s4"},
		"~/alice/home/_tasks/lists/diary/tasks.json": {"d1"}} {
		if got := f.ids(t, rel); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
	if got := ids(f.Open(asker.User("alice"))); len(got) != 5 {
		t.Errorf("alice's open tasks: %v", got)
	}
	if _, closed := f.Snapshot(asker.User("alice")); len(closed) != 2 {
		t.Errorf("the closed tasks: %v", ids(closed))
	}
	// One task of one list changes: one file.
	f.commits = nil
	f.rewrite(t, "alice", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		for _, x := range active {
			if x.ID == "t1" {
				x.Title = "Another"
			}
		}
		return active, closed
	})
	if want := []string{"alice|Retitle|main/_tasks/lists/team/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	// A task moves to another list: the file that takes it is written
	// first; the last task of a list leaves: its file and folder go.
	f.commits = nil
	f.rewrite(t, "alice", "Move", func(active, closed []*Task) ([]*Task, []*Task) {
		for _, x := range active {
			if x.ID == "t1" {
				x.List = "shop"
			}
		}
		return active, closed
	})
	if want := []string{"alice|Move|main/_tasks/lists/shop/tasks.json main/_tasks/lists/team/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	if f.holdsAt(t, "main/_tasks/lists/team") {
		t.Error("the emptied list's folder is still there")
	}
	if got := f.ids(t, "main/_tasks/lists/shop/tasks.json"); !reflect.DeepEqual(got, []string{"s1", "s2", "t1"}) {
		t.Errorf("shop: %v", got)
	}
}

// Tasks in another folder than their list's (files moved or written by
// hand, every task in _tasks/): the start files each where its list is, in
// one commit, and a second start changes nothing. A task that is in two files (a write that stopped between them)
// is one task to every reader.
func TestAStartFilesTheTasksByList(t *testing.T) {
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/tasks.json", `[{"id":"i1","title":"Inbox"},{"id":"s1","title":"Milk","list":"shop"}]`)
	f.put(t, "main/_tasks/closed.json", `[{"id":"s2","title":"Eggs","list":"shop","closed_at":"2026-06-01T09:00:00"}]`)
	f.put(t, "~/alice/home/_tasks/tasks.json", `[{"id":"d1","title":"Dear diary","list":"diary"}]`)
	if got := ids(f.Open(asker.User("alice"))); !reflect.DeepEqual(got, []string{"i1", "s1", "d1"}) {
		t.Fatalf("read before the start: %v", got)
	}
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if len(f.commits) != 1 || !strings.HasPrefix(f.commits[0], "|Write the task files in Zonewiki's format|") {
		t.Fatalf("commits %q", f.commits)
	}
	for rel, want := range map[string][]string{"main/_tasks/tasks.json": {"i1"}, "main/_tasks/lists/shop/tasks.json": {"s1"},
		"main/_tasks/lists/shop/closed.json": {"s2"}, "main/_tasks/closed.json": {}, "~/alice/home/_tasks/lists/diary/tasks.json": {"d1"},
		"~/alice/home/_tasks/tasks.json": {}} {
		if got := f.ids(t, rel); !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
	f.commits = nil
	f.ForgetParsed()
	f.ArchiveOldClosed(f.EveryOwner(), rewrittenWords, archivedWords)
	if len(f.commits) != 0 {
		t.Errorf("a second start: %q", f.commits)
	}
	// One task in two files: read once, and the next write of these tasks
	// leaves it where its list is.
	f.put(t, "main/_tasks/tasks.json", `[{"id":"i1","title":"Inbox"},{"id":"s1","title":"Milk","list":"shop"}]`)
	f.ForgetParsed()
	if got := ids(f.Open(asker.User(""))); !reflect.DeepEqual(got, []string{"i1", "s1"}) {
		t.Errorf("read with a task in two files: %v", got)
	}
	f.rewrite(t, "", "Touch", func(active, closed []*Task) ([]*Task, []*Task) { return active, closed })
	if got := f.ids(t, "main/_tasks/tasks.json"); !reflect.DeepEqual(got, []string{"i1"}) {
		t.Errorf("after a write: %v", got)
	}
}

// A list's name that is no folder's name (a file edited by hand) never
// leaves the tasks' folder: its tasks are kept with those of no list.
func TestAListNameThatIsNoFolder(t *testing.T) {
	f := newStore(t)
	f.write(t, "", []*Task{in("../../etc", task("x1", taskmodel.SharedOwner(), "")), in(".hidden", task("x2", taskmodel.SharedOwner(), ""))}, nil, "Write")
	if got := f.names(t); !reflect.DeepEqual(got, []string{"main/_tasks/tasks.json"}) {
		t.Errorf("the files: %v", got)
	}
	if got := ids(f.Open(asker.User(""))); !reflect.DeepEqual(got, []string{"x1", "x2"}) {
		t.Errorf("read back: %v", got)
	}
}

// one: a write of the one task id as the server does it: what it needs
// read (ReadTaskForWriteLocked), changed by change, and written.
func (f *fixture) one(t *testing.T, user, id, message string, change func(active, closed []*Task) ([]*Task, []*Task)) {
	t.Helper()
	f.Lock()
	defer f.Unlock()
	active, closed, err := f.ReadTaskForWriteLocked(asker.User(user), id)
	if err != nil {
		t.Fatal(err)
	}
	active, closed = change(active, closed)
	if err := f.WriteBothLocked(asker.User(user), active, closed, commitwords.Subject(message)); err != nil {
		t.Fatal(err)
	}
}

// A reader waits for a write's files, not for its commit: while git runs,
// the open tasks are read, and they are what the write left.
func TestAReadDoesntWaitForACommit(t *testing.T) {
	f := newStore(t)
	committing, done := make(chan bool), make(chan bool)
	f.Store.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		d, err := f.lander.Land(context.Background(), l)
		committing <- true
		<-done
		return d, err
	}
	go func() {
		f.lockRead("")
		defer f.Unlock()
		if err := f.WriteBothLocked(asker.User(""), []*Task{task("o1", taskmodel.SharedOwner(), "")}, []*Task{task("c1", taskmodel.SharedOwner(), "2026-06-01T09:00:00")}, "Write"); err != nil {
			t.Error(err)
		}
	}()
	<-committing
	read := make(chan []string)
	go func() { read <- ids(f.All(asker.User(""))) }()
	select {
	case got := <-read:
		if !reflect.DeepEqual(got, []string{"o1", "c1"}) {
			t.Errorf("read during the commit: %v", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("a read waited for the commit")
	}
	close(done)
	f.Lock() // the write is over
	f.Unlock()
}

// While a write is between its files, a reader waits: it sees all of the
// write or none of it.
func TestAReadWaitsForAWritesFiles(t *testing.T) {
	f := newStore(t)
	f.Lock()
	f.Hold()
	read := make(chan []string)
	go func() { read <- ids(f.Open(asker.User(""))) }()
	select {
	case <-read:
		t.Fatal("a read went on between a write's files")
	case <-time.After(50 * time.Millisecond):
	}
	f.Release()
	select {
	case <-read:
	case <-time.After(5 * time.Second):
		t.Error("a read still waits after the files were written")
	}
	f.Unlock()
	// Without Lock nothing is held: a command without a running Zonewiki.
	f.Hold()
	_ = f.Open(asker.User(""))
}

// Stamp is another word after a write of Zonewiki's and after a file changed by
// hand, and the same while nothing changed; another user's own tasks don't
// change it.
func TestStamp(t *testing.T) {
	f := newStore(t, "anna", "bob")
	f.write(t, "", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Write")
	a := f.Stamp(asker.User("anna"))
	if f.Stamp(asker.User("anna")) != a {
		t.Error("the stamp changed with nothing written")
	}
	f.write(t, "bob", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("p1", taskmodel.UserOwner("bob"), "")}, nil, "Write")
	if f.Stamp(asker.User("anna")) != a {
		t.Error("bob's own task changed anna's stamp")
	}
	if f.Stamp(asker.User("bob")) == a {
		t.Error("bob's stamp is anna's")
	}
	f.write(t, "", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("o2", taskmodel.SharedOwner(), "")}, nil, "Write")
	b := f.Stamp(asker.User("anna"))
	if b == a {
		t.Error("a write left the stamp")
	}
	f.put(t, "main/_tasks/tasks.json", "[]\n")
	if f.Stamp(asker.User("anna")) == b {
		t.Error("a change by hand left the stamp")
	}
}

// Whose a task file is, by its path as git names it; nothing else is one.
func TestFileOwner(t *testing.T) {
	f := newStore(t, "alice")
	for rel, want := range map[string]Owner{
		"main/_tasks/tasks.json": taskmodel.SharedOwner(), "main/_tasks/closed-2026-05.json": taskmodel.SharedOwner(), "main/_tasks/lists/shop/closed.json": taskmodel.SharedOwner(),
		"~/alice/home/_tasks/tasks.json": taskmodel.UserOwner("alice"), "~/alice/home/_tasks/lists/diary/closed-2025-01.json": taskmodel.UserOwner("alice"),
		"dev/_tasks/lists/ops/tasks.json": taskmodel.SpaceOwner("dev"), "notes/_tasks/tasks.json": taskmodel.SpaceOwner("notes"),
	} {
		if got, ok := f.FileOwner(rel); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", rel, got, ok, want)
		}
	}
	for _, rel := range []string{"main/_tasks/lists.json", "main/_tasks/files/1a2b/_assets/scan.png", "tasks.json", "main/notes/_tasks/tasks.json",
		"~/alice/home/_tasks/lists.json", "main/_tasks/lists/shop/x/tasks.json", "main/_tasks/closed-26.json", "main/_tasks/closed-2025.json", "spaces/_tasks/tasks.json",
		"~/@dev/_tasks/tasks.json", "~/_tasks/tasks.json", "~/alice/_tasks/tasks.json", "~alice/_tasks/tasks.json", "private/alice/_tasks/tasks.json", "groups/dev/_tasks/tasks.json",
		"main/_tasks/lists/.hidden/tasks.json"} {
		if got, ok := f.FileOwner(rel); ok {
			t.Errorf("%s is %q's task file", rel, got)
		}
	}
}

// A path with an empty folder part names no owner's task files, though
// the parts joined name main's folder: a leading or doubled slash is no
// way into main's tasks or lists (ownerOfFolder).
// (R7d.)
func TestTaskRelRefusesAnEmptyFolderPart(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"/_tasks/tasks.json", "/_tasks/lists.json", "/_tasks/2026-01.json", "a//_tasks/tasks.json", "main//_tasks/lists.json"} {
		if TaskRel(rel, keeperOf) {
			t.Errorf("%q: a task file; want none", rel)
		}
	}
	for _, rel := range []string{"main/_tasks/tasks.json", "main/_tasks/lists.json", "dev/_tasks/tasks.json"} {
		if !TaskRel(rel, keeperOf) {
			t.Errorf("%q: no task file; want one", rel)
		}
	}
}

// Touches.In: the tasks a file among rels held or holds, in their order;
// none for no rels.
func TestTouchesInNamesTheTasksOfThoseFiles(t *testing.T) {
	ts := Touches{{ID: "a", Rels: []string{"r1"}}, {ID: "b", Rels: []string{"r2", "r3"}}, {ID: "c", Rels: []string{"r1", "r3"}}}
	if got := ts.In([]string{"r3"}); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("In(r3): %v, want b c", got)
	}
	if got := ts.In([]string{"r1", "r2"}); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("In(r1 r2): %v, want a b c", got)
	}
	if got := ts.In(nil); got != nil {
		t.Errorf("In(none): %v", got)
	}
}

// Every owner (EveryOwner): the shared one, each user, their private
// spaces after them, and every group.
func TestPrivateSpacesAreOwners(t *testing.T) {
	f := newStore(t, "alice", "bob")
	f.EverySpace = func(user string) []string { return map[string][]string{"alice": {"notes", "plans"}}[user] }
	f.EveryGroup = func() []string { return []string{"garden"} }
	want := []Owner{taskmodel.SharedOwner(), taskmodel.UserOwner("alice"), taskmodel.PrivateSpaceOwner("alice", "notes"),
		taskmodel.PrivateSpaceOwner("alice", "plans"), taskmodel.UserOwner("bob"), taskmodel.SpaceOwner("garden")}
	if got := f.EveryOwner(); !slices.Equal(got, want) {
		t.Errorf("every owner: %v, want %v", got, want)
	}
}

// Parsed counts the task files parsed: a read of a file not kept parsed
// parses it.
func TestParsedCountsAFileParsed(t *testing.T) {
	f := newStore(t, "alice")
	f.putTasks(t, f.OpenPath(taskmodel.SharedOwner()), []*Task{task("s", taskmodel.SharedOwner(), "")})
	f.ForgetParsed()
	before := Parsed()
	if f.Find("s") == nil || Parsed() <= before {
		t.Errorf("parsed %d before a read, %d after; want more", before, Parsed())
	}
}
