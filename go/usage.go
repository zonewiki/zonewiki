// Usage (docs/spec/users.md, Usage): how much the wiki is used, as counts a
// day: sign-ins, people active, page views, searches, changes to pages and
// tasks, what assistants wrote and asked. Numbers only: no page, no task, no
// query, and no name beside a count. The one thing kept by name is the day
// each user was last active, in a file of its own.
//
// The counts are for the wiki's admins (/usage) and, in
// .zone/usage/counts.json, for whoever runs the host; .zone/usage/users.json
// (the last day by name) is read by Zonewiki alone. Both are state, out of
// git like all of .zone/, and hold usageDays days: what is older is dropped
// at each write. The page and the counting of routes as they are answered
// are usageweb.go's.
package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
)

const (
	// usageDays: how many days of counts are kept, today included, and for
	// how long a user's last day.
	usageDays = 56
	// usageFlushEvery: counts go to their files at the end of a request,
	// when the last write is this long ago, and at an idle exit. A Zonewiki
	// that is killed loses the counts of under a minute's use.
	usageFlushEvery = time.Minute
	usageDateFormat = "2006-01-02"
)

// usageDay: one day's counts.
type usageDay struct {
	Logins         int `json:"logins,omitempty"`          // sessions begun: a sign-in, a welcome link
	Users          int `json:"users,omitempty"`           // people active: a signed-in request, or one of their assistant's
	PageViews      int `json:"page_views,omitempty"`      // pages shown
	Searches       int `json:"searches,omitempty"`        // search requests of the browser (the dialog asks as one types)
	PageEdits      int `json:"page_edits,omitempty"`      // commits by people that changed pages or files
	TaskEdits      int `json:"task_edits,omitempty"`      // commits by people that changed tasks
	AssistantEdits int `json:"assistant_edits,omitempty"` // commits by assistants, pages and tasks
	MCPCalls       int `json:"mcp_calls,omitempty"`       // tools assistants called, reads included
}

func (d *usageDay) add(o *usageDay) {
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
// many users were last active on it (within usageDays), so that "active in
// the last N days" can be worked out at any later time, without a name.
type usageCounts struct {
	Days       map[string]*usageDay `json:"days"`
	LastActive map[string]int       `json:"last_active"`
	Written    string               `json:"written"` // when, RFC 3339
}

func (wk *Wiki) usageDir() string { return wk.statePath("usage") }

// startUsage: the server counts from here on.
func (wk *Wiki) startUsage() {
	wk.usageStats.Lock()
	defer wk.usageStats.Unlock()
	wk.usageStats.on = true
}

// loadUsage reads the files once per data folder; the caller holds the
// lock. A file that can't be read starts empty: counts are no reason to
// refuse anyone.
func (wk *Wiki) loadUsage() {
	dir := wk.usageDir()
	if wk.usageStats.days != nil && wk.usageStats.dir == dir {
		return
	}
	wk.usageStats.dir, wk.usageStats.days, wk.usageStats.seen = dir, map[string]*usageDay{}, map[string]string{}
	var counts usageCounts
	if readUsageFile(filepath.Join(dir, "counts.json"), &counts) {
		for day, d := range counts.Days {
			if d != nil {
				wk.usageStats.days[day] = d
			}
		}
	}
	readUsageFile(filepath.Join(dir, "users.json"), &wk.usageStats.seen)
	if wk.usageStats.seen == nil {
		wk.usageStats.seen = map[string]string{}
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
		logf("%s/usage/%s: %v; counting from nothing", stateDirName, filepath.Base(path), err)
		return false
	}
	return true
}

// countUsage adds to today's counts, where this process serves the wiki.
func (wk *Wiki) countUsage(count func(d *usageDay)) {
	wk.usageStats.Lock()
	defer wk.usageStats.Unlock()
	if !wk.usageStats.on {
		return
	}
	wk.loadUsage()
	count(wk.usageToday())
	wk.usageStats.dirty = true
}

// usageToday: today's counts; the caller holds the lock.
func (wk *Wiki) usageToday() *usageDay {
	today := wk.now().Format(usageDateFormat)
	d := wk.usageStats.days[today]
	if d == nil {
		d = &usageDay{}
		wk.usageStats.days[today] = d
	}
	return d
}

// usageActive: user asked for something today (signed in, or through their
// assistant): the day's people go up by one the first time, and the day is
// the user's last. A visitor is nobody.
func (wk *Wiki) usageActive(user string) {
	if user == visitor {
		return
	}
	wk.usageStats.Lock()
	defer wk.usageStats.Unlock()
	if !wk.usageStats.on {
		return
	}
	wk.loadUsage()
	today := wk.now().Format(usageDateFormat)
	if wk.usageStats.seen[user] == today {
		return
	}
	wk.usageStats.seen[user] = today
	wk.usageToday().Users++
	wk.usageStats.dirty = true
}

// usageCommit counts a commit made while serving: an assistant's by its
// trailer (commitTrailers), anyone else's as a change to tasks when all it
// changed is task files, else to pages. Zonewiki's own commits at start come
// before startUsage.
func (wk *Wiki) usageCommit(message string, changed []string) {
	wk.countUsage(func(d *usageDay) {
		switch {
		case strings.Contains(message, "\n"+viaTrailerKey+": "):
			d.AssistantEdits++
		case !slices.ContainsFunc(changed, func(rel string) bool { return !isTaskFile(rel) }):
			d.TaskEdits++
		default:
			d.PageEdits++
		}
	})
}

// flushUsageSoon writes the counts when they changed and the last write is
// usageFlushEvery ago: at the end of a request, so nothing runs for it
// while nobody asks.
func (wk *Wiki) flushUsageSoon() {
	wk.usageStats.Lock()
	due := wk.usageStats.on && wk.usageStats.dirty && wk.now().Sub(wk.usageStats.flushed) >= usageFlushEvery
	wk.usageStats.Unlock()
	if due {
		wk.flushUsage()
	}
}

// flushUsage writes both files, without the days and the users past
// usageDays and the users the wiki no longer has. A failure is logged once,
// and the counts stay in memory for the next try.
func (wk *Wiki) flushUsage() {
	wk.usageStats.Lock()
	defer wk.usageStats.Unlock()
	if !wk.usageStats.on || !wk.usageStats.dirty {
		return
	}
	wk.usageStats.flushed = wk.now()
	wk.pruneUsage()
	counts := usageCounts{Days: wk.usageStats.days, LastActive: map[string]int{}, Written: wk.now().UTC().Format(time.RFC3339)}
	for _, day := range wk.usageStats.seen {
		counts.LastActive[day]++
	}
	err := os.MkdirAll(wk.usageStats.dir, 0o777)
	if err == nil {
		b, _ := json.MarshalIndent(counts, "", "  ")
		err = atomicfile.Write(filepath.Join(wk.usageStats.dir, "counts.json"), string(b)+"\n")
	}
	if err == nil {
		b, _ := json.MarshalIndent(wk.usageStats.seen, "", "  ")
		err = atomicfile.WriteOwnerOnly(filepath.Join(wk.usageStats.dir, "users.json"), string(b)+"\n")
	}
	if err != nil {
		if !wk.usageStats.failed {
			logf("the usage counts could not be written (they stay in memory): %v", err)
		}
		wk.usageStats.failed = true
		return
	}
	wk.usageStats.dirty, wk.usageStats.failed = false, false
}

// pruneUsage drops the days before the first of the usageDays kept, the
// users last active before it, and those who are no users now; the caller
// holds the lock.
func (wk *Wiki) pruneUsage() {
	first := wk.usageFirstDay()
	for day := range wk.usageStats.days {
		if day < first {
			delete(wk.usageStats.days, day)
		}
	}
	s := wk.current.Load()
	for user, day := range wk.usageStats.seen {
		if day < first || (s.Users == nil) != (user == "") || (s.Users != nil && s.Users[user] == nil) {
			delete(wk.usageStats.seen, user)
		}
	}
}

// usageFirstDay: the oldest day kept.
func (wk *Wiki) usageFirstDay() string {
	return wk.now().AddDate(0, 0, -(usageDays - 1)).Format(usageDateFormat)
}
