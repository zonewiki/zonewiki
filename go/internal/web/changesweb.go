// The Changes page (/changes, docs/spec/rendering.md, Changes): the wiki's
// commits by day as changes.go reads them for their reader, its filters
// and the addresses they make, Undo (POST /changes/undo), and Restore of
// a move out of a space (POST /changes/restore).

package web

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
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/wiki"
)

const (
	changesShown = 50  // commits on /changes
	changesMost  = 500 // and at most, with "Show more"
)

var dayRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// changesView: the page /changes. Its filters are the query: user, under,
// since, assistant=1, via, outside=1, watched=1; n how many to show.
func (sv *Server) changesView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Cfg.GitEnabled {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	of := wiki.ChangesOf{Under: wiki.CleanFolder(q.Get("under")), By: strings.TrimSpace(q.Get("user")),
		Via: wiki.OnOneLine(q.Get("via"), wiki.ClientNameMost), Assistant: q.Get("assistant") != "", Outside: q.Get("outside") != "",
		Sharing: rq.Sharing}
	if since := strings.TrimSpace(q.Get("since")); dayRE.MatchString(since) {
		of.Since = since
	}
	of.Watched = q.Get("watched") != "" && sv.wk.MayWatch(rq.User)
	users := sv.wk.UserNames()
	if !slices.Contains(users, of.By) {
		of.By = "" // no user's name: all of them (and a wiki without users has none)
	}
	limit := changesShown
	if n, err := strconv.Atoi(q.Get("n")); err == nil {
		limit = min(max(n, 1), changesMost)
	}
	entries := sv.wk.WikiChanges(rq.User, of, limit)
	shown := 0 // in the list's address only when asked for
	if limit != changesShown {
		shown = limit
	}
	ct := sv.wk.TasksOfChanges(rq.User, entries, rq.Sharing)
	// What the reader watches: a row is marked while its change is news to
	// them (a watched page changed by someone else since their last look).
	watches := sv.wk.MayWatch(rq.User) && !rq.Sharing
	var fresh func(wiki.LogEntry) bool
	if watches {
		fresh = sv.wk.FreshFor(rq.User, sv.wk.WatchNews(rq))
	}
	v := &changesPageView{Of: of, Users: users, Vias: sv.changesVias(rq.User, of, entries),
		Days:           sv.changeDays(entries, sv.wk.Now(), sv.wk.UndoOffers(rq.User, entries, ct), sv.wk.MoveBackOffers(rq.User, entries), ct, fresh),
		Back:           changesURL(of, shown),
		Filtered:       of.Since != "" || of.Under != "" || of.By != "" || of.Via != "" || of.Assistant || of.Outside || of.Watched,
		Watches:        watches,
		BreadcrumbHTML: sv.breadcrumb(rq, []wiki.Crumb{{Label: "Changes", Href: ""}}, "", false, "", "")}
	if watches {
		v.News = rq.WatchCount(sv.wk)
		if of.Watched {
			v.Watching = sv.wk.WatchedItems(rq.User)
		}
		if of.Under != "" && sv.wk.SafePath(of.Under+"/page") != "" {
			_, v.FolderWatched = sv.wk.WatchesOf(rq.User.Name).Watch[wiki.FolderKey(of.Under)]
			v.WatchFolder = of.Under
		}
	}
	// Back from Undo: what it did, or why not, said again from the
	// commits the address names (undoChangesRoute), never from its words.
	// What it did only while the undo is the reader's own and the newest
	// change shown: the sentence sends them to the top row's Undo, which
	// of an older undo, or someone else's, takes back another change.
	if !rq.Sharing {
		if sha := q.Get("undone"); sha != "" && len(entries) > 0 && sv.undoneOnTop(rq, entries[0], sha) {
			v.Undone = sv.wk.UndoneSaid(rq.User, sha)
		}
		if shas := q["undo_refused"]; len(shas) > 0 {
			if rf, refused := wiki.RefusalOf(sv.wk.CheckUndo(rq.User, shas)); refused && rf.Kind != wiki.RefusedNotFound && rf.Kind != wiki.RefusedReadOnly {
				v.UndoError = rf.Text()
			}
		}
		// Back from a move's Restore that was refused: why, asked again.
		if sha := q.Get("restore_refused"); sha != "" {
			if rf, refused := wiki.RefusalOf(sv.wk.CheckMoveBack(rq.User, sha, q.Get("restore_from"))); refused && rf.Kind != wiki.RefusedNotFound {
				v.MoveBackError = rf.Text()
			}
		}
	}
	if len(entries) == limit && limit < changesMost {
		v.More = changesURL(of, min(2*limit, changesMost))
	}
	sv.page(w, rq, http.StatusOK, "history/changes.html", "Changes", shell{}, v)
}

// undoneOnTop: the commit sha names is top, the newest change Changes
// shows, and it was made by the reader (in their name: by them, or by an
// assistant of theirs).
func (sv *Server) undoneOnTop(rq *wiki.Req, top wiki.LogEntry, sha string) bool {
	full, _, ok := sv.wk.CommitOf(strings.ToLower(strings.TrimSpace(sha)))
	return ok && full == top.Sha && top.Author == sv.wk.CommitAuthor(rq.User.Name)
}

// changesVias: the connections Changes offers to filter by, A–Z: user's
// own (grantsOf, and TokenVia when they have an MCP token: the wiki's,
// without users), the ones the commits listed name (which user sees on
// them), and the one asked for. None where there are none.
func (sv *Server) changesVias(user asker.Asker, of wiki.ChangesOf, entries []wiki.LogEntry) []string {
	var names []string
	add := func(name string) {
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if user.Name != wiki.Visitor {
		for _, g := range sv.grantsOf(user) {
			add(wiki.ClientName(g.Client))
		}
		s := sv.wk.Settings()
		if u := s.Users[user.Name]; s.Users == nil && s.MCPToken != "" || u != nil && u.MCPToken != "" {
			add(wiki.TokenVia)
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
func changesURL(of wiki.ChangesOf, n int) string {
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
	Of             wiki.ChangesOf
	Users          []string // for the filter by user; none without users
	Vias           []string // for the filter by connection (changesVias)
	Days           []changeDay
	Filtered       bool               // a filter is set
	More           string             // where the list goes on: the same with more commits
	Back           string             // this list's address, where an undo comes back to
	Undone         string             // what an undo just did, in words
	UndoError      string             // or why it didn't
	MoveBackError  string             // why a move's Restore didn't bring it back
	Watches        bool               // the reader can watch pages: the Watched filter is offered
	Watching       []wiki.WatchedItem // what they watch, listed with the watched changes
	News           int                // how many watched pages have news for them (Mark all read)
	WatchFolder    string             // the folder the list is of, which they can watch
	FolderWatched  bool               // and whether they do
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
	Items                   []wiki.ChangeItem
	wiki.UndoOffer
	MoveBack, MoveBackFrom string // a move out of a space its reader writes in, and what its Restore names (MoveBackOffers)
}

// undoChangesRoute: POST /changes/undo: the changes named by sha (one, or
// a session's) undone (UndoChangesOp); back to the list it came from,
// which says what was done or why not again from the commits alone: the
// undo's (undone), or the changes not undone (undo_refused).
func (sv *Server) undoChangesRoute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	back := changesBack(r)
	done, err := sv.wk.UndoChangesOp(userOf(r), r.Form["sha"], "", nil)
	if rf, refused := wiki.RefusalOf(err); refused {
		if rf.Kind == wiki.RefusedNotFound || rf.Kind == wiki.RefusedReadOnly {
			pageFailed(w, r, err)
			return
		}
		// Each by a prefix that names it, at most one past what an undo
		// takes (which says so): the address stays short.
		for _, sha := range r.Form["sha"][:min(len(r.Form["sha"]), wiki.UndoMost+1)] {
			back.Add("undo_refused", mdtext.RunePrefix(strings.TrimSpace(sha), 12))
		}
	} else if err != nil {
		serverError(w, r, err)
		return
	} else {
		back.Set("undone", done.Sha)
	}
	http.Redirect(w, r, "/changes?"+back.Encode(), http.StatusSeeOther)
}

// changesBack: the filters of the list a form on Changes came from (its
// back), only its own, read as it reads them: where it goes back to.
func changesBack(r *http.Request) url.Values {
	back := url.Values{}
	if u, err := url.Parse(r.PostForm.Get("back")); err == nil {
		for _, key := range []string{"user", "under", "since", "via", "assistant", "outside", "watched", "n"} {
			if v := u.Query().Get(key); v != "" {
				back.Set(key, v)
			}
		}
	}
	return back
}

// moveBackRoute: POST /changes/restore: the pages the move sha took out
// of their place under from (the row's Restore, MoveBackOffers) back at
// their old names (RestoreMoveOp); back to the list it came from, at
// whose top the restore is, or which says why not again from the move
// alone (restore_refused, restore_from). A move the asker can't bring
// back is answered as one that isn't there.
func (sv *Server) moveBackRoute(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	back := changesBack(r)
	sha, from := strings.TrimSpace(r.Form.Get("sha")), r.Form.Get("from")
	_, err := sv.wk.RestoreMoveOp(userOf(r), sha, from, "", nil)
	if rf, refused := wiki.RefusalOf(err); refused {
		if rf.Kind == wiki.RefusedNotFound || rf.Kind == wiki.RefusedReadOnly {
			pageFailed(w, r, err)
			return
		}
		back.Set("restore_refused", mdtext.RunePrefix(sha, 40))
		back.Set("restore_from", from)
	} else if err != nil {
		serverError(w, r, err)
		return
	}
	to := "/changes"
	if len(back) > 0 {
		to += "?" + back.Encode()
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// changeDays: commits, newest first, as the rows of their days, each with
// what it offers to undo, the moves it offers to bring back (backs: by
// sha, what the Restore names), and the tasks it changed as ct has them; fresh
// says whether a commit is news to its reader (nil: none is).
func (sv *Server) changeDays(entries []wiki.LogEntry, now time.Time, offers map[string]wiki.UndoOffer, backs map[string]string, ct wiki.ChangedTasks, fresh func(wiki.LogEntry) bool) []changeDay {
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
			UndoOffer: offers[e.Sha], What: wiki.CommitWhat(e.Msg, e.CommitMark), Items: sv.wk.ChangeItems(e, ct),
			New: fresh != nil && fresh(e)}
		// A change Undo takes back whole (a delete) needs no Restore beside it.
		if from, ok := backs[e.Sha]; ok && row.Undo == "" {
			row.MoveBack, row.MoveBackFrom = e.Sha, from
		}
		days[len(days)-1].Rows = append(days[len(days)-1].Rows, row)
	}
	return days
}
