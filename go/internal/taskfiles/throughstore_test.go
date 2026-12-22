package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// throughStoreLink: rel in the fixture's wiki made a link to target (a
// path in it too).
func throughStoreLink(t *testing.T, f *fixture, target, rel string) {
	t.Helper()
	p := filepath.Join(f.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(f.root, filepath.FromSlash(target)), p); err != nil {
		t.Fatal(err)
	}
}

// The task files are read through the store, which reads through no link:
// a task file, a list's folder, the lists folder, an archive, the whole
// _tasks folder or a registry reached through a link is no task to a
// strict read (ErrCorrupt, never "none there") and none to a lenient one,
// whatever lies at its end: bob's private tasks are never the main
// space's.
func TestATaskFileReachedThroughALinkIsNoTask(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a link in a file's or folder's place, which only a disk holds")
	bobs := `[{"id":"bob1","title":"Bob's own","created_at":"2026-01-01T10:00:00"}]`
	for name, c := range map[string]struct{ target, link string }{
		"the open tasks":  {"~/bob/home/_tasks/tasks.json", "main/_tasks/tasks.json"},
		"a list's folder": {"~/bob/home/_tasks", "main/_tasks/lists/shop"},
		"the lists":       {"~/bob/home/_tasks/lists", "main/_tasks/lists"},
		"an archive":      {"~/bob/home/_tasks/closed-2025-01.json", "main/_tasks/closed-2025-01.json"},
		"the main/_tasks": {"~/bob/home/_tasks", "main/_tasks"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStore(t, "alice", "bob")
			for _, rel := range []string{"~/bob/home/_tasks/tasks.json", "~/bob/home/_tasks/lists/own/tasks.json"} {
				f.put(t, rel, bobs)
			}
			f.put(t, "~/bob/home/_tasks/closed-2025-01.json", `[{"id":"bob2","title":"Bob's closed","closed_at":"2025-01-02T10:00:00"}]`)
			throughStoreLink(t, f, c.target, c.link)
			if open, closed, err := f.OwnerTasksStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
				t.Errorf("read strictly: %v, %v, %v", ids(open), ids(closed), err)
			}
			if _, _, err := f.ReadAllStrict(asker.User("alice")); !errors.Is(err, ErrCorrupt) {
				t.Errorf("read whole: %v", err)
			}
			for _, x := range append(f.All(asker.User("alice")), f.ClosedInYear(asker.User("alice"), "2025")...) {
				if x.Owner == taskmodel.SharedOwner() {
					t.Errorf("alice is shown %s as the main space's", x.ID)
				}
			}
		})
	}
}

// A registry reached through a link is no registry: a write's read of it
// refuses (ErrCorrupt), a reader's is empty.
func TestARegistryReachedThroughALinkIsNone(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a link in a file's or folder's place, which only a disk holds")
	f := newStore(t, "alice", "bob")
	f.put(t, "~/bob/home/_tasks/lists.json", `{"lists":[{"name":"bobs-secret"}]}`)
	throughStoreLink(t, f, "~/bob/home/_tasks/lists.json", "main/_tasks/lists.json")
	if r, err := f.ReadListsStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
		t.Errorf("read strictly: %+v, %v", r, err)
	} else if why := WhyCorrupt(err); err.Error() != ErrCorrupt.Error() || !strings.Contains(why.Error(), "link") {
		t.Errorf("read strictly: said %q, for the log %q", err, why)
	}
	if r := f.ReadLists(taskmodel.SharedOwner()); len(r.Lists) != 0 {
		t.Errorf("read: %+v", r.Lists)
	}
}

// Stamp's word for a file the store couldn't look at (here: reached
// through a link) is another each time: a page never takes what it can't
// read for unchanged.
func TestTheStampOfALinkedTaskFileNeverRepeats(t *testing.T) {
	tasksFilesOnDiskOnly(t, "a link in a file's or folder's place, which only a disk holds")
	f := newStore(t, "alice", "bob")
	f.put(t, "~/bob/home/_tasks/tasks.json", `[]`)
	throughStoreLink(t, f, "~/bob/home/_tasks/tasks.json", "main/_tasks/tasks.json")
	if a, b := f.Stamp(asker.User("alice")), f.Stamp(asker.User("alice")); a == b {
		t.Errorf("the same word twice: %q", a)
	}
	if err := os.Remove(filepath.Join(f.root, "main/_tasks/tasks.json")); err != nil {
		t.Fatal(err)
	}
	if a, b := f.Stamp(asker.User("alice")), f.Stamp(asker.User("alice")); a != b {
		t.Errorf("unchanged files, two words: %q, %q", a, b)
	}
}

// A task file the store can't read, a list's folder it can't list and a
// lists folder it can't list stay errors through the store: a strict read
// is ErrCorrupt, never the tasks of the others alone; a lenient one shows
// the others. Skipped where the process reads past permissions (root with
// CAP_DAC_OVERRIDE); the folders on the git store only.
func TestATaskFileTheStoreCantReadStaysAnError(t *testing.T) {
	for name, rel := range map[string]string{"a file": "main/_tasks/lists/shop/tasks.json", "a list's folder": "main/_tasks/lists/shop",
		"the lists": "main/_tasks/lists", "a registry": "main/_tasks/lists.json"} {
		t.Run(name, func(t *testing.T) {
			if !strings.HasSuffix(rel, ".json") {
				tasksFilesOnDiskOnly(t, "a folder the store can't list, which a store with no folders never holds")
			}
			f := newStore(t, "alice")
			f.put(t, "main/_tasks/tasks.json", `[{"id":"in1","title":"Inbox"}]`)
			f.put(t, "main/_tasks/lists/shop/tasks.json", `[{"id":"s1","title":"Shop"}]`)
			f.put(t, "main/_tasks/lists.json", `{"lists":[{"name":"shop"}]}`)
			TasksFilesUnreadable(t, f.lander, f.root, rel)
			if rel == "main/_tasks/lists.json" {
				if _, err := f.ReadListsStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
					t.Errorf("the registry read strictly: %v", err)
				}
				return
			}
			if open, _, err := f.OwnerTasksStrict(taskmodel.SharedOwner()); !errors.Is(err, ErrCorrupt) {
				t.Errorf("read strictly: %v, %v", ids(open), err)
			}
			if got := ids(f.Open(asker.User("alice"))); len(got) != 1 || got[0] != "in1" {
				t.Errorf("read leniently: %v", got)
			}
		})
	}
}
