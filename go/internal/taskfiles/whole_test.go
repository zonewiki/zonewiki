package taskfiles

import (
	"context"
	"errors"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// wholeReaders: each reader of a user's tasks, whether it says that it read
// them all; the closed ones of this year (2026) and of the one before.
var wholeReaders = map[string]func(f *fixture, user asker.Asker) bool{
	"open": func(f *fixture, user asker.Asker) bool { _, whole := f.OpenWhole(user); return whole },
	"all":  func(f *fixture, user asker.Asker) bool { _, whole := f.All(user); return whole },
	"recent": func(f *fixture, user asker.Asker) bool {
		_, whole := f.RecentClosed(user, func(*Task) bool { return true })
		return whole
	},
	"years": func(f *fixture, user asker.Asker) bool {
		_, whole := f.ClosedYears(user, func(*Task) bool { return true })
		return whole
	},
	"2026": func(f *fixture, user asker.Asker) bool { return wholeYear(f, user, "2026") },
	"2025": func(f *fixture, user asker.Asker) bool { return wholeYear(f, user, "2025") },
}

// wholeYear: what the three readers of a year's closed tasks say, which
// read the same files; false where one of them does.
func wholeYear(f *fixture, user asker.Asker, year string) bool {
	every := func(*Task) bool { return true }
	_, list := f.ClosedInYear(user, year)
	_, _, page := f.ClosedPage(user, year, every, 5, taskmodel.TaskRef{})
	_, count := f.CountClosedInYear(user, year, every)
	return list && page && count
}

// wholeStore: alice in the group garden, bob not, with a file of each kind
// in garden's tasks folder and in alice's own.
func wholeStore(t *testing.T) *fixture {
	f := newStore(t, "alice", "bob")
	f.inGroups([]string{"garden"}, "alice")
	for _, at := range []string{"garden", "~/alice/home"} {
		f.put(t, at+"/_tasks/lists.json", `{"lists":[{"name":"shop"}]}`)
		for name, text := range map[string]string{"tasks.json": `[{"id":"o","title":"Open"}]`,
			"closed.json":         `[{"id":"c","title":"June","completed":true,"closed_at":"2026-06-01T09:00:00"}]`,
			"closed-2026-05.json": `[{"id":"m","title":"May","completed":true,"closed_at":"2026-05-01T09:00:00"}]`,
			"closed-2025-01.json": `[{"id":"y","title":"Last year","completed":true,"closed_at":"2025-01-01T09:00:00"}]`} {
			f.put(t, at+"/_tasks/lists/shop/"+name, text)
		}
	}
	return f
}

// wholeAlone: no archive in f but what is at rel or below it, so that
// ClosedYears has no other year to read, whose read would say it for it.
func wholeAlone(t *testing.T, f *fixture, rel string) {
	t.Helper()
	for _, at := range []string{"garden", "~/alice/home"} {
		for _, name := range []string{"closed-2026-05.json", "closed-2025-01.json"} {
			if other := path.Join(at, "_tasks/lists/shop", name); other != rel && !strings.HasPrefix(other, rel+"/") {
				f.drop(t, other)
			}
		}
	}
}

// A reader of a user's tasks says that some may be missing where it left
// out a file it couldn't read or parse, or a folder it couldn't list: the
// readers whose answer that is part of, no other. A file that isn't there
// is nothing left out. Who doesn't see the place is told nothing, whatever
// in it can't be read.
func TestAReaderSaysWhetherItReadAllItsUserSees(t *testing.T) {
	every := "open all recent years 2026 2025"
	for name, c := range map[string]struct{ rel, part string }{
		"the open tasks":         {"lists/shop/tasks.json", "open all"},
		"this month's closed":    {"lists/shop/closed.json", "all recent years 2026 2025"},
		"last month's":           {"lists/shop/closed-2026-05.json", "all recent years 2026"},
		"last year's":            {"lists/shop/closed-2025-01.json", "all years 2025"},
		"a list's folder":        {"lists/shop", every},
		"the lists":              {"lists", every},
		"a linked list's folder": {"lists/yard", every},
		"the whole tasks folder": {"", every},
		// What has a dot name is no list's, and nothing is left out for it.
		"an editor's folder":            {"lists/.obsidian", ""},
		"a repository among the lists":  {"lists/.git", ""},
		"a repository in a list":        {"lists/shop/.git", ""},
		"a repository beside the lists": {".git", ""},
	} {
		breaks := map[string]func(t *testing.T, f *fixture, rel string){
			"unreadable": func(t *testing.T, f *fixture, rel string) {
				if !strings.HasSuffix(rel, ".json") {
					wholeAlone(t, f, rel)
				}
				TasksFilesUnreadable(t, f.lander, f.root, rel)
			},
		}
		if strings.HasSuffix(c.rel, ".json") {
			breaks["nonsense"] = func(t *testing.T, f *fixture, rel string) { f.put(t, rel, `[{"id":`) }
			breaks["empty"] = func(t *testing.T, f *fixture, rel string) { f.put(t, rel, "") }
			breaks["a link"] = func(t *testing.T, f *fixture, rel string) {
				tasksFilesOnDiskOnly(t, "a link in a file's place, which only a disk holds")
				f.drop(t, rel)
				wholeAlone(t, f, rel)
				throughStoreLink(t, f, "main/_tasks/elsewhere.json", rel)
			}
			breaks["missing"] = func(t *testing.T, f *fixture, rel string) { f.drop(t, rel) }
		}
		if c.part == "" {
			breaks = map[string]func(t *testing.T, f *fixture, rel string){
				"there": func(t *testing.T, f *fixture, rel string) { f.put(t, rel+"/config", "x") },
			}
		}
		if c.rel == "lists/yard" || c.rel == "lists/.obsidian" {
			delete(breaks, "unreadable") // no yard in wholeStore
			breaks["linked"] = func(t *testing.T, f *fixture, rel string) { throughStoreLink(t, f, "main/elsewhere", rel) }
		}
		for how, breakIt := range breaks {
			for _, at := range []string{"garden", "~/alice/home"} {
				t.Run(name+" "+how+" in "+at, func(t *testing.T) {
					if !strings.HasSuffix(c.rel, ".json") {
						tasksFilesOnDiskOnly(t, "a folder the store can't list, which a store with no folders never holds")
					}
					f := wholeStore(t)
					breakIt(t, f, strings.TrimSuffix(at+"/_tasks/"+c.rel, "/"))
					// A store with no disk can't list what is beside a broken row
					// either, and a link in an archive's name is one of any year.
					wider := how == "unreadable" && !TasksFilesOnDisk || how == "a link"
					for reader, whole := range wholeReaders {
						want := how == "missing" || !slices.Contains(strings.Fields(c.part), reader)
						if got := whole(f, asker.User("alice")); got != want && (got || !wider) {
							t.Errorf("alice, %s: whole %v, want %v", reader, got, want)
						}
						for _, who := range []string{"bob", ""} {
							if !whole(f, asker.User(who)) {
								t.Errorf("%q, who doesn't see it, is told by %s", who, reader)
							}
						}
					}
				})
			}
		}
	}
}

// ReadListsWhole tells an empty registry from one that can't be read.
func TestAReadOfTheListsSaysWhetherTheyCouldBeRead(t *testing.T) {
	owner := taskmodel.SpaceOwner("garden")
	const rel = "garden/_tasks/lists.json"
	for name, c := range map[string]struct {
		breakIt func(f *fixture)
		lists   int
		whole   bool
	}{
		"there":      {func(*fixture) {}, 1, true},
		"missing":    {func(f *fixture) { f.drop(t, rel) }, 0, true},
		"nonsense":   {func(f *fixture) { f.put(t, rel, `{"lists":`) }, 0, false},
		"unreadable": {func(f *fixture) { TasksFilesUnreadable(t, f.lander, f.root, rel) }, 0, false},
	} {
		f := wholeStore(t)
		c.breakIt(f)
		if r, whole := f.ReadListsWhole(owner); len(r.Lists) != c.lists || whole != c.whole {
			t.Errorf("%s: %d lists, whole %v; want %d, %v", name, len(r.Lists), whole, c.lists, c.whole)
		}
	}
}

// wholeFailsOnce: files whose first look at rel fails.
type wholeFailsOnce struct {
	storage.Files
	rel    string
	failed *bool
}

func (w wholeFailsOnce) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if rel == w.rel && !*w.failed {
		*w.failed = true
		return storage.FileInfo{}, errors.New("the disk is away")
	}
	return w.Files.Stat(ctx, rel)
}

// A read that failed once is said by the answer that lacks its tasks,
// though the file can be read again right after, and not by the next.
func TestAReadThatFailedOnceIsSaidByItsAnswerAlone(t *testing.T) {
	f, failed := wholeStore(t), false
	files := wholeFailsOnce{f.lander.Files(), "garden/_tasks/lists/shop/tasks.json", &failed}
	f.Storage = func() storage.Files { return files }
	for i, want := range []int{1, 2} {
		if tasks, whole := f.OpenWhole(asker.User("alice")); len(tasks) != want || whole != (want == 2) {
			t.Errorf("read %d: %d tasks, whole %v; want %d", i+1, len(tasks), whole, want)
		}
	}
}

// wholeGone: files that say of rel, looked at and there, that it isn't
// there to open; before, where not nil, runs first.
type wholeGone struct {
	storage.Files
	rel    string
	before func()
}

func (w wholeGone) Open(ctx context.Context, rel string) (storage.File, error) {
	if rel != w.rel {
		return w.Files.Open(ctx, rel)
	}
	if w.before != nil {
		w.before()
	}
	return nil, storage.ErrNotExist
}

// A file deleted by hand between the look at it and its opening is gone,
// nothing left out; one that is there still, whatever its opening said, is
// one that can't be read, to a write too.
func TestAFileGoneBeforeItIsOpenedIsNotUnread(t *testing.T) {
	const rel = "garden/_tasks/lists/shop/tasks.json"
	for name, gone := range map[string]bool{"deleted": true, "there still": false} {
		t.Run(name, func(t *testing.T) {
			f := wholeStore(t)
			files := wholeGone{Files: f.lander.Files(), rel: rel}
			if gone {
				files.before = func() { f.drop(t, rel) }
			}
			f.Storage = func() storage.Files { return files }
			if _, whole := f.OpenWhole(asker.User("alice")); whole != gone {
				t.Errorf("whole %v, want %v", whole, gone)
			}
			if _, _, err := f.OwnerTasksStrict(taskmodel.SpaceOwner("garden")); (err == nil) != gone {
				t.Errorf("read strictly: %v", err)
			}
		})
	}
}

// What a reader leaves out is in the log with its path, once while it
// lasts, by whichever reader, and again after it could be read.
func TestWhatAReaderLeavesOutIsLoggedOnce(t *testing.T) { // no t.Parallel: StderrOf
	f, alice := wholeStore(t), asker.User("alice")
	for rel, read := range map[string]func() bool{
		"garden/_tasks/lists/shop/tasks.json":          func() bool { return wholeReaders["open"](f, alice) },
		"garden/_tasks/lists/shop/closed.json":         func() bool { return wholeReaders["recent"](f, alice) },
		"~/alice/home/_tasks/lists/shop/closed.json":   func() bool { return wholeReaders["all"](f, alice) },
		"garden/_tasks/lists/shop/closed-2025-01.json": func() bool { return wholeReaders["2025"](f, alice) },
		"garden/_tasks/lists.json": func() bool {
			_, whole := f.ReadListsWhole(taskmodel.SpaceOwner("garden"))
			return whole
		},
	} {
		was := `[{"id":"o","title":"Open"}]`
		if strings.HasSuffix(rel, "lists.json") {
			was = `{"lists":[{"name":"shop"}]}`
		}
		logged := func(text string, whole bool) int {
			f.put(t, rel, text)
			return strings.Count(plaintest.StderrOf(t, func() {
				for range 3 {
					if got := read(); got != whole {
						t.Errorf("%s: whole %v, want %v", rel, got, whole)
					}
				}
			}), rel)
		}
		if a, b, c := logged("{nonsense", false), logged(was, true), logged("{nonsense", false); a != 1 || b != 0 || c != 1 {
			t.Errorf("%s: logged %d times, mended %d, broken again %d; want 1, 0, 1", rel, a, b, c)
		}
		f.put(t, rel, was)
	}
}

// wholeNoArchives: files that can't list the folder rel, asked for alone (as
// its archives are, not with its owner's others).
type wholeNoArchives struct {
	storage.Files
	rel string
}

func (w wholeNoArchives) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if reflect.DeepEqual(in, storage.In(w.rel)) {
		return errors.New("the disk is away")
	}
	return w.Files.Entries(ctx, in, see)
}

// A folder a reader can't list is in the log too, once: the lists', and one
// list's as its archives are looked for.
func TestAFolderAReaderLeavesOutIsLoggedOnce(t *testing.T) { // no t.Parallel: StderrOf
	for rel, shut := range map[string]func(t *testing.T, f *fixture, rel string){
		"garden/_tasks/lists": func(t *testing.T, f *fixture, rel string) {
			tasksFilesOnDiskOnly(t, "a folder the store can't list, which a store with no folders never holds")
			TasksFilesUnreadable(t, f.lander, f.root, rel)
		},
		"garden/_tasks/lists/shop": func(_ *testing.T, f *fixture, rel string) {
			files := wholeNoArchives{f.lander.Files(), rel}
			f.Storage = func() storage.Files { return files }
		},
	} {
		t.Run(rel, func(t *testing.T) {
			f := wholeStore(t)
			shut(t, f, rel)
			said := plaintest.StderrOf(t, func() {
				for range 3 {
					if wholeReaders["2025"](f, asker.User("alice")) {
						t.Error("said to be all")
					}
				}
			})
			if n := strings.Count(said, rel+": "); n != 1 {
				t.Errorf("logged %d times, want once:\n%s", n, said)
			}
		})
	}
}
