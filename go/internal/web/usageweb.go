// Usage in the browser (docs/spec/users.md, Usage): the routes counted as
// they are answered (usageGate: a page shown, a search asked), who may see
// the counts (seesUsage), and the page /usage that shows them, from the
// counts usage.go keeps.

package web

import (
	"html/template"
	"net/http"
	"slices"
	"strings"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// usagePatterns: the routes counted as they are answered, by the mux's
// pattern: a page shown, a search asked.
var usagePatterns = map[string]func(d *store.UsageDay, r *http.Request){
	"GET /page/{slug...}": func(d *store.UsageDay, r *http.Request) { d.PageViews++ },
	"GET /search":         usageSearch,
	"GET /api/search":     usageSearch,
}

func usageSearch(d *store.UsageDay, r *http.Request) {
	if strings.TrimSpace(r.URL.Query().Get("q")) != "" {
		d.Searches++
	}
}

// statusWriter notes the status a route answers with. It is an
// http.ResponseWriter: WriteHeader and Write note it as they pass, and
// Unwrap gives the writer it wraps (http.ResponseController).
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
func (sv *Server) usageGate(mux *http.ServeMux, next http.Handler) http.Handler {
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
			sv.wk.Store.CountUsage(func(d *store.UsageDay) { count(d, r) })
		}
	})
}

// seesUsage: who asks may see the wiki's usage: an admin alone.
func (sv *Server) seesUsage(rq *shared.Req) bool {
	if rq == nil || rq.Asked == nil {
		return false
	}
	return sv.wk.Store.Settings().IsAdmin(rq.User.Name)
}

func (sv *Server) usageRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /usage", sv.usagePage)
}

// usageView: the page (usage.html).
type usageView struct {
	view
	BreadcrumbHTML template.HTML
	Spans          []string   // the columns: the last 7 days, 30 days, all that is kept
	Rows           []usageRow // a count each
	Days           []usageDayRow
	Users          []usageUser // each user's last active day
	Kept           int         // UsageDays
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
	store.UsageDay
}

// usageUser: a user and the day they were last active ("": not within
// UsageDays).
type usageUser struct{ Name, Last string }

// usagePage: /usage, for whoever seesUsage; anyone else gets a 404, as for
// a page that isn't there.
func (sv *Server) usagePage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.seesUsage(rq) {
		http.NotFound(w, r)
		return
	}
	spans := []int{7, 30, store.UsageDays}
	v := &usageView{Spans: []string{"Last 7 days", "Last 30 days", "Last 8 weeks"}, Kept: store.UsageDays, Weeks: store.UsageDays / 7,
		BreadcrumbHTML: sv.breadcrumb(rq, sv.settingsCrumb(rq, "Usage"), "", false, "", "")}
	sums := make([]store.UsageDay, len(spans))
	people := make([]int, len(spans))
	s := sv.wk.Store.Settings()

	sv.wk.Store.UsageStats.Lock()
	sv.wk.Store.LoadUsage()
	today := sv.wk.Store.Now()
	for i, n := range spans {
		first := today.AddDate(0, 0, -(n - 1)).Format(store.UsageDateFormat)
		for day, d := range sv.wk.Store.UsageStats.Days {
			if day >= first {
				sums[i].Add(d)
			}
		}
		for user, day := range sv.wk.Store.UsageStats.Seen {
			if day >= first && s.Users[user] != nil {
				people[i]++
			}
		}
	}
	first := sv.wk.Store.UsageFirstDay()
	for day, d := range sv.wk.Store.UsageStats.Days {
		if day >= first && *d != (store.UsageDay{}) {
			v.Days = append(v.Days, usageDayRow{day, *d})
		}
	}
	for name := range s.Users {
		last := sv.wk.Store.UsageStats.Seen[name]
		if last < first {
			last = ""
		}
		v.Users = append(v.Users, usageUser{name, last})
	}
	sv.wk.Store.UsageStats.Unlock()

	slices.SortFunc(v.Days, func(a, b usageDayRow) int { return strings.Compare(b.Day, a.Day) })
	slices.SortFunc(v.Users, func(a, b usageUser) int {
		if a.Last != b.Last {
			return strings.Compare(b.Last, a.Last) // the latest first, never last
		}
		return strings.Compare(a.Name, b.Name)
	})
	row := func(label, hint string, of func(d *store.UsageDay) int) {
		counts := make([]int, len(spans))
		for i := range spans {
			counts[i] = of(&sums[i])
		}
		v.Rows = append(v.Rows, usageRow{label, hint, counts})
	}
	v.Rows = append(v.Rows, usageRow{"People active", "signed in, or through their assistant", people})
	row("Sign-ins", "", func(d *store.UsageDay) int { return d.Logins })
	row("Pages shown", "", func(d *store.UsageDay) int { return d.PageViews })
	row("Searches", "in the browser; the search dialog asks as you type", func(d *store.UsageDay) int { return d.Searches })
	row("Changes to pages", "by people", func(d *store.UsageDay) int { return d.PageEdits })
	row("Changes to tasks", "by people", func(d *store.UsageDay) int { return d.TaskEdits })
	row("Changes by assistants", "pages and tasks", func(d *store.UsageDay) int { return d.AssistantEdits })
	row("Calls by assistants", "every tool an assistant used, reading included", func(d *store.UsageDay) int { return d.MCPCalls })
	sv.page(w, rq, http.StatusOK, "usage.html", "Usage", shell{noActions: false, settings: "usage"}, v)
}
