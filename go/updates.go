// Updates (/updates; Updates in docs/spec/navigation.md): what is new for
// whoever is signed in, in one place, a section a kind: the pages that
// mention them (mentions.go), the pages they watch that changed (watch.go),
// and the tasks with news for them, which is
// the task app in its Updates mode (tasksembed.go: updatesScope), embedded
// as it is in a page. It is a page of its own, not
// a view of Tasks: what it tells of is not tasks alone. The top bar's bell
// leads here and says how many there are (updatesCount).
package main

import (
	"bytes"
	"html/template"
	"net/http"
)

// updatesHref: where Updates is.
const updatesHref = "/updates"

func (wk *Wiki) updatesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /updates", wk.updatesPage)
	mux.HandleFunc("POST /updates/read", wk.updatesReadRoute)
	mux.HandleFunc("POST /updates/unread", wk.updatesUnreadRoute)
	mux.HandleFunc("GET /api/mentionable", wk.mentionableRoute)
	mux.HandleFunc("POST /tell/{slug...}", wk.tellRoute)
}

// updatesView: the page (updates.html).
type updatesView struct {
	view
	BreadcrumbHTML template.HTML
	// Mentions: the pages that mention the user, the latest first.
	Mentions []shownMention
	// Watches: they can watch pages (mayWatch, with git); Watched: the
	// watched pages with news, the latest change first, and WatchedMore:
	// how many more there are.
	Watches     bool
	Watched     []shownWatched
	WatchedMore int
	// TaskNews: how many tasks have news for them (the Tasks section is
	// there from the first paint; the task app says how many it shows).
	TaskNews int
	// Unread: something of the page's own rows is unread (a mention, a
	// watched page): Mark all read shows from the first paint.
	Unread bool
	// Tasks: the task app in its Updates mode.
	TasksHTML template.HTML
}

// Any: there is something to show: not the line that says there is nothing.
func (v *updatesView) Any() bool { return v.Unread || v.TaskNews > 0 }

// updatesCount: how many things are new for the request's user: what the
// top bar's bell says, and Updates shows.
func (rq *Req) updatesCount(wk *Wiki) int {
	if !rq.hasUpdates(wk) {
		return 0
	}
	return rq.taskCounts(wk).New + len(wk.mentionsFor(rq.who())) + rq.watchCount(wk)
}

// updatesReadRoute: POST /updates/read: the mentions on the pages named
// (mention, once a page) and the news of the watched pages named (watched)
// are read, without the pages opened: Mark read on a row. With none named,
// every mention and every watched page's news: Mark all read (the tasks'
// news the task app reads itself). The user's own, and nothing of the
// wiki: no commit. What was read is kept for a day, for /updates/unread.
func (wk *Wiki) updatesReadRoute(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	if !rq.hasUpdates(wk) || r.ParseForm() != nil {
		http.NotFound(w, r)
		return
	}
	mentions, watched := r.PostForm["mention"], r.PostForm["watched"]
	all := len(mentions)+len(watched) == 0
	if all || len(mentions) > 0 {
		wk.markMentionsRead(rq.who().Name, mentions...)
	}
	if all || len(watched) > 0 {
		wk.readWatched(rq, watched...)
	}
	w.WriteHeader(http.StatusNoContent)
}

// updatesUnreadRoute: POST /updates/unread: the mentions (mention) and the
// watched pages' news (watched) that the user marked read on Updates are
// unread again: Mark unread on a row, and Undo after Mark all read. Only
// what /updates/read took, within a day; anything else is left as it is.
func (wk *Wiki) updatesUnreadRoute(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	if !rq.hasUpdates(wk) || r.ParseForm() != nil {
		http.NotFound(w, r)
		return
	}
	wk.unreadMentions(rq.who().Name, r.PostForm["mention"]...)
	wk.unreadWatched(rq, r.PostForm["watched"]...)
	w.WriteHeader(http.StatusNoContent)
}

// updatesPage: GET /updates. Who has nothing to be told (without users, in
// sharing mode, a visitor) is sent to where they came from: the home page.
// With rows=1 only the page's own rows (the mentions and the watched
// pages, the template updates_rows): what an open page asks for when the
// bell's number says they changed (js/updates.js).
func (wk *Wiki) updatesPage(w http.ResponseWriter, r *http.Request) {
	rq := newReq(r)
	if !rq.hasUpdates(wk) {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	v := &updatesView{
		Mentions: wk.mentionsShown(rq.who()),
		Watches:  wk.mayWatch(rq.who()) && wk.cfg.GitEnabled,
	}
	v.Watched, v.WatchedMore = wk.watchedShown(rq)
	v.Unread = len(v.Mentions)+len(v.Watched) > 0
	if r.URL.Query().Get("rows") != "" {
		var b bytes.Buffer
		if err := views["updates.html"].ExecuteTemplate(&b, "updates_rows", v); err != nil {
			logf("rendering the rows of Updates: %v", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b.Bytes())
		return
	}
	v.TaskNews = rq.taskCounts(wk).New
	v.TasksHTML = htmlOf(wk.buildTasksEmbed(rq, updatesParams, 0, false, "", wk.tasksInitial(rq, updatesScope)))
	v.BreadcrumbHTML = wk.breadcrumb(rq, []crumb{{"Updates", ""}}, updatesHref, true, "Updates", "")
	wk.page(w, rq, http.StatusOK, "updates.html", "Updates", shell{}, v)
}

// mentionableRoute: GET /api/mentionable?page=<slug>: the users a text on
// that page can name with @name so that they are told ({"names": […]}),
// for the editor's completion: who reads the page, without who asks; with
// no page (a task's text) who a task can be given to. No names in sharing
// mode, for a page the asker doesn't see, without users or for a visitor.
func (wk *Wiki) mentionableRoute(w http.ResponseWriter, r *http.Request) {
	slug := r.URL.Query().Get("page")
	names := []string{}
	if !sharingOn(r) && (slug == "" || wk.safePath(slug) != "") {
		names = append(names, wk.mentionableOn(userOf(r), slug, false)...)
	}
	writeJSON(w, http.StatusOK, M{"names": names})
}
