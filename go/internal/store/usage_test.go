package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
)

// countingStore: a fresh wiki that counts, as a serving Zonewiki does, with
// the counts of whatever test ran before forgotten.
func countingStore(t *testing.T) *Store {
	t.Helper()
	st := startedStore(t, nil)
	st.UsageStats.Lock()
	st.UsageStats.on = true
	st.UsageStats.Unlock()
	return st
}

func readCounts(t *testing.T, st *Store) usageCounts {
	t.Helper()
	var c usageCounts
	b, err := os.ReadFile(filepath.Join(st.usageDir(), "counts.json"))
	if err == nil {
		err = json.Unmarshal(b, &c)
	}
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestUsageCountsNothingUnlessServing(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	st.UsageStats.Lock()
	st.UsageStats.on = false
	st.UsageStats.Unlock()
	st.CountUsage(func(d *UsageDay) { d.Logins++ })
	st.UsageActive("")
	st.usageCommit("Update index", []string{"main/index.md"})
	st.FlushUsage()
	if _, err := os.Stat(st.usageDir()); !os.IsNotExist(err) {
		t.Fatalf("a command's work was counted: %v", err)
	}
}

func TestUsageCommitsByKind(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	st.usageCommit("Update index", []string{"main/index.md"})
	st.usageCommit("Add a file", []string{layouttest.Uploads(layouttest.Main, "a.png"), "main/notes/a.md"})
	st.usageCommit("Update task", []string{layouttest.TasksFile(layouttest.Main)})
	st.usageCommit("Update task", []string{layouttest.TasksFile(layouttest.Own("ana")), layouttest.TasksFile(layouttest.Space("dev"), "x")})
	st.usageCommit("Rename a page", []string{"main/a.md", layouttest.TasksFile(layouttest.Main)}) // a rename re-points tasks: a page's change
	st.usageCommit(commitwords.Subject("Update index (MCP)"+history.CommitTrailers("Claude", "")), []string{"main/index.md"})
	st.usageCommit(commitwords.Subject("Update task (MCP)"+history.CommitTrailers("", "")), []string{layouttest.TasksFile(layouttest.Main)})
	// A message is one line unless an assistant's: a page named like the trailer is no assistant.
	st.usageCommit("Update Assistant: notes", []string{"main/assistant-notes.md"})
	st.FlushUsage()
	got := *readCounts(t, st).Days[st.Now().Format(UsageDateFormat)]
	if want := (UsageDay{PageEdits: 4, TaskEdits: 2, AssistantEdits: 2}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestUsageKeepsEightWeeksAndAUsersLastDay(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	st.Settings().Users = map[string]*User{"alice": {Name: "alice"}}
	at := clock(t, st, time.Date(2026, 3, 1, 23, 50, 0, 0, time.Local))
	st.UsageActive("alice")
	st.UsageActive("alice") // the same person, the same day
	st.CountUsage(func(d *UsageDay) { d.PageViews += 3 })
	st.FlushUsage()
	c := readCounts(t, st)
	if d := c.Days["2026-03-01"]; d == nil || d.Users != 1 || d.PageViews != 3 || c.LastActive["2026-03-01"] != 1 {
		t.Fatalf("the first day: %+v, %v", d, c.LastActive)
	}

	// The next day is a day of its own, and the person's last.
	*at = at.Add(20 * time.Minute)
	st.UsageActive("alice")
	st.FlushUsage()
	c = readCounts(t, st)
	if len(c.Days) != 2 || c.Days["2026-03-02"].Users != 1 || len(c.LastActive) != 1 || c.LastActive["2026-03-02"] != 1 {
		t.Fatalf("the second day: %+v, %v", c.Days, c.LastActive)
	}

	// The last day kept is UsageDays-1 days back; a restart reads the files.
	*at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local).AddDate(0, 0, UsageDays-1)
	st.UsageStats.Lock()
	st.UsageStats.Days, st.UsageStats.Seen = nil, nil
	st.UsageStats.Unlock()
	st.CountUsage(func(d *UsageDay) { d.Searches++ })
	st.FlushUsage()
	if c = readCounts(t, st); len(c.Days) != 3 || c.Days["2026-03-01"] == nil || c.Days["2026-03-01"].PageViews != 3 {
		t.Fatalf("after a restart, on the last day the first is kept: %+v", c.Days)
	}
	*at = at.AddDate(0, 0, 2)
	st.CountUsage(func(d *UsageDay) { d.Searches++ })
	st.FlushUsage()
	c = readCounts(t, st)
	if len(c.Days) != 2 || c.Days["2026-03-01"] != nil || c.Days["2026-03-02"] != nil || len(c.LastActive) != 0 {
		t.Fatalf("two days later both are gone, and the person's last day with them: %+v, %v", c.Days, c.LastActive)
	}
	var seen map[string]string
	b, _ := os.ReadFile(filepath.Join(st.usageDir(), "users.json"))
	if err := json.Unmarshal(b, &seen); err != nil || len(seen) != 0 {
		t.Fatalf("users.json: %s, %v", b, err)
	}
}

// No name is no user's: its last day (a wiki's before its naming) goes at
// the next write, whether the wiki has users or not yet.
func TestUsageKeepsNoLastDayOfNoName(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	clock(t, st, time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local))
	st.UsageActive("")
	st.FlushUsage()
	if c := readCounts(t, st); len(c.LastActive) != 0 {
		t.Fatalf("no name's last day kept: %v", c.LastActive)
	}
}

func TestUsageIsWrittenAtMostOnceAMinute(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	at := clock(t, st, time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local))
	st.CountUsage(func(d *UsageDay) { d.PageViews++ })
	st.FlushUsageSoon() // the first: written
	st.CountUsage(func(d *UsageDay) { d.PageViews++ })
	*at = at.Add(usageFlushEvery - time.Second)
	st.FlushUsageSoon()
	if n := readCounts(t, st).Days["2026-03-01"].PageViews; n != 1 {
		t.Fatalf("written again within the minute: %d", n)
	}
	*at = at.Add(time.Second)
	st.FlushUsageSoon()
	if n := readCounts(t, st).Days["2026-03-01"].PageViews; n != 2 {
		t.Fatalf("not written after a minute: %d", n)
	}
	// users.json holds names: the owner's alone.
	if fi, err := os.Stat(filepath.Join(st.usageDir(), "users.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("users.json: %v, %v", fi, err)
	}
}

// A write in a wiki without git is counted as one all the same, by its
// paths (Land, which commits nothing there).
func TestUsageCountsALandingWithoutGit(t *testing.T) {
	t.Parallel()
	st := countingStore(t)
	if _, err := st.Land(Landing{Message: "Update index", Paths: []string{filepath.Join(st.Cfg.Data, "main/index.md")}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Land(Landing{Message: "Update task", Paths: []string{filepath.Join(st.Cfg.Data, filepath.FromSlash(layouttest.TasksFile(layouttest.Main)))}}); err != nil {
		t.Fatal(err)
	}
	st.FlushUsage()
	got := *readCounts(t, st).Days[st.Now().Format(UsageDateFormat)]
	if want := (UsageDay{PageEdits: 1, TaskEdits: 1}); st.Cfg.Caps.History || got != want {
		t.Fatalf("git %v; got %+v, want %+v", st.Cfg.Caps.History, got, want)
	}
}

// A store counts nothing till StartUsage, and from then on each count.
func TestUsageCountsFromStartUsageOn(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	clock(t, st, time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC))
	logins := func() int {
		st.UsageStats.Lock()
		defer st.UsageStats.Unlock()
		if d := st.UsageStats.Days["2026-03-04"]; d != nil {
			return d.Logins
		}
		return 0
	}
	st.CountUsage(func(d *UsageDay) { d.Logins++ })
	if n := logins(); n != 0 {
		t.Fatalf("counted before StartUsage: %d", n)
	}
	st.StartUsage()
	st.CountUsage(func(d *UsageDay) { d.Logins++ })
	st.CountUsage(func(d *UsageDay) { d.Logins++ })
	if n := logins(); n != 2 {
		t.Errorf("after StartUsage: %d logins, want 2", n)
	}
}

// Add sums every count of a day into another, each field its own.
func TestUsageDayAddSumsEveryCount(t *testing.T) {
	t.Parallel()
	d := UsageDay{Logins: 1, Users: 2, PageViews: 3, Searches: 4, PageEdits: 5, TaskEdits: 6, AssistantEdits: 7, MCPCalls: 8}
	d.Add(&UsageDay{Logins: 10, Users: 20, PageViews: 30, Searches: 40, PageEdits: 50, TaskEdits: 60, AssistantEdits: 70, MCPCalls: 80})
	want := UsageDay{Logins: 11, Users: 22, PageViews: 33, Searches: 44, PageEdits: 55, TaskEdits: 66, AssistantEdits: 77, MCPCalls: 88}
	if d != want {
		t.Errorf("%+v, want %+v", d, want)
	}
	d.Add(&UsageDay{})
	if d != want {
		t.Errorf("adding nothing: %+v", d)
	}
}
