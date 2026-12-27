// The Changes page (/changes, docs/spec/rendering.md, Changes): the wiki's
// commits by day as changes.go reads them for their reader, its filters
// and the addresses they make, and Undo (POST /changes/undo).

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
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/news"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

const (
	changesShown = 50  // commits on /changes
	changesMost  = 500 // and at most, with "Show more"
)

var dayRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// changesLimit: how many changes the list's n asks for, within what it
// shows at most; changesShown where it asks for none.
func changesLimit(n string) int {
	if n, err := strconv.Atoi(n); err == nil {
		return min(max(n, 1), changesMost)
	}
	return changesShown
}

// changesView: the page /changes. Its filters are the query: user, under,
// since, assistant=1, via, outside=1, watched=1; n how many to show.
func (sv *Server) changesView(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Store.Cfg.Caps.History {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	q := r.URL.Query()
	of, users := sv.changesOfQuery(rq, q)
	limit := changesLimit(q.Get("n"))
	entries, err := sv.wk.Content.WikiChanges(rq.User, of, limit)
	if err != nil {
		partUnread(w, r, err, sv.undoSaidUnread(rq, q))
		return
	}
	shown := 0 // in the list's address only when asked for
	if limit != changesShown {
		shown = limit
	}
	ct := sv.wk.Content.TasksOfChanges(rq.User, entries, rq.Sharing)
	// What the reader watches: a row is marked while its change is news to
	// them (a watched page changed by someone else since their last look).
	watches := sv.wk.Shared.MayWatch(rq.User) && !rq.Sharing
	var fresh func(wiki.LogEntry) bool
	if watches {
		fresh = sv.wk.News.FreshFor(rq.User, sv.wk.News.WatchNews(rq))
	}
	if !sv.team(sv.wk.Store.Settings(), rq.User.Name) {
		users = nil // the By filter is a team's
	}
	v := &changesPageView{Of: of, Users: users, Vias: sv.changesVias(rq.User, of, entries),
		Days:           sv.changeDays(entries, sv.wk.Store.Now(), sv.wk.Content.UndoOffers(rq.User, entries, ct), ct, fresh),
		Back:           changesURL(of, shown),
		Filtered:       changesFiltered(of),
		Watches:        watches,
		BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "Changes", Href: ""}}, "", false, "", "")}
	if watches {
		sv.changesWatchView(rq, of, v)
	}
	if !rq.Sharing {
		sv.undoBack(rq, q, entries, v)
	}
	if len(entries) == limit && limit < changesMost {
		v.More = changesURL(of, min(2*limit, changesMost))
	}
	sv.page(w, rq, http.StatusOK, "history/changes.html", "Changes", shell{}, v)
}

// changesOfQuery: the filters of /changes its query q asks for, and the
// wiki's users' names.
func (sv *Server) changesOfQuery(rq *shared.Req, q url.Values) (wiki.ChangesOf, []string) {
	of := wiki.ChangesOf{Under: pagefiles.CleanFolder(q.Get("under")), By: strings.TrimSpace(q.Get("user")),
		Via: history.OnOneLine(q.Get("via"), history.ClientNameMost), Assistant: q.Get("assistant") != "", Outside: q.Get("outside") != "",
		Sharing: rq.Sharing}
	if since := strings.TrimSpace(q.Get("since")); dayRE.MatchString(since) {
		of.Since = since
	}
	of.Watched = q.Get("watched") != "" && sv.wk.Shared.MayWatch(rq.User)
	users := sv.wk.Content.UserNames()
	if !slices.Contains(users, of.By) {
		of.By = "" // no user's name: all of them
	}
	return of, users
}

// changesFiltered: of filters the changes by anything.
func changesFiltered(of wiki.ChangesOf) bool {
	return of.Since != "" || of.Under != "" || of.By != "" || of.Via != "" || of.Assistant || of.Outside || of.Watched
}

// changesWatchView: what Changes shows of the reader's watches: the news,
// what they watch, and Watch of the folder shown.
func (sv *Server) changesWatchView(rq *shared.Req, of wiki.ChangesOf, v *changesPageView) {
	v.News = sv.wk.News.WatchCount(rq)
	if of.Watched {
		v.Watching = sv.wk.News.WatchedItems(rq.User)
	}
	if of.Under != "" && sv.wk.Access.FolderNameFor(rq.User, of.Under) == access.NameKept {
		_, v.FolderWatched = sv.wk.Shared.WatchesOf(rq.User.Name).Watch[shared.FolderKey(of.Under)]
		v.WatchFolder = of.Under
	}
}

// undoBack: Changes back from Undo: what it did, or why not, said again
// from the commits the address names (undoChangesRoute), never from its
// words. What it did only while the undo is the reader's own and the
// newest change shown: the sentence sends them to the top row's Undo,
// which of an older undo, or someone else's, takes back another change.
func (sv *Server) undoBack(rq *shared.Req, q url.Values, entries []wiki.LogEntry, v *changesPageView) {
	if shas := sv.undoneOnTop(rq, entries, q.Get("undone")); len(shas) > 0 {
		v.Undone = sv.wk.Content.UndoneSaid(rq.User, history.UndoRestNamed(q.Get("undo_rest")), shas...)
	}
	v.UndoError = sv.undoRefused(rq, q["undo_refused"], q.Get("refused"))
}

// undoRefused: why the changes shas name were not undone, asked again; ""
// for none named, and where that can't be told. Where they could be undone
// now, the refusal only the landing knew, by its code (landingRefusedSaid),
// if one came back.
func (sv *Server) undoRefused(rq *shared.Req, shas []string, code string) string {
	if len(shas) == 0 {
		return ""
	}
	versions, err := sv.wk.Pages.UndoVersions(shas)
	if err == nil {
		err = sv.wk.Content.CheckUndo(rq.User, versions)
	}
	if rf, refused := refusal.RefusalOf(err); refused && rf.Kind != refusal.RefusedNotFound && rf.Kind != refusal.RefusedReadOnly {
		return "Not undone. " + rf.Text()
	}
	if said := landingRefusedSaid(code); err == nil && said != "" {
		return "Not undone. " + said
	}
	return ""
}

// undoSaidUnread: what Changes that can't be shown still says back from
// Undo, before why it can't: that the reader's own undo was made
// (MsgUndoMade: what it did is not read), or why it wasn't (undoRefused),
// so that neither looks like the other; "" for neither, and in sharing
// mode, as undoBack.
func (sv *Server) undoSaidUnread(rq *shared.Req, q url.Values) string {
	switch {
	case rq.Sharing:
		return ""
	case sv.wk.Content.OwnUndo(rq.User, q.Get("undone")):
		return wiki.MsgUndoMade.With().String()
	}
	return sv.undoRefused(rq, q["undo_refused"], q.Get("refused"))
}

// undoneOnTop: the commits of the undo whose commit sha names, where one
// of them is the newest change Changes shows (entries' top row): the
// commit, or of an undo in several stores every part entries show (a
// sequence's Zone-Step, wherever their times put them), sha among them;
// each made by the reader (Zonewiki wrote it in their name,
// history.WrittenFor: by them, or by an assistant of theirs) alone, not
// a version another co-wrote (CommitMark.OthersWith). None otherwise.
func (sv *Server) undoneOnTop(rq *shared.Req, entries []wiki.LogEntry, sha string) []string {
	v, ok := sv.wk.Shared.Version(strings.ToLower(strings.TrimSpace(sha)))
	full, _, found := sv.wk.Shared.CommitOf(v)
	at := slices.IndexFunc(entries, func(e wiki.LogEntry) bool { return e.Sha == full })
	if sha == "" || !ok || !found || at < 0 || entries[0].Sha != full && (entries[0].Step == "" || entries[0].Step != entries[at].Step) {
		return nil
	}
	var shas []string
	for i, e := range entries {
		if i != at && (e.Step == "" || e.Step != entries[at].Step) {
			continue
		}
		if !history.WrittenFor(rq.User.Name, e.Author, e.Email) || e.OthersWith(rq.User.Name) {
			return nil
		}
		shas = append(shas, e.Sha.String())
	}
	return shas
}

// changesVias: the connections Changes offers to filter by, A–Z: user's
// own (grantsOf, and TokenVia when they have an MCP token), the ones the commits listed name (which user sees on
// them), and the one asked for. None where there are none.
func (sv *Server) changesVias(user asker.Asker, of wiki.ChangesOf, entries []wiki.LogEntry) []string {
	var names []string
	add := func(name string) {
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if user.Name != store.Visitor {
		rows, _ := sv.grantsOf(user) // unreadable: logged, the commits' own names still offered
		for _, g := range rows {
			add(history.ClientName(g.Client))
		}
		s := sv.wk.Store.Settings()
		if u := s.Users[user.Name]; u != nil && u.MCPToken != "" {
			add(history.TokenVia)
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
	Users          []string // for the filter by user, a team's (team): nil to who is alone
	Vias           []string // for the filter by connection (changesVias)
	Days           []changeDay
	Filtered       bool               // a filter is set
	More           string             // where the list goes on: the same with more commits
	Back           string             // this list's address, where an undo comes back to
	Undone         string             // what an undo just did, in words
	UndoError      string             // or that it did nothing, and why (undoRefused)
	Watches        bool               // the reader can watch pages: the Watched filter is offered
	Watching       []news.WatchedItem // what they watch, listed with the watched changes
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
	CoWriters               string // after Author and its assistant: " and bob" (history.CoWriters)
	New                     bool
	Assistant               bool
	Via                     string // which assistant, when the commit says
	Source                  string // where its text is from, when the assistant said
	Items                   []wiki.ChangeItem
	wiki.UndoOffer
}

// undoChangesRoute: POST /changes/undo: the changes named by sha (one, or
// a session's) undone (UndoChangesOp); back to the list it came from,
// which says what was done or why not again from the commits alone: the
// undo's (undone), or the changes not undone (undo_refused, with the code of a
// refusal its landing alone knows, refused). One not the reader's to make is
// refused at once (pageFailed).
func (sv *Server) undoChangesRoute(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		badRequestPage(w)
		return
	}
	back := changesBack(r)
	versions, err := sv.wk.Pages.UndoVersions(r.Form["sha"])
	var done *history.Undone
	if err == nil {
		done, err = sv.wk.Content.UndoChangesOp(ph, userOf(r), versions, "", nil)
	}
	if rf, refused := refusal.RefusalOf(err); refused {
		if rf.Kind == refusal.RefusedNotFound || rf.Kind == refusal.RefusedReadOnly {
			pageFailed(w, r, err)
			return
		}
		for _, named := range pages.UndoRefusedNames(r.Form["sha"]) {
			back.Add("undo_refused", named)
		}
		if code := landingRefusedCode(err); code != "" {
			back.Set("refused", code)
		}
	} else if err != nil {
		undoFailed(w, r, done, err)
		return
	} else {
		back.Set("undone", done.Sha.String())
		if done.Rest != "" {
			back.Set("undo_rest", string(done.Rest))
		}
	}
	http.Redirect(w, r, "/changes?"+back.Encode(), http.StatusSeeOther)
}

// undoFailed answers an undo that failed with err, no refusal: one of which a
// part isn't committed and another not made (done's Rest) says both in
// fixed words, in sharing mode without what it undid (names of pages, files
// and tasks), any other as writeFailed.
func undoFailed(w http.ResponseWriter, r *http.Request, done *history.Undone, err error) {
	if done != nil && done.Rest != "" {
		said := history.UndoneSays(done)
		if sharingOn(r) {
			said = history.UndoRestSays(done.Rest)
		}
		if saidBeside(w, r, err, said) {
			return
		}
	}
	writeFailed(w, r, err)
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

// changeDays: commits, newest first, as the rows of their days, each with
// what it offers to undo and the tasks it changed as ct has them; fresh
// says whether a commit is news to its reader (nil: none is).
func (sv *Server) changeDays(entries []wiki.LogEntry, now time.Time, offers map[wiki.VersionAt]wiki.UndoOffer, ct wiki.ChangedTasks, fresh func(wiki.LogEntry) bool) []changeDay {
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
		row := changeRow{Time: clock, Rel: e.Rel, Author: e.Author, CoWriters: history.CoWriters(strings.TrimSpace(e.Author+e.Through()), e.Author, e.With), Assistant: e.ByAssistant(), Via: e.Via(), Source: e.Source,
			UndoOffer: offers[e.Sha], What: history.CommitWhat(e.Msg, e.CommitMark), Items: sv.wk.Content.ChangeItems(e, ct),
			New: fresh != nil && fresh(e)}
		days[len(days)-1].Rows = append(days[len(days)-1].Rows, row)
	}
	return days
}
