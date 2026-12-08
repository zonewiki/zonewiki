package wiki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/history"
)

// countingWiki: a fresh wiki that counts, as a serving Zonewiki does, with
// the counts of whatever test ran before forgotten.
func countingWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	wk.UsageStats.Lock()
	wk.UsageStats.On = true
	wk.UsageStats.Unlock()
	return wk
}

func readCounts(t *testing.T, wk *Wiki) usageCounts {
	t.Helper()
	var c usageCounts
	b, err := os.ReadFile(filepath.Join(wk.UsageDir(), "counts.json"))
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
	wk := countingWiki(t)
	wk.UsageStats.Lock()
	wk.UsageStats.On = false
	wk.UsageStats.Unlock()
	wk.CountUsage(func(d *UsageDay) { d.Logins++ })
	wk.UsageActive("")
	wk.UsageCommit("Update index", []string{"index.md"})
	wk.FlushUsage()
	if _, err := os.Stat(wk.UsageDir()); !os.IsNotExist(err) {
		t.Fatalf("a command's work was counted: %v", err)
	}
}

func TestUsageCommitsByKind(t *testing.T) {
	t.Parallel()
	wk := countingWiki(t)
	wk.UsageCommit("Update index", []string{"index.md"})
	wk.UsageCommit("Add a file", []string{"_assets/a.png", "notes/a.md"})
	wk.UsageCommit("Update task", []string{"_tasks/tasks.json"})
	wk.UsageCommit("Update task", []string{"spaces/~/ana/_tasks/tasks.json", "spaces/dev/_tasks/lists/x/tasks.json"})
	wk.UsageCommit("Rename a page", []string{"a.md", "_tasks/tasks.json"}) // a rename re-points tasks: a page's change
	wk.UsageCommit("Update index (MCP)"+history.CommitTrailers("Claude", ""), []string{"index.md"})
	wk.UsageCommit("Update task (MCP)"+history.CommitTrailers("", ""), []string{"_tasks/tasks.json"})
	// A message is one line unless an assistant's: a page named like the trailer is no assistant.
	wk.UsageCommit("Update Assistant: notes", []string{"assistant-notes.md"})
	wk.FlushUsage()
	got := *readCounts(t, wk).Days[wk.Now().Format(UsageDateFormat)]
	if want := (UsageDay{PageEdits: 4, TaskEdits: 2, AssistantEdits: 2}); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestUsageKeepsEightWeeksAndAUsersLastDay(t *testing.T) {
	t.Parallel()
	wk := countingWiki(t)
	at := clock(t, wk, time.Date(2026, 3, 1, 23, 50, 0, 0, time.Local))
	wk.UsageActive("")
	wk.UsageActive("") // the same person, the same day
	wk.CountUsage(func(d *UsageDay) { d.PageViews += 3 })
	wk.FlushUsage()
	c := readCounts(t, wk)
	if d := c.Days["2026-03-01"]; d == nil || d.Users != 1 || d.PageViews != 3 || c.LastActive["2026-03-01"] != 1 {
		t.Fatalf("the first day: %+v, %v", d, c.LastActive)
	}

	// The next day is a day of its own, and the person's last.
	*at = at.Add(20 * time.Minute)
	wk.UsageActive("")
	wk.FlushUsage()
	c = readCounts(t, wk)
	if len(c.Days) != 2 || c.Days["2026-03-02"].Users != 1 || len(c.LastActive) != 1 || c.LastActive["2026-03-02"] != 1 {
		t.Fatalf("the second day: %+v, %v", c.Days, c.LastActive)
	}

	// The last day kept is UsageDays-1 days back; a restart reads the files.
	*at = time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local).AddDate(0, 0, UsageDays-1)
	wk.UsageStats.Lock()
	wk.UsageStats.Days, wk.UsageStats.Seen = nil, nil
	wk.UsageStats.Unlock()
	wk.CountUsage(func(d *UsageDay) { d.Searches++ })
	wk.FlushUsage()
	if c = readCounts(t, wk); len(c.Days) != 3 || c.Days["2026-03-01"] == nil || c.Days["2026-03-01"].PageViews != 3 {
		t.Fatalf("after a restart, on the last day the first is kept: %+v", c.Days)
	}
	*at = at.AddDate(0, 0, 2)
	wk.CountUsage(func(d *UsageDay) { d.Searches++ })
	wk.FlushUsage()
	c = readCounts(t, wk)
	if len(c.Days) != 2 || c.Days["2026-03-01"] != nil || c.Days["2026-03-02"] != nil || len(c.LastActive) != 0 {
		t.Fatalf("two days later both are gone, and the person's last day with them: %+v, %v", c.Days, c.LastActive)
	}
	var seen map[string]string
	b, _ := os.ReadFile(filepath.Join(wk.UsageDir(), "users.json"))
	if err := json.Unmarshal(b, &seen); err != nil || len(seen) != 0 {
		t.Fatalf("users.json: %s, %v", b, err)
	}
}

func TestUsageIsWrittenAtMostOnceAMinute(t *testing.T) {
	t.Parallel()
	wk := countingWiki(t)
	at := clock(t, wk, time.Date(2026, 3, 1, 12, 0, 0, 0, time.Local))
	wk.CountUsage(func(d *UsageDay) { d.PageViews++ })
	wk.FlushUsageSoon() // the first: written
	wk.CountUsage(func(d *UsageDay) { d.PageViews++ })
	*at = at.Add(usageFlushEvery - time.Second)
	wk.FlushUsageSoon()
	if n := readCounts(t, wk).Days["2026-03-01"].PageViews; n != 1 {
		t.Fatalf("written again within the minute: %d", n)
	}
	*at = at.Add(time.Second)
	wk.FlushUsageSoon()
	if n := readCounts(t, wk).Days["2026-03-01"].PageViews; n != 2 {
		t.Fatalf("not written after a minute: %d", n)
	}
	// users.json holds names: the owner's alone.
	if fi, err := os.Stat(filepath.Join(wk.UsageDir(), "users.json")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("users.json: %v, %v", fi, err)
	}
}
