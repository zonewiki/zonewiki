// Usage in the browser (docs/spec/users.md, Usage): the routes counted as
// they are answered (usageGate: a page shown, a search asked), who may see
// the counts (seesUsage), and the page /usage that shows them, from the
// counts usage.go keeps.
package main

import (
	"html/template"
	"net/http"
	"slices"
	"strings"
)

// usagePatterns: the routes counted as they are answered, by the mux's
// pattern: a page shown, a search asked.
var usagePatterns = map[string]func(d *usageDay, r *http.Request){
	"GET /page/{slug...}": func(d *usageDay, r *http.Request) { d.PageViews++ },
	"GET /search":         usageSearch,
	"GET /api/search":     usageSearch,
}

func usageSearch(d *usageDay, r *http.Request) {
	if strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		d.Searches++
	}
}

// statusWriter notes the status a route answers with.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(status int) {
	if s.status == 0 {
		s.status = status
	}
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// usageGate counts the routes of usagePatterns that answered with a page
// or a result (200), before next.
func (wk *Wiki) usageGate(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := mux.Handler(r)
		count := usagePatterns[pattern]
		if count == nil {
			next.ServeHTTP(w, r)
			return
		}
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if sw.status == http.StatusOK {
			wk.countUsage(func(d *usageDay) { count(d, r) })
		}
	})
}

// seesUsage: who asks may see the wiki's usage: an admin, and in a wiki
// without users whoever is let in (signed in with its one password, or
// anyone where it has no login); never a visitor.
func (wk *Wiki) seesUsage(rq *Req) bool {
	if rq == nil || rq.r == nil {
		return false
	}
	s := wk.settings()
	if s.Users == nil {
		return rq.user.Name != visitor && (!s.authOn() || wk.isSignedIn(rq.r))
	}
	return s.isAdmin(rq.user.Name)
}

func (wk *Wiki) usageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /usage", wk.usagePage)
}

// usageView: the page (usage.html).
type usageView struct {
	view
	BreadcrumbHTML template.HTML
	Spans          []string   // the columns: the last 7 days, 30 days, all that is kept
	Rows           []usageRow // a count each
	Days           []usageDayRow
	Users          []usageUser // with users: each one's last active day
	Kept           int         // usageDays
	Weeks          int
}

// usageRow: one count over each span; People (who was active) has no sums:
// its numbers are of users, from their last days.
type usageRow struct {
	Label, Hint string
	Counts      []int
}

// usageDayRow: a day that counted something, the newest first.
type usageDayRow struct {
	Day string
	usageDay
}

// usageUser: a user and the day they were last active ("": not within
// usageDays).
type usageUser struct{ Name, Last string }

// usagePage: /usage, for whoever seesUsage; anyone else gets a 404, as for
// a page that isn't there.
func (wk *Wiki) usagePage(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	if !wk.seesUsage(rq) {
		http.NotFound(w, r)
		return
	}
	spans := []int{7, 30, usageDays}
	v := &usageView{Spans: []string{"Last 7 days", "Last 30 days", "Last 8 weeks"}, Kept: usageDays, Weeks: usageDays / 7,
		BreadcrumbHTML: wk.breadcrumb(rq, wk.settingsCrumb(rq, "Usage"), "", false, "", "")}
	sums := make([]usageDay, len(spans))
	people := make([]int, len(spans))
	s := wk.settings()

	wk.usageStats.Lock()
	wk.loadUsage()
	today := wk.now()
	for i, n := range spans {
		first := today.AddDate(0, 0, -(n - 1)).Format(usageDateFormat)
		for day, d := range wk.usageStats.days {
			if day >= first {
				sums[i].add(d)
			}
		}
		for user, day := range wk.usageStats.seen {
			if day >= first && ((s.Users == nil && user == "") || (s.Users != nil && s.Users[user] != nil)) {
				people[i]++
			}
		}
	}
	first := wk.usageFirstDay()
	for day, d := range wk.usageStats.days {
		if day >= first && *d != (usageDay{}) {
			v.Days = append(v.Days, usageDayRow{day, *d})
		}
	}
	if s.Users != nil {
		for name := range s.Users {
			last := wk.usageStats.seen[name]
			if last < first {
				last = ""
			}
			v.Users = append(v.Users, usageUser{name, last})
		}
	}
	wk.usageStats.Unlock()

	slices.SortFunc(v.Days, func(a, b usageDayRow) int { return strings.Compare(b.Day, a.Day) })
	slices.SortFunc(v.Users, func(a, b usageUser) int {
		if a.Last != b.Last {
			return strings.Compare(b.Last, a.Last) // the latest first, never last
		}
		return strings.Compare(a.Name, b.Name)
	})
	row := func(label, hint string, of func(d *usageDay) int) {
		counts := make([]int, len(spans))
		for i := range spans {
			counts[i] = of(&sums[i])
		}
		v.Rows = append(v.Rows, usageRow{label, hint, counts})
	}
	v.Rows = append(v.Rows, usageRow{"People active", "signed in, or through their assistant", people})
	row("Sign-ins", "", func(d *usageDay) int { return d.Logins })
	row("Pages shown", "", func(d *usageDay) int { return d.PageViews })
	row("Searches", "in the browser; the search dialog asks as you type", func(d *usageDay) int { return d.Searches })
	row("Changes to pages", "by people", func(d *usageDay) int { return d.PageEdits })
	row("Changes to tasks", "by people", func(d *usageDay) int { return d.TaskEdits })
	row("Changes by assistants", "pages and tasks", func(d *usageDay) int { return d.AssistantEdits })
	row("Calls by assistants", "every tool an assistant used, reading included", func(d *usageDay) int { return d.MCPCalls })
	wk.page(w, rq, http.StatusOK, "usage.html", "Usage", shell{noActions: false, settings: "usage"}, v)
}
