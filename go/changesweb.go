// The Changes page (/changes, docs/spec/rendering.md, Changes): the wiki's
// commits by day as changes.go reads them for their reader, its filters
// and the addresses they make, and Undo (POST /changes/undo).
package main

import (
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	changesShown = 50  // commits on /changes
	changesMost  = 500 // and at most, with "Show more"
)

var dayRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// changesView: the page /changes. Its filters are the query: user, under,
// since, assistant=1, via, outside=1, watched=1; n how many to show.
func (sv *server) changesView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	of := changesOf{Under: cleanFolder(q.Get("under")), By: strings.TrimSpace(q.Get("user")),
		Via: onOneLine(q.Get("via"), clientNameMost), Assistant: q.Get("assistant") != "", Outside: q.Get("outside") != "",
		Sharing: rq.sharing}
	if since := strings.TrimSpace(q.Get("since")); dayRE.MatchString(since) {
		of.Since = since
	}
	of.Watched = q.Get("watched") != "" && sv.wk.mayWatch(rq.user)
	users := sv.wk.userNames()
	if !slices.Contains(users, of.By) {
		of.By = "" // no user's name: all of them (and a wiki without users has none)
	}
	limit := changesShown
	if n, err := strconv.Atoi(q.Get("n")); err == nil {
		limit = min(max(n, 1), changesMost)
	}
	entries := sv.wk.wikiChanges(rq.user, of, limit)
	shown := 0 // in the list's address only when asked for
	if limit != changesShown {
		shown = limit
	}
	ct := sv.wk.tasksOfChanges(rq.user, entries, rq.sharing)
	// What the reader watches: a row is marked while its change is news to
	// them (a watched page changed by someone else since their last look).
	watches := sv.wk.mayWatch(rq.user) && !rq.sharing
	var fresh func(LogEntry) bool
	if watches {
		fresh = sv.wk.freshFor(rq.user, sv.wk.watchNews(rq))
	}
	v := &changesPageView{Of: of, Users: users, Vias: sv.changesVias(rq.user, of, entries),
		Days: sv.changeDays(entries, sv.wk.now(), sv.wk.undoOffers(rq.user, entries, ct), ct, fresh),
		Back: changesURL(of, shown), Undone: q.Get("undone"), UndoError: q.Get("undo_error"),
		Filtered:       of.Since != "" || of.Under != "" || of.By != "" || of.Via != "" || of.Assistant || of.Outside || of.Watched,
		Watches:        watches,
		BreadcrumbHTML: sv.breadcrumb(rq, []crumb{{"Changes", ""}}, "", false, "", "")}
	if watches {
		v.News = rq.watchCount(sv.wk)
		if of.Watched {
			v.Watching = sv.wk.watchedItems(rq.user)
		}
		if of.Under != "" && sv.wk.safePath(of.Under+"/page") != "" {
			_, v.FolderWatched = sv.wk.watchesOf(rq.user.Name).Watch[folderKey(of.Under)]
			v.WatchFolder = of.Under
		}
	}
	if len(entries) == limit && limit < changesMost {
		v.More = changesURL(of, min(2*limit, changesMost))
	}
	sv.page(w, rq, http.StatusOK, "history/changes.html", "Changes", shell{}, v)
}

// changesVias: the connections Changes offers to filter by, A–Z: user's
// own (grantsOf, and tokenVia when they have an MCP token: the wiki's,
// without users), the ones the commits listed name (which user sees on
// them), and the one asked for. None where there are none.
func (sv *server) changesVias(user asker, of changesOf, entries []LogEntry) []string {
	var names []string
	add := func(name string) {
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if user.Name != visitor {
		for _, g := range sv.grantsOf(user.Name) {
			add(clientName(g.Client))
		}
		s := sv.wk.settings()
		if u := s.Users[user.Name]; s.Users == nil && s.MCPToken != "" || u != nil && u.MCPToken != "" {
			add(tokenVia)
		}
	}
	for _, e := range entries {
		add(e.Assistant)
	}
	add(of.Via)
	sort.Strings(names)
	return names
}

// changesURL: /changes with these filters, showing n (0: as many as it does unasked).
func changesURL(of changesOf, n int) string {
	q := url.Values{}
	set := func(key, value string) {
		if value != "" {
			q.Set(key, value)
		}
	}
	set("user", of.By)
	set("under", of.Under)
	set("since", of.Since)
	set("via", of.Via)
	if of.Assistant {
		q.Set("assistant", "1")
	}
	if of.Outside {
		q.Set("outside", "1")
	}
	if of.Watched {
		q.Set("watched", "1")
	}
	if n > 0 {
		q.Set("n", strconv.Itoa(n))
	}
	if len(q) == 0 {
		return "/changes"
	}
	return "/changes?" + q.Encode()
}

// changesPageView: the wiki's commits by day (history/changes.html).
type changesPageView struct {
	view
	Of             changesOf
	Users          []string // for the filter by user; none without users
	Vias           []string // for the filter by connection (changesVias)
	Days           []changeDay
	Filtered       bool          // a filter is set
	More           string        // where the list goes on: the same with more commits
	Back           string        // this list's address, where an undo comes back to
	Undone         string        // what an undo just did, in words
	UndoError      string        // or why it didn't
	Watches        bool          // the reader can watch pages: the Watched filter is offered
	Watching       []watchedItem // what they watch, listed with the watched changes
	News           int           // how many watched pages have news for them (Mark all read)
	WatchFolder    string        // the folder the list is of, which they can watch
	FolderWatched  bool          // and whether they do
	BreadcrumbHTML template.HTML
}

// changeDay: a day's commits, newest first; Label is Today, Yesterday or the day.
type changeDay struct {
	Label string
	Rows  []changeRow
}

// changeRow: a commit: Time its time of day, What its message without the
// assistant's mark, Items what it changed. New: it changed a page the
// reader watches, and they haven't looked since.
type changeRow struct {
	Time, Rel, What, Author string
	New                     bool
	Assistant               bool
	Via                     string // which assistant, when the commit says
	Source                  string // where its text is from, when the assistant said
	Items                   []changeItem
	undoOffer
}

// undoChangesRoute: POST /changes/undo: the changes named by sha (one, or
// a session's) undone (undoChangesOp); back to the list it came from,
// which says what was done or why not.
func (sv *server) undoChangesRoute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	// Back to the list as it was: only its own filters, read as it reads them.
	back := url.Values{}
	if u, err := url.Parse(r.PostForm.Get("back")); err == nil {
		for _, key := range []string{"user", "under", "since", "via", "assistant", "outside", "watched", "n"} {
			if v := u.Query().Get(key); v != "" {
				back.Set(key, v)
			}
		}
	}
	done, err := sv.wk.undoChangesOp(userOf(r), r.Form["sha"], "", nil)
	if rf, refused := refusalOf(err); refused {
		if rf.kind == refusedNotFound || rf.kind == refusedReadOnly {
			pageFailed(w, r, err)
			return
		}
		back.Set("undo_error", rf.text())
	} else if err != nil {
		serverError(w, r, err)
		return
	} else {
		back.Set("undone", undoneSays(done))
	}
	http.Redirect(w, r, "/changes?"+back.Encode(), http.StatusSeeOther)
}

// changeDays: commits, newest first, as the rows of their days, each with
// what it offers to undo and the tasks it changed as ct has them; fresh
// says whether a commit is news to its reader (nil: none is).
func (sv *server) changeDays(entries []LogEntry, now time.Time, offers map[string]undoOffer, ct changedTasks, fresh func(LogEntry) bool) []changeDay {
	today, yesterday := now.Format("2006-01-02"), now.AddDate(0, 0, -1).Format("2006-01-02")
	var days []changeDay
	last := ""
	for _, e := range entries {
		day, clock, _ := strings.Cut(e.Time, " ")
		if day != last || len(days) == 0 {
			label := day
			switch day {
			case today:
				label = "Today"
			case yesterday:
				label = "Yesterday"
			}
			days, last = append(days, changeDay{Label: label}), day
		}
		row := changeRow{Time: clock, Rel: e.Rel, Author: e.Author, Assistant: e.ByAssistant(), Via: e.Via(), Source: e.Source,
			undoOffer: offers[e.Sha], What: commitWhat(e.Msg, e.commitMark), Items: sv.wk.changeItems(e, ct),
			New: fresh != nil && fresh(e)}
		days[len(days)-1].Rows = append(days[len(days)-1].Rows, row)
	}
	return days
}
