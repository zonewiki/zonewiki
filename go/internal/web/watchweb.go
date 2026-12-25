// Watching pages in the browser (Watching pages in docs/spec/navigation.md):
// POST /watch, which watches a page or a folder or no longer, and POST
// /watch/read, which reads every watched page's news, on the watches
// watchfile.go keeps.

package web

import (
	"net/http"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/news"
)

// watchRoute: POST /watch: the page (page) or folder (folder) is watched
// by who asks, or with on=0 no longer; back to where it was asked (back).
// 500 where it couldn't be kept.
func (sv *Server) watchRoute(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	if !sv.wk.Shared.MayWatch(user) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	on, keyOf := r.PostFormValue("on") != "0", sv.wk.News.WatchKey
	if !on {
		keyOf = sv.wk.News.UnwatchKey
	}
	key := keyOf(user, r.PostFormValue("page"), r.PostFormValue("folder"))
	if key == "" {
		http.NotFound(w, r)
		return
	}
	if err := sv.wk.News.SetWatch(user, key, on); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, watchBack(r, key), http.StatusSeeOther)
}

// watchBack: where a watch's form goes back to: the address it names, in
// Zonewiki; else the page, or the watched changes.
func watchBack(r *http.Request, key string) string {
	if back := r.PostFormValue("back"); isLocalPath(back) {
		return back
	}
	if key != "" && !strings.HasSuffix(key, "/") {
		return mdtext.PathURL("page", key)
	}
	return news.WatchedHref
}

// watchReadRoute: POST /watch/read: every watched page's news is read.
// 500 where it couldn't be kept.
func (sv *Server) watchReadRoute(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	if !sv.wk.Shared.MayWatch(rq.User) {
		http.NotFound(w, r)
		return
	}
	if err := sv.wk.News.ReadWatched(rq); err != nil {
		pageFailed(w, r, err)
		return
	}
	http.Redirect(w, r, watchBack(r, ""), http.StatusSeeOther)
}
