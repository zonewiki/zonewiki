// Updates (/updates; Updates in docs/spec/navigation.md): what is new for
// whoever is signed in, in one place, a section a kind: the pages that
// mention them (news's mentions.go), the guides that changed, a row a space
// (news's guidenews.go), the pages they watch that changed (news's watch.go),
// and the tasks with news for them, which is
// the task app in its Updates mode (tasksembed.go: UpdatesScope), embedded
// as it is in a page. It is a page of its own, not
// a view of Tasks: what it tells of is not tasks alone. The bell
// leads here and says how many there are (updatesCount).

package web

import (
	"bytes"
	"cmp"
	"errors"
	"html/template"
	"maps"
	"net/http"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/tasklogic"
)

func (sv *Server) updatesRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /updates", sv.updatesPage)
	mux.HandleFunc("POST /updates/read", sv.updatesReadRoute)
	mux.HandleFunc("POST /updates/unread", sv.updatesUnreadRoute)
	mux.HandleFunc("GET /api/mentionable", sv.mentionableRoute)
	mux.HandleFunc("POST /tell/{slug...}", sv.tellRoute)
}

// updatesView: the page (updates.html).
type updatesView struct {
	view
	BreadcrumbHTML template.HTML
	// Mentions: the pages that mention the user, the latest first.
	Mentions []news.ShownMention
	// Asks: who asked to join a space the user owns, the latest first.
	Asks []spaces.ShownAsk
	// Guides: the guides with news, a row a space; GuidesUnread: the lines
	// of those it isn't known of (news's GuideShown).
	Guides       []news.GuideRow
	GuidesUnread []string
	// Watches: they can watch pages (MayWatch, with git); Watched: the
	// watched pages with news, the latest change first, and WatchedMore:
	// how many more there are.
	Watches     bool
	Watched     []news.ShownWatched
	WatchedMore int
	// WatchUnread: the line that some of what they watch couldn't be read
	// (news's WatchUnread), "" where all could.
	WatchUnread string
	// TaskNews: how many tasks have news for them (the Tasks section is
	// there from the first paint; the task app says how many it shows).
	TaskNews int
	// TasksPart: some of their tasks couldn't be read, which the Tasks
	// section then says (Req.TasksPart).
	TasksPart bool
	// Unread: something of the page's own rows is unread (a mention, a
	// guide, a watched page): Mark all read shows from the first paint.
	Unread bool
	// Tasks: the task app in its Updates mode.
	TasksHTML template.HTML
}

// Any: there is something to show: not the line that says there is nothing,
// which isn't known either while some of what they watch, of the guides, or
// of their tasks, can't be read.
func (v *updatesView) Any() bool {
	return v.Unread || v.TaskNews > 0 || v.TasksPart || len(v.UnreadLines()) > 0
}

// UnreadLines: what the page says couldn't be read, above its rows.
func (v *updatesView) UnreadLines() []string {
	if v.WatchUnread == "" {
		return v.GuidesUnread
	}
	return append([]string{v.WatchUnread}, v.GuidesUnread...)
}

// updatesCount: how many things are new for the request's user: what the
// bell says, and Updates shows.
func (sv *Server) updatesCount(rq *shared.Req) int {
	if !sv.wk.Tasks.HasUpdatesFor(rq) {
		return 0
	}
	return sv.taskCountsOnce(rq).New + len(sv.wk.News.MentionsFor(rq.Who())) + len(sv.wk.Spaces.AsksFor(rq.Who())) + sv.wk.News.GuideCount(rq) + sv.wk.News.WatchCount(rq)
}

// updatesReadRoute: POST /updates/read: the mentions on the pages named
// (mention, once a page), the news of the guides named (guide: guidesNamed),
// of the watched pages named (watched) and the asks to join named (ask) are read, without the pages opened:
// Mark read on a row, and Mark all read, which names every row (the tasks'
// news the task app reads itself). A form that names none isn't the page's
// (400), and reads nothing. The user's own, and nothing of the wiki: no commit. What was read is kept for a day, for /updates/unread.
// 500 where it couldn't be kept (updatesMarked).
func (sv *Server) updatesReadRoute(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Tasks.HasUpdatesFor(rq) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	mentions, guides, watched, asks := r.PostForm["mention"], r.PostForm["guide"], r.PostForm["watched"], r.PostForm["ask"]
	if len(mentions)+len(guides)+len(watched)+len(asks) == 0 {
		badRequestPage(w)
		return
	}
	var kept []error
	if len(mentions) > 0 {
		kept = append(kept, sv.wk.News.MarkMentionsRead(rq.Who().Name, mentions...))
	}
	if len(asks) > 0 {
		kept = append(kept, sv.wk.Spaces.MarkAsksRead(rq.Who().Name, true, asks...))
	}
	if len(guides) > 0 {
		kept = append(kept, sv.wk.News.ReadGuides(rq, guidesNamed(guides)))
	}
	if len(watched) > 0 {
		kept = append(kept, sv.wk.News.ReadWatched(rq, watched...))
	}
	updatesMarked(w, r, kept)
}

// guidesNamed: the guides a form of Updates names, each "<sha>@<slug>" as its
// row has it: the page, and the change it was shown with, which alone is
// read (ReadGuides). One without an @ names none.
func guidesNamed(values []string) map[string]string {
	named := map[string]string{}
	for _, v := range values {
		if sha, slug, ok := strings.Cut(v, "@"); ok {
			named[slug] = sha
		}
	}
	return named
}

// updatesMarked answers /updates/read and /updates/unread by what keeping
// each kind of row gave: 204, or 500 where one couldn't be kept.
func updatesMarked(w http.ResponseWriter, r *http.Request, kept []error) {
	if err := errors.Join(kept...); err != nil {
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		http.Error(w, "Not saved: what you marked wasn't all kept, as what that needs couldn't be read, or couldn't be saved. "+
			"Try again in a moment; if it stays so, tell whoever runs this wiki: its log says why.", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// updatesUnreadRoute: POST /updates/unread: the mentions (mention), the
// guides' news (guide, as /updates/read's), the watched pages' (watched) and the asks to join (ask, while they are
// kept) that the user marked read on Updates are unread again: Mark unread on a row, and Undo after Mark all read. Only
// what /updates/read took, within a day; anything else is left as it is.
// 500 as /updates/read's.
func (sv *Server) updatesUnreadRoute(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Tasks.HasUpdatesFor(rq) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	kept := []error{sv.wk.News.UnreadMentions(rq.Who().Name, r.PostForm["mention"]...)}
	if asks := r.PostForm["ask"]; len(asks) > 0 {
		kept = append(kept, sv.wk.Spaces.MarkAsksRead(rq.Who().Name, false, asks...))
	}
	slugs := slices.AppendSeq(slices.Clone(r.PostForm["watched"]), maps.Keys(guidesNamed(r.PostForm["guide"])))
	updatesMarked(w, r, append(kept, sv.wk.News.UnreadWatched(rq, slugs...)))
}

// updatesPage: GET /updates. Who has nothing to be told (an asker of no
// name, in sharing mode, a visitor) is sent to where they came from: the
// home page.
// With rows=1 only the page's own rows (the mentions, the guides and the
// watched pages, the template updates_rows): what an open page asks for when the
// bell's number says they changed (js/updates.js).
func (sv *Server) updatesPage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Tasks.HasUpdatesFor(rq) {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	v := &updatesView{
		Mentions: sv.wk.News.MentionsShown(rq.Who()),
		Asks:     sv.wk.Spaces.AsksFor(rq.Who()),
		Watches:  sv.wk.Shared.MayWatch(rq.Who()) && sv.wk.Store.Cfg.Caps.History,
	}
	// Asked before the rows as well as after them: a look that ends in between
	// has the place read, too late for these rows.
	v.WatchUnread = sv.wk.News.WatchUnread(rq.Who())
	v.Watched, v.WatchedMore = sv.wk.News.WatchedShown(rq)
	v.WatchUnread = cmp.Or(v.WatchUnread, sv.wk.News.WatchUnread(rq.Who()))
	v.Guides, v.GuidesUnread = sv.wk.News.GuideShown(rq)
	v.Unread = len(v.Mentions)+len(v.Asks)+len(v.Guides)+len(v.Watched) > 0
	if r.URL.Query().Get("rows") != "" {
		var b bytes.Buffer
		if err := templates.ExecuteTemplate(&b, "updates_rows", v); err != nil {
			oplog.Logf("rendering the rows of Updates: %v", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b.Bytes())
		return
	}
	v.TaskNews = sv.taskCountsOnce(rq).New
	shown := sv.appViewOf(rq, updatesParams, "", "")
	v.TasksHTML = htmlOf(sv.buildTasksEmbed(rq, shown, sv.tasksInitial(rq, shown.scope)))
	v.TasksPart = rq.TasksPart
	v.BreadcrumbHTML = sv.breadcrumb(rq, []access.Crumb{{Label: "Updates", Href: ""}}, tasklogic.UpdatesHref, true, "Updates", "")
	sv.page(w, rq, http.StatusOK, "updates.html", "Updates", shell{}, v)
}

// mentionableRoute: GET /api/mentionable?page=<slug>: the users a text on
// that page can name with @name so that they are told ({"names": […]}),
// for the editor's completion: who reads the page, without who asks; with
// no page (a task's text) who a task can be given to. No names for a page
// the asker doesn't see, for an asker of no name or a visitor.
func (sv *Server) mentionableRoute(w http.ResponseWriter, r *http.Request) {
	if !formRead(w, r) {
		return
	}
	slug := r.URL.Query().Get("page")
	names := []string{}
	if slug == "" || sv.wk.Access.NameFor(userOf(r), slug) == access.NameKept {
		names = append(names, sv.wk.News.MentionableOn(userOf(r), slug, false)...)
	}
	writeJSON(w, http.StatusOK, M{"names": names})
}
