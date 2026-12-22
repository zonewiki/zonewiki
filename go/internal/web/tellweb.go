// Telling someone about a page in the browser (Telling someone about a
// page in docs/spec/navigation.md): POST /tell/{slug...}, the form of Tell…
// in a page's menu, on TellPage in tell.go.

package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/news"
)

// tellRoute: POST /tell/{slug...}: who asks tells the users (user) and
// groups (group) about the page, with a line (note), and is sent back to
// the page, which says who was told (told: their names) or why nobody was
// (tell_error: tellErrorCode, which js/pagemenu.js says in its own fixed
// words, so no words of a link are said as the server's).
// A page they don't see, or one that isn't there, is not found; in sharing
// mode nobody is told.
func (sv *Server) tellRoute(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	slug := r.PathValue("slug")
	if sv.wk.Access.NameFor(rq.Who(), slug) != access.NameKept || rq.Sharing || !sv.wk.Shared.MayWatch(rq.Who()) || r.ParseForm() != nil {
		if rq.Sharing || !sv.wk.Shared.MayWatch(rq.Who()) || !sv.refuseUnread(w, r, slug) {
			http.NotFound(w, r)
		}
		return
	}
	if there, ok := sv.pageThere(w, r, rq, slug); !ok || !there {
		if ok {
			http.NotFound(w, r)
		}
		return
	}
	q := url.Values{}
	told, _, err := sv.wk.News.TellPage(rq.Who(), slug, formNames(r.PostForm["user"]), formNames(r.PostForm["group"]), r.PostFormValue("note"))
	if err != nil || len(told) == 0 { // none told: their watch files can't be read
		q.Set("tell_error", tellErrorCode(err))
	} else {
		q.Set("told", strings.Join(told, ","))
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug)+"?"+q.Encode(), http.StatusSeeOther)
}

// tellErrorCode: why TellPage told nobody, as tell_error names it.
func tellErrorCode(err error) string {
	switch {
	case errors.Is(err, news.ErrTellNobodyElse):
		return "nobody-else"
	case errors.Is(err, news.ErrTellNoneNamed):
		return "none-named"
	case errors.As(err, new(*news.TellRefusedError)):
		return "refused"
	}
	return "failed"
}

// formNames: the names a form's fields hold, each field one or several
// separated by commas or spaces (a name field's pills send "anna, bo").
func formNames(values []string) []string {
	var out []string
	for _, v := range values {
		out = append(out, strings.Fields(strings.ReplaceAll(v, ",", " "))...)
	}
	return out
}
