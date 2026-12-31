package taskfiles

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// The Closed view of a year, and the years there are: over the months'
// files, those Zonewiki wrote and those put there by hand, and what is still in
// closed.json.
func TestClosedByYear(t *testing.T) {
	f := newStore(t, "alice")
	f.lockRead("alice")
	_ = f.WriteBothLocked(asker.User("alice"), nil, []*Task{task("now", taskmodel.SharedOwner(), "2026-06-01T10:00:00"), task("spring", taskmodel.SharedOwner(), "2026-03-01T10:00:00"), task("undated", taskmodel.SharedOwner(), "x"),
		task("old", taskmodel.SharedOwner(), "2024-05-01T10:00:00"), task("older", taskmodel.SharedOwner(), "2024-01-01T10:00:00"), task("hers", taskmodel.UserOwner("alice"), "2023-01-02T10:00:00")}, "Write")
	f.Unlock()
	// A month's file put there by hand, beside Zonewiki's of that year, and
	// another year only in such files; not Zonewiki's writes.
	f.put(t, "main/_tasks/closed-2024-07.json", `[{"id": "yearfile", "title": "T", "closed_at": "2024-07-01T10:00:00"}]`)
	f.put(t, "main/_tasks/closed-2022-07.json", `[{"id": "y22", "title": "T", "closed_at": "2022-07-01T10:00:00"}]`)
	f.put(t, "~/alice/home/_tasks/closed-2021-07.json", `[{"id": "h21", "title": "T", "closed_at": "2021-07-01T10:00:00"}]`)
	for year, want := range map[string][]string{"2026": {"now", "undated", "spring"}, "2024": {"older", "old", "yearfile"}, "2023": {"hers"},
		"2022": {"y22"}, "2021": {"h21"}, "2025": {}, "2027": {}} {
		if got := ids(tasksRead(f.ClosedInYear(asker.User("alice"), year))); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", year, got, want)
		}
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2023"))); len(got) != 0 {
		t.Errorf("alice's 2023 for someone else: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2021"))); len(got) != 0 {
		t.Errorf("alice's 2021 for someone else: %v", got)
	}
	for _, x := range tasksRead(f.ClosedInYear(asker.User("alice"), "2021")) {
		if x.Owner != taskmodel.UserOwner("alice") {
			t.Errorf("%s: %q's", x.ID, x.Owner)
		}
	}
	every := func(*Task) bool { return true }
	if got, _ := f.ClosedYears(asker.User("alice"), every); !reflect.DeepEqual(got, []string{"2026", "2024", "2023", "2022", "2021"}) {
		t.Errorf("alice's years: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User(""), every); !reflect.DeepEqual(got, []string{"2026", "2024", "2022"}) {
		t.Errorf("without her own: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User("alice"), func(t *Task) bool { return t.ID == "hers" }); !reflect.DeepEqual(got, []string{"2026", "2023"}) {
		t.Errorf("a scope: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User("alice"), func(t *Task) bool { return t.ID == "yearfile" }); !reflect.DeepEqual(got, []string{"2026", "2024"}) {
		t.Errorf("a scope with a task in a file put by hand: %v", got)
	}
	// A scope asks whose a task is (a private list's): the archives' tasks
	// say it, those Zonewiki wrote (2023) and those it only read (2021).
	if got, _ := f.ClosedYears(asker.User("alice"), func(t *Task) bool { return t.Owner == taskmodel.UserOwner("alice") }); !reflect.DeepEqual(got, []string{"2026", "2023", "2021"}) {
		t.Errorf("her own tasks' years: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User("alice"), func(t *Task) bool { return t.Owner == taskmodel.SharedOwner() }); !reflect.DeepEqual(got, []string{"2026", "2024", "2022"}) {
		t.Errorf("the shared tasks' years: %v", got)
	}
	if f.PastYear(task("x", taskmodel.SharedOwner(), "2025-12-31T23:59:59")) != "2025" || f.PastYear(task("x", taskmodel.SharedOwner(), "2026-01-01T00:00:00")) != "" ||
		ClosedYear(task("x", taskmodel.SharedOwner(), "20")) != "" {
		t.Error("past years")
	}
	for at, want := range map[string]string{"2026-05-31T23:59:59": "2026-05", "2026-06-01T00:00:00": "", "2026-07-01T00:00:00": "",
		"2025-12-31T23:59:59": "2025-12", "2025-06-01": "2025-06", "": "", "x": "", "2025": "", "2025-1-02T10:00:00": "", "2025/01/02": ""} {
		if got := pastMonthOf(task("x", taskmodel.SharedOwner(), at), f.currentMonth()); got != want {
			t.Errorf("the month of %q: %q, want %q", at, got, want)
		}
	}
}

// A month ends, and a year: what closed.json holds stays there, and in its
// year's Closed view, until the next write (or start), which files it under
// its month; a task closed then is this month's.
func TestAMonthAndAYearEnd(t *testing.T) {
	f := newStore(t)
	f.now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	f.write(t, "", []*Task{task("open", taskmodel.SharedOwner(), "")}, []*Task{task("nov", taskmodel.SharedOwner(), "2026-11-30T23:59:59"), task("dec", taskmodel.SharedOwner(), "2026-12-01T00:00:00")}, "Write")
	if got := f.names(t); !reflect.DeepEqual(got, []string{"main/_tasks/closed-2026-11.json", "main/_tasks/closed.json", "main/_tasks/tasks.json"}) {
		t.Fatalf("in december: %v", got)
	}
	// The year turns; nothing is written.
	f.now = time.Date(2027, 1, 1, 0, 0, 1, 0, time.UTC)
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2027"))); len(got) != 0 {
		t.Errorf("2027, before anything was closed in it: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2026"))); !reflect.DeepEqual(got, []string{"dec", "nov"}) {
		t.Errorf("2026, seen from 2027: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User(""), func(*Task) bool { return true }); !reflect.DeepEqual(got, []string{"2027", "2026"}) {
		t.Errorf("the years: %v", got)
	}
	if f.PastYear(task("x", taskmodel.SharedOwner(), "2026-12-01T00:00:00")) != "2026" {
		t.Error("december isn't last year")
	}
	// A task is closed in January: one write, which also files December.
	f.commits = nil
	f.rewrite(t, "", "Close", func(active, closed []*Task) ([]*Task, []*Task) {
		active[0].ClosedAt = "2027-01-01T00:00:01"
		return nil, append(closed, active[0])
	})
	for rel, want := range map[string]string{"main/_tasks/closed.json": "open", "main/_tasks/closed-2026-12.json": "dec", "main/_tasks/closed-2026-11.json": "nov"} {
		if got := f.text(t, rel); !strings.Contains(got, `"id": "`+want+`"`) || strings.Count(got, `"id"`) != 1 {
			t.Errorf("%s: %q, want only %s", rel, got, want)
		}
	}
	// The files that gain a task are written before those that lose one.
	if want := []string{"|Close|main/_tasks/closed-2026-12.json main/_tasks/closed.json main/_tasks/tasks.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q, want %q", f.commits, want)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2027"))); !reflect.DeepEqual(got, []string{"open"}) {
		t.Errorf("2027: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2026"))); !reflect.DeepEqual(got, []string{"nov", "dec"}) {
		t.Errorf("2026: %v", got)
	}
	// February: January's task is in closed.json until Zonewiki starts.
	f.now = time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	f.commits = nil
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if want := []string{"|Archive closed tasks|main/_tasks/closed-2027-01.json main/_tasks/closed.json"}; !reflect.DeepEqual(f.commits, want) {
		t.Errorf("a start in february: %q, want %q", f.commits, want)
	}
	if f.text(t, "main/_tasks/closed.json") != "[]\n" || !strings.Contains(f.text(t, "main/_tasks/closed-2027-01.json"), `"id": "open"`) {
		t.Errorf("after it: %q %q", f.text(t, "main/_tasks/closed.json"), f.text(t, "main/_tasks/closed-2027-01.json"))
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2027"))); !reflect.DeepEqual(got, []string{"open"}) {
		t.Errorf("2027, from february: %v", got)
	}
	// The clock set back (a host's wrong date put right): January is this
	// month again, its file goes; and a task closed "next month" is this
	// month's, in closed.json.
	f.now = time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	f.rewrite(t, "", "Back", func(active, closed []*Task) ([]*Task, []*Task) {
		return active, append(closed, task("ahead", taskmodel.SharedOwner(), "2027-03-01T10:00:00"))
	})
	if got := f.ids(t, "main/_tasks/closed.json"); !reflect.DeepEqual(got, []string{"open", "ahead"}) {
		t.Errorf("closed.json with the clock set back: %v", got)
	}
	if got := f.names(t); !reflect.DeepEqual(got, []string{"main/_tasks/closed-2026-11.json", "main/_tasks/closed-2026-12.json", "main/_tasks/closed.json", "main/_tasks/tasks.json"}) {
		t.Errorf("the files with the clock set back: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2027"))); !reflect.DeepEqual(got, []string{"open", "ahead"}) {
		t.Errorf("2027 with it: %v", got)
	}
}

// An archive whose last task is reopened (or deleted) is removed, and the
// removal is in the write's commit; closed.json stays, empty; closed again
// later, the task is this month's.
func TestAnEmptiedArchiveIsRemoved(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", nil, []*Task{task("s1", taskmodel.SharedOwner(), "2026-03-01T10:00:00"), task("s2", taskmodel.SharedOwner(), "2026-03-02T10:00:00"), task("s3", taskmodel.SharedOwner(), "2026-06-01T10:00:00"),
		task("a1", taskmodel.UserOwner("alice"), "2025-03-01T10:00:00")}, "Write")
	reopen := func(id string) {
		t.Helper()
		f.rewrite(t, "alice", "Reopen "+id, func(active, closed []*Task) ([]*Task, []*Task) {
			i := slices.IndexFunc(closed, func(x *Task) bool { return x.ID == id })
			if i < 0 {
				t.Fatalf("no closed task %s", id)
			}
			x := closed[i]
			x.ClosedAt = ""
			return append(active, x), slices.Delete(closed, i, i+1)
		})
	}
	f.commits = nil
	reopen("s1") // not the last one: the file stays
	if got := f.ids(t, "main/_tasks/closed-2026-03.json"); !reflect.DeepEqual(got, []string{"s2"}) {
		t.Errorf("march after one left: %v", got)
	}
	reopen("s2")
	reopen("a1")
	reopen("s3")
	if got := f.names(t); !reflect.DeepEqual(got, []string{"main/_tasks/closed.json", "main/_tasks/tasks.json", "~/alice/home/_tasks/tasks.json"}) {
		t.Errorf("the files: %v", got)
	}
	if f.text(t, "main/_tasks/closed.json") != "[]\n" {
		t.Errorf("closed.json: %q", f.text(t, "main/_tasks/closed.json"))
	}
	want := []string{"alice|Reopen s1|main/_tasks/tasks.json main/_tasks/closed-2026-03.json", "alice|Reopen s2|main/_tasks/tasks.json main/_tasks/closed-2026-03.json",
		"alice|Reopen a1|~/alice/home/_tasks/tasks.json ~/alice/home/_tasks/closed-2025-03.json", "alice|Reopen s3|main/_tasks/tasks.json main/_tasks/closed.json"}
	if !reflect.DeepEqual(f.commits, want) {
		t.Errorf("commits %q,\nwant %q", f.commits, want)
	}
	if got := ids(f.Open(asker.User("alice"))); !reflect.DeepEqual(got, []string{"s1", "s2", "s3", "a1"}) {
		t.Errorf("open: %v", got)
	}
	if got, _ := f.ClosedYears(asker.User("alice"), func(*Task) bool { return true }); !reflect.DeepEqual(got, []string{"2026"}) {
		t.Errorf("the years: %v", got)
	}
	// A removed file isn't remembered as it was: the same month again.
	f.rewrite(t, "alice", "Close", func(active, closed []*Task) ([]*Task, []*Task) {
		active[1].ClosedAt = "2026-03-02T10:00:00"
		return slices.Delete(slices.Clone(active), 1, 2), append(closed, active[1])
	})
	if got := f.ids(t, "main/_tasks/closed-2026-03.json"); !reflect.DeepEqual(got, []string{"s2"}) {
		t.Errorf("march again: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User("alice"), "2026"))); !reflect.DeepEqual(got, []string{"s2"}) {
		t.Errorf("2026: %v", got)
	}
}

// At start, closed tasks of earlier months go into their archives, every
// owner's in one commit; run again, there is nothing to do.
func TestArchiveOldClosed(t *testing.T) {
	f := newStore(t, "alice")
	for owner, id := range map[Owner]string{taskmodel.SharedOwner(): "s", taskmodel.UserOwner("alice"): "a"} {
		f.putTasks(t, f.ClosedPath(owner), []*Task{task(id+"-old", owner, "2025-02-03T10:00:00"), task(id+"-spring", owner, "2026-02-03T10:00:00"),
			task(id+"-new", owner, "2026-06-01T08:00:00"), task(id+"-undated", owner, "sometime")})
	}
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	for rel, want := range map[string][]string{"main/_tasks/closed.json": {"s-new", "s-undated"}, "main/_tasks/closed-2025-02.json": {"s-old"}, "main/_tasks/closed-2026-02.json": {"s-spring"},
		"~/alice/home/_tasks/closed.json": {"a-new", "a-undated"}, "~/alice/home/_tasks/closed-2025-02.json": {"a-old"},
		"~/alice/home/_tasks/closed-2026-02.json": {"a-spring"}} {
		if got := f.ids(t, rel); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
	want := "|Archive closed tasks|main/_tasks/closed-2025-02.json main/_tasks/closed-2026-02.json main/_tasks/closed.json" +
		" ~/alice/home/_tasks/closed-2025-02.json ~/alice/home/_tasks/closed-2026-02.json ~/alice/home/_tasks/closed.json"
	if len(f.commits) != 1 || f.commits[0] != want {
		t.Errorf("commits: %q,\nwant one: %q", f.commits, want)
	}
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if len(f.commits) != 1 {
		t.Errorf("a second run committed: %q", f.commits)
	}
	if got, err := f.Files([]Owner{taskmodel.SharedOwner()}); err != nil || len(got) != 4 || got[2].Path != f.ArchivePath(taskmodel.SharedOwner(), "2025-02") || got[3].Path != f.ArchivePath(taskmodel.SharedOwner(), "2026-02") || got[0].Owner != taskmodel.SharedOwner() {
		t.Errorf("the shared files: %+v", got)
	}
	if got, err := f.Files([]Owner{taskmodel.UserOwner("alice")}); err != nil || len(got) != 4 || got[1].Path != f.ClosedPath(taskmodel.UserOwner("alice")) || got[3].Owner != taskmodel.UserOwner("alice") {
		t.Errorf("alice's files: %+v", got)
	}
	// Only closed-YYYY-MM.json are archives (the others are names the
	// store's rules refuse: only a disk holds them).
	if !TasksFilesOnDisk {
		return
	}
	for _, name := range []string{"closed-2025.json", "completed.json", "closed-backup.json", "closed-2025-2.json", "closed-2025-02-01.json", "closed-25.json", "xclosed-2025.json", "closed-2025.json.bak"} {
		f.put(t, "main/_tasks/"+name, `[{"id": "stray", "title": "T", "closed_at": "2001-01-01T10:00:00"}]`)
	}
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if len(f.commits) != 1 || len(f.Archives(taskmodel.SharedOwner())) != 2 || slices.Contains(ids(tasksRead(f.All(asker.User("")))), "stray") {
		t.Errorf("other files taken for archives: %q %v", f.commits, f.Archives(taskmodel.SharedOwner()))
	}
}

// The month's end is filed by Zonewiki itself, not for an asker: a space
// nobody writes in (everyone:reads, its owners away) has its closed tasks
// of a month that ended archived at start all the same, which no reader's
// write does for it (mayWritePlanned leaves its files as they are).
func TestArchiveOldClosedAsksNobody(t *testing.T) {
	f := newStore(t, "alice")
	f.MayWrite = func(asker.Asker, ...Owner) error { return errors.New("reads alone") }
	f.putTasks(t, f.ClosedPath(taskmodel.SharedOwner()), []*Task{task("s-old", taskmodel.SharedOwner(), "2025-02-03T10:00:00")})
	f.ArchiveOldClosed(f.EveryOwner(), archivedWords)
	if got := f.ids(t, "main/_tasks/closed-2025-02.json"); !reflect.DeepEqual(got, []string{"s-old"}) {
		t.Errorf("the archive holds %v", got)
	}
}

// An archive nobody read for a while is no longer kept parsed; the open
// tasks and this month's closed ones stay.
func TestIdleArchivesAreForgotten(t *testing.T) {
	f := newStore(t)
	f.write(t, "", []*Task{task("o1", taskmodel.SharedOwner(), "")}, []*Task{task("c1", taskmodel.SharedOwner(), "2026-06-01T09:00:00"), task("c2", taskmodel.SharedOwner(), "2025-01-02T09:00:00")}, "Write")
	_, _ = f.All(asker.User(""))
	kept := func() []string {
		f.parsed.Lock()
		defer f.parsed.Unlock()
		var out []string
		for p := range f.parsed.files {
			out = append(out, filepath.Base(p))
		}
		slices.Sort(out)
		return out
	}
	if got := kept(); !reflect.DeepEqual(got, []string{"closed-2025-01.json", "closed.json", "tasks.json"}) {
		t.Fatalf("kept after a read of everything: %v", got)
	}
	f.parsed.Lock()
	f.forgetOldArchives(time.Now().Add(archiveKept + time.Minute))
	f.parsed.Unlock()
	if got := kept(); !reflect.DeepEqual(got, []string{"closed.json", "tasks.json"}) {
		t.Errorf("kept after the archive was idle: %v", got)
	}
	if got := ids(tasksRead(f.ClosedInYear(asker.User(""), "2025"))); !reflect.DeepEqual(got, []string{"c2"}) {
		t.Errorf("read again: %v", got)
	}
	// A write parses no file, and forgets them too.
	f.parsed.Lock()
	for rel, file := range f.parsed.files {
		file.used = file.used.Add(-archiveKept - time.Minute)
		f.parsed.files[rel] = file
	}
	f.parsed.Unlock()
	f.one(t, "", "o1", "Retitle", func(active, closed []*Task) ([]*Task, []*Task) {
		active[0].Title = "Another"
		return active, closed
	})
	if got := kept(); !reflect.DeepEqual(got, []string{"closed.json", "tasks.json"}) {
		t.Errorf("kept after a write, the archive idle: %v", got)
	}
}

// An archive is an earlier month's closed file, not this month's nor an
// open one.
func TestIsArchiveIsAnEarlierMonthsClosedFile(t *testing.T) {
	for path, want := range map[string]bool{
		"main/_tasks/closed-2026-03.json":         true,
		"~/alice/home/_tasks/closed-2025-12.json": true,
		"main/_tasks/closed.json":                 false,
		"main/_tasks/tasks.json":                  false,
		"main/_tasks/closed-2026-03.json.tmp":     false,
	} {
		if got := IsArchive(path); got != want {
			t.Errorf("IsArchive(%q) = %v, want %v", path, got, want)
		}
	}
}

// Unfiled: a closed task of an earlier month in an owner's closed.json
// waits to be filed; this month's don't, nor one of an owner not asked.
func TestUnfiledFindsAnEarlierMonthInClosedJSON(t *testing.T) {
	f := newStore(t, "alice")
	f.put(t, "main/_tasks/closed.json", `[{"id":"s","title":"S","closed_at":"2026-06-01T10:00:00Z"}]`)
	f.put(t, "~/alice/home/_tasks/closed.json", `[{"id":"a","title":"A","closed_at":"2026-05-31T10:00:00Z"}]`)
	shared, alice := taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	if f.Unfiled(shared) || !f.Unfiled(alice) {
		t.Errorf("unfiled: shared %v, alice %v; want alice's alone", f.Unfiled(shared), f.Unfiled(alice))
	}
}

// A write while a closed task waits to be filed gives, of two owners' tasks
// of the id it is for, the one a write of its own files finds first (this
// month's files, then the newest month) first. Every file keeps its tasks'
// order: a write of the one task leaves the other's file as it is.
func TestAWriteWhileAClosedTaskWaitsLooksInTheSameOrder(t *testing.T) {
	const march, april, now = "main/_tasks/closed-2026-03.json", "~/alice/home/_tasks/closed-2026-04.json", "~/alice/home/_tasks/closed.json"
	closed := func(id, day string) string {
		return `{"id":"` + id + `","title":"T","closed_at":"2026-` + day + `T10:00:00Z"}`
	}
	for id, first := range map[string]string{"two": "alice", "s2": "", "a2": "alice"} {
		t.Run(id, func(t *testing.T) {
			f := newStore(t, "alice")
			f.put(t, march, "["+closed("s1", "03-01")+","+closed("two", "03-02")+","+closed("s2", "03-03")+"]")
			f.put(t, april, "["+closed("a1", "04-01")+","+closed("two", "04-02")+","+closed("a2", "04-03")+"]")
			f.put(t, now, "["+closed("waits", "05-31")+"]")
			f.one(t, "alice", id, "Tag it", func(active, closed []*Task) ([]*Task, []*Task) {
				i := slices.IndexFunc(closed, func(t *Task) bool { return t.ID == id })
				if got := closed[i].Owner.String(); got != first {
					t.Errorf("the write takes the task of %q, want %q", got, first)
				}
				closed[i].Tags = []string{"x"}
				return active, closed
			})
			if shared, alice := f.ids(t, march), f.ids(t, april); !slices.Equal(shared, []string{"s1", "two", "s2"}) || !slices.Equal(alice, []string{"a1", "two", "a2"}) {
				t.Errorf("the files hold %v and %v, want each in its order", shared, alice)
			}
		})
	}
}

// A closed task in two files of its owner (a write that stopped between
// them) is in the Closed view once, its newer copy, in that copy's year
// alone, and the list, its page and its count agree on it; All has it once
// too. Of two copies as new as each other the one in closed.json. The same
// id in two owners' files is two tasks.
func TestAClosedTaskInTwoFilesIsInItsYearOnce(t *testing.T) {
	const month, march, december = "main/_tasks/closed.json", "main/_tasks/closed-2026-03.json", "main/_tasks/closed-2025-12.json"
	copyOf := func(title, closedAt, changedAt string) string {
		return `[{"id":"x","title":"` + title + `","closed_at":"` + closedAt + `","history":[{"at":"` + changedAt + `","event":"done"}]}]`
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  map[string][]string // the titles in each year's view
		all   int
	}{
		"closed.json's newer": {map[string]string{month: copyOf("new", "2026-03-02T10:00:00", "2026-06-01T10:00:00"), march: copyOf("old", "2026-03-02T10:00:00", "2026-03-02T10:00:00")},
			map[string][]string{"2026": {"new"}, "2025": {}}, 1},
		"the archive's newer, closed earlier": {map[string]string{month: copyOf("old", "2026-06-01T10:00:00", "2026-06-01T10:00:00"), march: copyOf("new", "2026-03-02T10:00:00", "2026-06-02T10:00:00")},
			map[string][]string{"2026": {"new"}, "2025": {}}, 1},
		"as new as each other": {map[string]string{month: copyOf("month", "2026-03-02T10:00:00", "2026-03-02T10:00:00"), march: copyOf("march", "2026-03-02T10:00:00", "2026-03-02T10:00:00")},
			map[string][]string{"2026": {"month"}, "2025": {}}, 1},
		"closed again this year": {map[string]string{month: copyOf("new", "2026-06-01T10:00:00", "2026-06-01T10:00:00"), december: copyOf("old", "2025-12-02T10:00:00", "2025-12-02T10:00:00")},
			map[string][]string{"2026": {"new"}, "2025": {}}, 1},
		"last year's in both": {map[string]string{month: copyOf("month", "2025-12-02T10:00:00", "2025-12-02T10:00:00"), december: copyOf("december", "2025-12-02T10:00:00", "2025-12-02T10:00:00")},
			map[string][]string{"2026": {}, "2025": {"month"}}, 1},
		"two lists' archives": {map[string]string{"main/_tasks/lists/ahead/closed-2026-03.json": copyOf("old", "2026-03-02T10:00:00", "2026-03-02T10:00:00"), "main/_tasks/lists/board/closed-2026-03.json": copyOf("new", "2026-03-02T10:00:00", "2026-03-03T10:00:00")},
			map[string][]string{"2026": {"new"}, "2025": {}}, 1},
		"two owners": {map[string]string{month: copyOf("shared", "2026-06-02T10:00:00", "2026-06-02T10:00:00"), "~/alice/home/_tasks/closed-2026-03.json": copyOf("hers", "2026-03-02T10:00:00", "2026-03-02T10:00:00")},
			map[string][]string{"2026": {"shared", "hers"}, "2025": {}}, 2},
	} {
		t.Run(name, func(t *testing.T) {
			f := newStore(t, "alice")
			for rel, text := range c.files {
				f.put(t, rel, text)
			}
			alice, every := asker.User("alice"), func(*Task) bool { return true }
			titles := func(tasks []*Task) []string {
				out := []string{}
				for _, x := range tasks {
					out = append(out, x.Title)
				}
				return out
			}
			years := []string{"2026"} // this year always, another where its view has a task
			if len(c.want["2025"]) > 0 {
				years = append(years, "2025")
			}
			if got, _ := f.ClosedYears(alice, every); !slices.Equal(got, years) {
				t.Errorf("ClosedYears %q, want %q", got, years)
			}
			for year, want := range c.want {
				if got := titles(tasksRead(f.ClosedInYear(alice, year))); !slices.Equal(got, want) {
					t.Errorf("%s: ClosedInYear %q, want %q", year, got, want)
				}
				if page, total, _ := f.ClosedPage(alice, year, every, 5, taskmodel.TaskRef{}); !slices.Equal(titles(page), want) || total != len(want) {
					t.Errorf("%s: ClosedPage %q of %d, want %q", year, titles(page), total, want)
				}
				if n, _ := f.CountClosedInYear(alice, year, every); n != len(want) {
					t.Errorf("%s: CountClosedInYear %d, want %d", year, n, len(want))
				}
				old := func(x *Task) bool { return x.Title == "old" }
				if n, _ := f.CountClosedInYear(alice, year, old); n != 0 {
					t.Errorf("%s: a filter that takes the older copy alone counts it", year)
				} else if page, total, _ := f.ClosedPage(alice, year, old, 5, taskmodel.TaskRef{}); len(page)+total != 0 {
					t.Errorf("%s: a filter that takes the older copy alone shows it", year)
				}
			}
			if got := tasksRead(f.All(alice)); len(got) != c.all {
				t.Errorf("All: %q, want %d", titles(got), c.all)
			}
		})
	}
}
