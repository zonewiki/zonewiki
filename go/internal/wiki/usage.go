// Usage (docs/spec/users.md, Usage): how much the wiki is used, as counts a
// day: sign-ins, people active, page views, searches, changes to pages and
// tasks, what assistants wrote and asked. Numbers only: no page, no task, no
// query, and no name beside a count. The one thing kept by name is the day
// each user was last active, in a file of its own.
//
// The counts are for the wiki's admins (/usage) and, in
// .zone/usage/counts.json, for whoever runs the host; .zone/usage/users.json
// (the last day by name) is read by Zonewiki alone. Both are state, out of
// git like all of .zone/, and hold UsageDays days: what is older is dropped
// at each write. The page and the counting of routes as they are answered
// are usageweb.go's.

package wiki

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

const (
	// UsageDays: how many days of counts are kept, today included, and for
	// how long a user's last day.
	UsageDays = 56
	// usageFlushEvery: counts go to their files at the end of a request,
	// when the last write is this long ago, and at an idle exit. A Zonewiki
	// that is killed loses the counts of under a minute's use.
	usageFlushEvery = time.Minute
	// UsageDateFormat: a day as the counts' file keys it.
	UsageDateFormat = "2006-01-02"
)

// UsageDay: one day's counts.
type UsageDay struct {
	Logins         int `json:"logins,omitempty"`          // sessions begun: a sign-in, a welcome link
	Users          int `json:"users,omitempty"`           // people active: a signed-in request, or one of their assistant's
	PageViews      int `json:"page_views,omitempty"`      // pages shown
	Searches       int `json:"searches,omitempty"`        // search requests of the browser (the dialog asks as one types)
	PageEdits      int `json:"page_edits,omitempty"`      // commits by people that changed pages or files
	TaskEdits      int `json:"task_edits,omitempty"`      // commits by people that changed tasks
	AssistantEdits int `json:"assistant_edits,omitempty"` // commits by assistants, pages and tasks
	MCPCalls       int `json:"mcp_calls,omitempty"`       // tools assistants called, reads included
}

// Add adds o's counts to d's, for a sum over days.
func (d *UsageDay) Add(o *UsageDay) {
	d.Logins += o.Logins
	d.Users += o.Users
	d.PageViews += o.PageViews
	d.Searches += o.Searches
	d.PageEdits += o.PageEdits
	d.TaskEdits += o.TaskEdits
	d.AssistantEdits += o.AssistantEdits
	d.MCPCalls += o.MCPCalls
}

// usageCounts: .zone/usage/counts.json. LastActive says for each day how
// many users were last active on it (within UsageDays), so that "active in
// the last N days" can be worked out at any later time, without a name.
type usageCounts struct {
	Days       map[string]*UsageDay `json:"days"`
	LastActive map[string]int       `json:"last_active"`
	Written    string               `json:"written"` // when, RFC 3339
}

func (wk *Wiki) usageDir() string { return wk.StatePath("usage") }

// StartUsage: the server counts from here on.
func (wk *Wiki) StartUsage() {
	wk.UsageStats.Lock()
	defer wk.UsageStats.Unlock()
	wk.UsageStats.on = true
}

// LoadUsage reads the files once per data folder; the caller holds the
// lock. A file that can't be read starts empty: counts are no reason to
// refuse anyone.
func (wk *Wiki) LoadUsage() {
	dir := wk.usageDir()
	if wk.UsageStats.Days != nil && wk.UsageStats.dir == dir {
		return
	}
	wk.UsageStats.dir, wk.UsageStats.Days, wk.UsageStats.Seen = dir, map[string]*UsageDay{}, map[string]string{}
	var counts usageCounts
	if readUsageFile(filepath.Join(dir, "counts.json"), &counts) {
		for day, d := range counts.Days {
			if d != nil {
				wk.UsageStats.Days[day] = d
			}
		}
	}
	readUsageFile(filepath.Join(dir, "users.json"), &wk.UsageStats.Seen)
	if wk.UsageStats.Seen == nil {
		wk.UsageStats.Seen = map[string]string{}
	}
}

func readUsageFile(path string, into any) bool {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false
	}
	if err == nil {
		err = json.Unmarshal(b, into)
	}
	if err != nil {
		oplog.Logf("%s/usage/%s: %v; counting from nothing", people.StateDirName, filepath.Base(path), err)
		return false
	}
	return true
}

// CountUsage adds to today's counts, where this process serves the wiki.
func (wk *Wiki) CountUsage(count func(d *UsageDay)) {
	wk.UsageStats.Lock()
	defer wk.UsageStats.Unlock()
	if !wk.UsageStats.on {
		return
	}
	wk.LoadUsage()
	count(wk.usageToday())
	wk.UsageStats.dirty = true
}

// usageToday: today's counts; the caller holds the lock.
func (wk *Wiki) usageToday() *UsageDay {
	today := wk.Now().Format(UsageDateFormat)
	d := wk.UsageStats.Days[today]
	if d == nil {
		d = &UsageDay{}
		wk.UsageStats.Days[today] = d
	}
	return d
}

// UsageActive: user asked for something today (signed in, or through their
// assistant): the day's people go up by one the first time, and the day is
// the user's last. A visitor is nobody.
func (wk *Wiki) UsageActive(user string) {
	if user == Visitor {
		return
	}
	wk.UsageStats.Lock()
	defer wk.UsageStats.Unlock()
	if !wk.UsageStats.on {
		return
	}
	wk.LoadUsage()
	today := wk.Now().Format(UsageDateFormat)
	if wk.UsageStats.Seen[user] == today {
		return
	}
	wk.UsageStats.Seen[user] = today
	wk.usageToday().Users++
	wk.UsageStats.dirty = true
}

// usageCommit counts a commit made while serving: an assistant's by its
// trailer (CommitTrailers), anyone else's as a change to tasks when all it
// changed is task files, else to pages. Zonewiki's own commits at start come
// before StartUsage.
func (wk *Wiki) usageCommit(message string, changed []string) {
	wk.CountUsage(func(d *UsageDay) {
		switch {
		case strings.Contains(message, "\n"+history.ViaTrailerKey+": "):
			d.AssistantEdits++
		case !slices.ContainsFunc(changed, func(rel string) bool { return !tasksyntax.IsTaskFile(rel) }):
			d.TaskEdits++
		default:
			d.PageEdits++
		}
	})
}

// FlushUsageSoon writes the counts when they changed and the last write is
// usageFlushEvery ago: at the end of a request, so nothing runs for it
// while nobody asks.
func (wk *Wiki) FlushUsageSoon() {
	wk.UsageStats.Lock()
	due := wk.UsageStats.on && wk.UsageStats.dirty && wk.Now().Sub(wk.UsageStats.flushed) >= usageFlushEvery
	wk.UsageStats.Unlock()
	if due {
		wk.FlushUsage()
	}
}

// FlushUsage writes both files, without the days and the users past
// UsageDays and the users the wiki no longer has. A failure is logged once,
// and the counts stay in memory for the next try.
func (wk *Wiki) FlushUsage() {
	wk.UsageStats.Lock()
	defer wk.UsageStats.Unlock()
	if !wk.UsageStats.on || !wk.UsageStats.dirty {
		return
	}
	wk.UsageStats.flushed = wk.Now()
	wk.pruneUsage()
	counts := usageCounts{Days: wk.UsageStats.Days, LastActive: map[string]int{}, Written: wk.Now().UTC().Format(time.RFC3339)}
	for _, day := range wk.UsageStats.Seen {
		counts.LastActive[day]++
	}
	err := os.MkdirAll(wk.UsageStats.dir, 0o777)
	if err == nil {
		b, _ := json.MarshalIndent(counts, "", "  ")
		err = atomicfile.Write(filepath.Join(wk.UsageStats.dir, "counts.json"), string(b)+"\n")
	}
	if err == nil {
		b, _ := json.MarshalIndent(wk.UsageStats.Seen, "", "  ")
		err = atomicfile.WriteOwnerOnly(filepath.Join(wk.UsageStats.dir, "users.json"), string(b)+"\n")
	}
	if err != nil {
		if !wk.UsageStats.failed {
			oplog.Logf("the usage counts could not be written (they stay in memory): %v", err)
		}
		wk.UsageStats.failed = true
		return
	}
	wk.UsageStats.dirty, wk.UsageStats.failed = false, false
}

// pruneUsage drops the days before the first of the UsageDays kept, the
// users last active before it, and those who are no users now; the caller
// holds the lock.
func (wk *Wiki) pruneUsage() {
	first := wk.UsageFirstDay()
	for day := range wk.UsageStats.Days {
		if day < first {
			delete(wk.UsageStats.Days, day)
		}
	}
	s := wk.Current.Load()
	for user, day := range wk.UsageStats.Seen {
		if day < first || (s.Users == nil) != (user == "") || (s.Users != nil && s.Users[user] == nil) {
			delete(wk.UsageStats.Seen, user)
		}
	}
}

// UsageFirstDay: the oldest day kept.
func (wk *Wiki) UsageFirstDay() string {
	return wk.Now().AddDate(0, 0, -(UsageDays - 1)).Format(UsageDateFormat)
}
