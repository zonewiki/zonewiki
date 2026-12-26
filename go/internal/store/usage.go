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

package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

const (
	// UsageDays: how many days of counts are kept, today included, and for
	// how long a user's last day.
	// Open to the doors as a constant, which says nothing of a wiki.
	//
	//zone:door
	UsageDays = 56
	// usageFlushEvery: counts go to their files at the end of a request,
	// when the last write is this long ago, and at an idle exit. A Zonewiki
	// that is killed loses the counts of under a minute's use.
	usageFlushEvery = time.Minute
	// UsageDateFormat: a day as the counts' file keys it.
	// Open to the doors as a constant, which says nothing of a wiki.
	//
	//zone:door
	UsageDateFormat = "2006-01-02"
)

// UsageDay: one day's counts.
// Open to the doors as a type they are handed or fill.
//
//zone:door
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

// usageDir: the folder of the usage counts, in the state folder.
func (st *Store) usageDir() string { return st.StatePath("usage") }

// StartUsage: the server counts from here on.
// Open to main for the server's start, to web for its tests alone, which
// count as a serving process does.
//
//zone:door main web
func (st *Store) StartUsage() {
	st.UsageStats.Lock()
	defer st.UsageStats.Unlock()
	st.UsageStats.on = true
}

// LoadUsage reads the files once per data folder; the caller holds the
// lock. A file that can't be read starts empty: counts are no reason to
// refuse anyone.
// Open as the usage: counts, no page.
//
//zone:door web
func (st *Store) LoadUsage() {
	dir := st.usageDir()
	if st.UsageStats.Days != nil && st.UsageStats.dir == dir {
		return
	}
	st.UsageStats.dir, st.UsageStats.Days, st.UsageStats.Seen = dir, map[string]*UsageDay{}, map[string]string{}
	var counts usageCounts
	if readUsageFile(filepath.Join(dir, "counts.json"), &counts) {
		for day, d := range counts.Days {
			if d != nil {
				st.UsageStats.Days[day] = d
			}
		}
	}
	readUsageFile(filepath.Join(dir, "users.json"), &st.UsageStats.Seen)
	if st.UsageStats.Seen == nil {
		st.UsageStats.Seen = map[string]string{}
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
// Open as the usage: counts, no page.
//
//zone:door web mcp
func (st *Store) CountUsage(count func(d *UsageDay)) {
	st.UsageStats.Lock()
	defer st.UsageStats.Unlock()
	if !st.UsageStats.on {
		return
	}
	st.LoadUsage()
	count(st.usageToday())
	st.UsageStats.dirty = true
}

// usageToday: today's counts; the caller holds the lock.
func (st *Store) usageToday() *UsageDay {
	today := st.Now().Format(UsageDateFormat)
	d := st.UsageStats.Days[today]
	if d == nil {
		d = &UsageDay{}
		st.UsageStats.Days[today] = d
	}
	return d
}

// UsageActive: user asked for something today (signed in, or through their
// assistant): the day's people go up by one the first time, and the day is
// the user's last. A visitor is nobody.
// Open as the usage: counts, no page.
//
//zone:door web mcp
func (st *Store) UsageActive(user string) {
	if user == Visitor {
		return
	}
	st.UsageStats.Lock()
	defer st.UsageStats.Unlock()
	if !st.UsageStats.on {
		return
	}
	st.LoadUsage()
	today := st.Now().Format(UsageDateFormat)
	if st.UsageStats.Seen[user] == today {
		return
	}
	st.UsageStats.Seen[user] = today
	st.usageToday().Users++
	st.UsageStats.dirty = true
}

// usageCommit counts a commit made while serving: an assistant's by its
// trailer (CommitTrailers), anyone else's as a change to tasks when all it
// changed is task files, else to pages. Zonewiki's own commits at start come
// before StartUsage.
func (st *Store) usageCommit(message commitwords.Subject, changed []string) {
	st.CountUsage(func(d *UsageDay) {
		switch {
		case history.AssistantWrote(string(message)):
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
// Open as the usage: counts, no page.
//
//zone:door web
func (st *Store) FlushUsageSoon() {
	st.UsageStats.Lock()
	due := st.UsageStats.on && st.UsageStats.dirty && st.Now().Sub(st.UsageStats.flushed) >= usageFlushEvery
	st.UsageStats.Unlock()
	if due {
		st.FlushUsage()
	}
}

// FlushUsage writes both files, without the days and the users past
// UsageDays and the users the wiki no longer has. A failure is logged once,
// and the counts stay in memory for the next try.
// Open as the usage: counts, no page.
//
//zone:door web
func (st *Store) FlushUsage() {
	st.UsageStats.Lock()
	defer st.UsageStats.Unlock()
	if !st.UsageStats.on || !st.UsageStats.dirty {
		return
	}
	st.UsageStats.flushed = st.Now()
	st.pruneUsage()
	counts := usageCounts{Days: st.UsageStats.Days, LastActive: map[string]int{}, Written: st.Now().UTC().Format(time.RFC3339)}
	for _, day := range st.UsageStats.Seen {
		counts.LastActive[day]++
	}
	err := os.MkdirAll(st.UsageStats.dir, 0o777)
	if err == nil {
		b, _ := json.MarshalIndent(counts, "", "  ")
		err = atomicfile.Write(filepath.Join(st.UsageStats.dir, "counts.json"), string(b)+"\n")
	}
	if err == nil {
		b, _ := json.MarshalIndent(st.UsageStats.Seen, "", "  ")
		err = atomicfile.WriteOwnerOnly(filepath.Join(st.UsageStats.dir, "users.json"), string(b)+"\n")
	}
	if err != nil {
		if !st.UsageStats.failed {
			oplog.Logf("the usage counts could not be written (they stay in memory): %v", err)
		}
		st.UsageStats.failed = true
		return
	}
	st.UsageStats.dirty, st.UsageStats.failed = false, false
}

// pruneUsage drops the days before the first of the UsageDays kept, the
// users last active before it, and those who are no users now (no name
// among them: a wiki's day before its naming); the caller holds the lock.
func (st *Store) pruneUsage() {
	first := st.UsageFirstDay()
	for day := range st.UsageStats.Days {
		if day < first {
			delete(st.UsageStats.Days, day)
		}
	}
	s := st.Current.Load()
	for user, day := range st.UsageStats.Seen {
		if day < first || s.Users[user] == nil {
			delete(st.UsageStats.Seen, user)
		}
	}
}

// UsageFirstDay: the oldest day kept.
// Open as the usage: counts, no page.
//
//zone:door web
func (st *Store) UsageFirstDay() string {
	return st.Now().AddDate(0, 0, -(UsageDays - 1)).Format(UsageDateFormat)
}
