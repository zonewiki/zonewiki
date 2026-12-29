package taskfiles

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// unlistedStore: alice's store with partSeed's tasks, garden and yard hers
// too, as hand leaves it; the text of each task file before that, by rel.
func unlistedStore(t *testing.T, hand func(t *testing.T, f *fixture)) (*fixture, map[string]string) {
	t.Helper()
	f := newStore(t, "alice")
	f.inGroups([]string{"garden", "yard"})
	open, closed := partSeed()
	f.write(t, "alice", open, closed, "Make")
	files := f.look(t).bytes
	hand(t, f)
	return f, files
}

// changed: the files of before whose text is another now.
func (f *fixture) changed(t *testing.T, before map[string]string) []string {
	t.Helper()
	var out []string
	for _, rel := range slices.Sorted(maps.Keys(before)) {
		if f.text(t, rel) != before[rel] {
			out = append(out, rel)
		}
	}
	return out
}

// gardenUntold: garden, alice's too, is left out of her places, as a file that
// would say it is hers can't be read; noIDs: nor can the closed spaces' ids
// be told then.
func gardenUntold(noIDs bool) func(*testing.T, *fixture) {
	return func(_ *testing.T, f *fixture) {
		places := f.Places
		f.Places = func(user asker.Asker) ([]Owner, bool) {
			owners, _ := places(user)
			return slices.DeleteFunc(owners, func(o Owner) bool { return o == garden }), true
		}
		if noIDs {
			f.ClosedSpaces = func([]Owner) ([]Owner, error) { return nil, errors.New("not listed") }
		}
	}
}

// writeOf: a write by alice that reads for the task id, and changes with
// change what it read.
func (f *fixture) writeOf(id string, change func(a, c []*Task)) error {
	f.Lock()
	defer f.Unlock()
	alice := asker.User("alice")
	a, c, err := f.ReadTaskForWriteLocked(alice, taskmodel.TaskRef{ID: id})
	if err != nil {
		return err
	}
	change(a, c)
	return f.WriteBothLocked(alice, a, c, "Write")
}

// idsGone: the ids in the task files' texts before that no file has now, one
// that can't be read as a task list left out.
func (f *fixture) idsGone(t *testing.T, before map[string]string) []string {
	t.Helper()
	there := map[string]bool{}
	if err := f.lander.Files().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		if e.Kind != storage.KindLink {
			text, _ := f.read(e.Rel)
			tasks, _ := taskmodel.Parse([]byte(text))
			maps.Copy(there, plannedIDs(tasks))
		}
		return true
	}); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, text := range before {
		tasks, _ := taskmodel.Parse([]byte(text))
		for id := range plannedIDs(tasks) {
			if !there[id] {
				out = append(out, id)
			}
		}
	}
	return out
}

// linkedAt puts a link to target (a path in the wiki's folder) at rel.
func linkedAt(rel, target string) func(*testing.T, *fixture) {
	return func(t *testing.T, f *fixture) {
		t.Helper()
		if err := os.Symlink(filepath.Join(f.root, filepath.FromSlash(target)), filepath.Join(f.root, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
}

// A task that isn't found where a folder couldn't be listed, or a closed file
// can't be read, may be in that one: the write is told to try again, never
// that there is no such task. One found elsewhere, in an archive too, is
// written, also while closed tasks wait to be filed. A list's folder that is a
// link hides no task. So it is beside a place of hers that is left out untold,
// but for an id no task has: that one is gone for certain, where every id can
// be told.
func TestAnIDNotFoundBesideAFailedFolderIsRefused(t *testing.T) {
	bad := func(list, file string) func(t *testing.T, f *fixture) {
		return func(t *testing.T, f *fixture) {
			f.put(t, f.relIn(filepath.Join(f.dirOf(garden, list), file)), "not a task list")
		}
	}
	for name, c := range map[string]struct {
		hand  func(t *testing.T, f *fixture)
		hides []string // the tasks that can't be looked for; "none" is no task's
		disk  bool
	}{
		"a list's folder not listed": {hand: func(t *testing.T, f *fixture) {
			files := f.Storage
			f.Storage = func() storage.Files { return unlistedFiles{files(), "beds"} }
		}, hides: []string{"g1", "gc", "none"}},
		"a closed file not readable":   {hand: bad("beds", "closed.json"), hides: []string{"gc", "none"}},
		"an archive not readable":      {hand: bad("", "closed-2026-02.json"), hides: []string{"none"}},
		"a link in an archive's place": {hand: linkedAt("main/_tasks/closed-2026-02.json", "main/_tasks/tasks.json"), hides: []string{"none"}, disk: true},
		"a link in a folder's place":   {hand: linkedAt("main/_tasks/lists/away", "garden/_tasks/lists/beds"), disk: true},
		"a place left out untold":      {hand: gardenUntold(false), hides: []string{"g1", "gc"}},
		"a place left out untold, not readable": {hand: func(t *testing.T, f *fixture) {
			bad("beds", "closed.json")(t, f)
			gardenUntold(false)(t, f)
		}, hides: []string{"g1", "gc", "none"}},
		"a place left out untold, the ids not told": {hand: gardenUntold(true), hides: []string{"g1", "gc", "none"}},
	} {
		if c.disk && !TasksFilesOnDisk {
			continue
		}
		for _, id := range []string{"o1", "c1", "a1", "g1", "gc", "none"} {
			for _, ended := range []bool{false, true} {
				f, before := unlistedStore(t, c.hand)
				if ended {
					f.now = july
				}
				before = maps.Clone(before)
				for rel := range before {
					before[rel] = f.text(t, rel)
				}
				hidden := slices.Contains(c.hides, id)
				err := f.writeOf(id, func(a, cl []*Task) {
					if hidden {
						t.Errorf("%s: %s read as no task", name, id)
					}
					if id != "none" && !hidden {
						retitle(a, cl, id)
					}
				})
				changed := f.changed(t, before)
				if lost := f.idsGone(t, before); len(lost) > 0 {
					t.Errorf("%s, %s (a month ended: %v): err %v, lost %q", name, id, ended, err, lost)
				}
				switch {
				case hidden && (!errors.Is(err, ErrCorrupt) || len(changed) > 0):
					t.Errorf("%s, %s (a month ended: %v): err %v, changed %q; want ErrCorrupt and nothing", name, id, ended, err, changed)
				case !hidden && (err != nil || !ended && (len(changed) == 0) != (id == "none")):
					t.Errorf("%s, %s (a month ended: %v): err %v, changed %q", name, id, ended, err, changed)
				}
			}
		}
	}
}

// What a write of open tasks is about, a reorder's, may be in a folder that
// couldn't be listed, or in a place left out untold: refused, not passed over.
// Beside one a write about other tasks, or about none (a new one), goes on;
// beside a place left out also one about a task closed in a place she has, and
// about one that is gone for certain.
func TestOpenTasksNotFoundBesideAFailedFolderAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		hand  func(t *testing.T, f *fixture)
		hides []string // the ids that refuse the read
	}{
		"every folder listed": {hand: func(*testing.T, *fixture) {}},
		"a folder fails": {hand: func(_ *testing.T, f *fixture) {
			files := f.Storage
			f.Storage = func() storage.Files { return unlistedFiles{files(), "beds"} }
		}, hides: []string{"g1", "G1", "c1", "none"}},
		"a place left out untold":                   {hand: gardenUntold(false), hides: []string{"g1", "G1"}},
		"a place left out untold, the ids not told": {hand: gardenUntold(true), hides: []string{"g1", "G1", "none"}},
	} {
		f, _ := unlistedStore(t, c.hand)
		f.Lock()
		for _, ids := range [][]string{nil, {"o1"}, {"o1", "g1"}, {"G1"}, {"o1", "c1"}, {"none"}} {
			var refs []taskmodel.TaskRef
			for _, id := range ids {
				refs = append(refs, taskmodel.TaskRef{ID: id})
			}
			tasks, err := f.ReadOpenStrict(asker.User("alice"), refs...)
			refused := slices.ContainsFunc(ids, func(id string) bool { return slices.Contains(c.hides, id) })
			if refused && (!errors.Is(err, ErrCorrupt) || tasks != nil) || !refused && (err != nil || len(tasks) == 0) {
				t.Errorf("%s, %q: %d tasks, err %v", name, ids, len(tasks), err)
			}
			if refused {
				if err := f.WriteOpenLocked(asker.User("alice"), tasks, "Write"); !errors.Is(err, ErrChanged) {
					t.Errorf("%s, %q: a write after the refusal: %v, want ErrChanged", name, ids, err)
				}
			}
		}
		f.Unlock()
	}
}

// A link in the place of a list's folder or of an archive keeps no other list
// from being written: one of the Inbox, of another list, of the space's other
// closed tasks, also when a month has ended. What would go into the link's
// place is refused, nothing written, nothing behind the link touched.
func TestAWriteBesideALinkGoesThrough(t *testing.T) {
	if !TasksFilesOnDisk {
		t.Skip("only a disk holds a link")
	}
	shared := taskmodel.SharedOwner()
	for _, link := range []string{"main/_tasks/lists/away", "main/_tasks/lists/board/closed-2026-02.json"} {
		target := map[bool]string{true: "garden/_tasks/lists/beds/closed.json", false: "garden/_tasks/lists/beds"}[strings.HasSuffix(link, ".json")]
		for _, now := range []time.Time{{}, july} {
			for _, id := range []string{"i1", "o1", "c1", "a1", "g1"} {
				f, before := unlistedStore(t, linkedAt(link, target))
				if !now.IsZero() {
					f.now = now
				}
				err := f.writeOf(id, func(a, c []*Task) { retitle(a, c, id) })
				if changed := f.changed(t, before); err != nil || len(changed) == 0 {
					t.Errorf("%s beside %s (now %v): err %v, changed %q", id, link, now, err, changed)
				}
			}
		}
		f, before := unlistedStore(t, linkedAt(link, target))
		err := f.writeOf("o1", func(a, c []*Task) {
			if strings.HasSuffix(link, ".json") {
				pick(a, c, "o1").ClosedAt = "2026-02-05T10:00:00"
			} else {
				moveTo(a, c, "o1", shared, "away")
			}
		})
		if changed := f.changed(t, before); err == nil && strings.HasSuffix(link, "away") || len(changed) > 0 && err != nil {
			t.Errorf("a task put into %s: err %v, changed %q; want it refused and nothing changed", link, err, changed)
		}
		if f.text(t, "garden/_tasks/lists/beds/closed.json") != before["garden/_tasks/lists/beds/closed.json"] || f.text(t, "garden/_tasks/lists/beds/tasks.json") != before["garden/_tasks/lists/beds/tasks.json"] {
			t.Errorf("a task put into %s: what the link leads to changed", link)
		}
	}
}

// Why a folder can't be told is logged once while it stays so, whatever is
// read or written beside it and whoever is refused; mended and broken again,
// once more.
func TestAFailedFolderIsLoggedOnce(t *testing.T) {
	const link = "main/_tasks/closed-2026-02.json"
	for _, disk := range []bool{false, true} {
		if disk && !TasksFilesOnDisk {
			continue
		}
		f, _ := unlistedStore(t, func(*testing.T, *fixture) {})
		files := f.Storage
		word, broken := "can't list beds", func() { f.Storage = func() storage.Files { return unlistedFiles{files(), "beds"} } }
		mended := func() { f.Storage = files }
		if disk {
			word, broken = "closed-2026-02.json", func() { linkedAt(link, "main/_tasks/tasks.json")(t, f) }
			mended = func() {
				if err := os.Remove(filepath.Join(f.root, link)); err != nil {
					t.Fatal(err)
				}
			}
		}
		alice := asker.User("alice")
		said := func(errs int) int {
			got := 0
			log := plaintest.StderrOf(t, func() {
				for _, id := range []string{"o1", "a1", "none"} {
					if f.writeOf(id, func(a, c []*Task) {
						if id != "none" {
							retitle(a, c, id)
						}
					}) != nil {
						got++
					}
				}
				f.Lock()
				if _, _, err := f.ReadForWriteLocked(alice); err != nil {
					got++
				}
				f.Unlock()
				if _, err := f.FindStrict("none"); err != nil {
					got++
				}
				if _, _, err := f.ReadAllStrict(alice); err != nil {
					got++
				}
				_, _ = f.OpenOf(taskmodel.SharedOwner()) // not refused for an archive's link, and says it no second time
			})
			if got != errs {
				t.Errorf("a link: %v: %d refused, want %d", disk, got, errs)
			}
			return strings.Count(log, word)
		}
		for round := range 2 {
			broken()
			first := strings.Count(plaintest.StderrOf(t, func() {
				if err := f.writeOf("o1", func(a, c []*Task) { retitle(a, c, "o1") }); err != nil {
					t.Error(err)
				}
			}), word)
			if more := said(4) + said(4); first != 1 || more != 0 {
				t.Errorf("a link: %v, broken %d times: said %d times by the first write, %d after it; want once and never", disk, round+1, first, more)
			}
			mended()
			if n := said(0); n != 0 {
				t.Errorf("a link: %v, mended: said %d times", disk, n)
			}
		}
	}
}

// handedFiles: a store in which hand runs before the k-th look at rel or read
// of it, counted in n.
type handedFiles struct {
	storage.Files
	rel  string
	k    int
	n    *int
	hand func()
}

func (h handedFiles) touch(rel string) {
	if rel == h.rel {
		if *h.n++; *h.n == h.k {
			h.hand()
		}
	}
}

func (h handedFiles) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	h.touch(rel)
	return h.Files.Stat(ctx, rel)
}

func (h handedFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	h.touch(rel)
	return h.Files.Open(ctx, rel)
}

// A closed file a write by id didn't read and puts a task into is looked at,
// then read: a hand edit at any moment between, before each look at it and
// each read, is in the file after, joined or the write refused.
func TestAHandEditBeforeAnUnreadClosedFileIsReadIsKept(t *testing.T) {
	shared := taskmodel.SharedOwner()
	const rel = "main/_tasks/lists/board/closed.json"
	for _, cold := range []bool{false, true} { // the store has the file parsed, or not
		refused, joined := 0, 0
		for k, n := 1, 1; n >= k; k++ {
			n = 0
			c := partCase{ids: []string{"o2"}, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
				if slices.ContainsFunc(f.Store.read.closed, func(r closedFile) bool { return f.relIn(r.path) == rel }) {
					t.Fatal("the write read the file")
				}
				held, ok := taskmodel.Parse([]byte(f.text(t, rel)))
				text, err := taskmodel.Encode(append(held, in("board", task("byhand", shared, "2026-06-02T10:00:00"))))
				if !ok || err != nil {
					t.Fatal(ok, err)
				}
				if cold {
					f.put(t, rel, f.text(t, rel)+"\n")
				}
				files := f.Storage
				f.Storage = func() storage.Files {
					return handedFiles{files(), rel, k, &n, func() { f.put(t, rel, text) }}
				}
				x := pick(a, cl, "o2")
				x.ClosedAt = "2026-06-03T10:00:00"
				return slices.DeleteFunc(a, func(y *Task) bool { return y == x }), append(cl, x)
			}}
			r := c.run(t, false, 0, partKill)
			if n < k {
				break
			}
			if !r.after.in("byhand", shared) || len(r.lost()) > 0 || r.err != nil && !errors.Is(r.err, ErrCorrupt) {
				t.Errorf("a hand edit before look %d (parsed: %v): err %v, changed %q, lost %q", k, !cold, r.err, changedFiles(r), r.lost())
			}
			if r.err != nil {
				refused++
			} else {
				joined++
			}
		}
		if refused == 0 || joined == 0 {
			t.Errorf("parsed: %v: %d refused, %d joined; want both", !cold, refused, joined)
		}
	}
}
