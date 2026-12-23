// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make.

package web

import (
	"net/http"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
)

// refuseFound: refusePage for the doors that read a page's history (its
// versions, a version, a diff, what is uncommitted in it): also 404 for a
// page the user reads but doesn't find there (CanFind: the wiki's guide,
// whose history is the main space's, to who isn't in it).
func (sv *Server) refuseFound(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseShown(w, r, rq, slug, func() bool { return sv.wk.Access.CanFind(rq.User, slug) })
}

// refusePage answers a request to open a page it may not: 404 for one the
// user can't see, as for no page at all (it doesn't tell that the page
// exists; another user's private folder is 404 throughout), "Hidden page"
// for one sharing mode hides. False: go ahead.
func (sv *Server) refusePage(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseShown(w, r, rq, slug, func() bool { return sv.wk.Access.CanSee(rq.User, slug) })
}

// refuseShown: refusePage's and refuseFound's answer, by who sees the page
// there (sees), asked with noshare as one question (Pages.ShownTo).
func (sv *Server) refuseShown(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string, sees func() bool) bool {
	switch seen, hidden := sv.wk.Pages.ShownTo(rq.User, rq.Sharing, slug, sees); {
	case !seen:
		http.NotFound(w, r)
	case hidden:
		sv.hiddenPageView(w, rq)
	default:
		return false
	}
	return true
}

// leadsOn sends an address from before the wiki's format to where its page
// is now (Pages.PageMovedTo), on the same door (page, edit, history). For a
// GET that found nothing at slug; false, nothing answered, wherever the
// asker isn't to be told, for the door's own answer.
func (sv *Server) leadsOn(w http.ResponseWriter, r *http.Request, rq *shared.Req, door, slug string) bool {
	to, ok := sv.wk.Pages.PageMovedTo(rq, slug)
	if ok {
		redirectOld(w, r, door, to)
	}
	return ok
}

// leadsOnUnnamed: leadsOn where slug's name is no page's for the asker
// (access.NameFor: no space they see, or no name a page may have), asked
// before refuseNamed says so. One the store couldn't be asked of may be
// there, so it stays with refuseNamed.
func (sv *Server) leadsOnUnnamed(w http.ResponseWriter, r *http.Request, rq *shared.Req, door, slug string) bool {
	return !mayBeNamed(sv.wk.Access.NameFor(rq.User, slug)) && sv.leadsOn(w, r, rq, door, slug)
}

// mayBeNamed: the asker's name is one of a page or folder, or the store
// couldn't be asked whether it is.
func mayBeNamed(named access.Naming) bool {
	return named == access.NameKept || named == access.NameUnjudged
}

// newLink: the page's address is of a link Zonewiki makes now, never an old
// bookmark: a red link's, with the page it was on (?on=, wikilinker), or
// one that says where it leads from (?from=).
func newLink(r *http.Request) bool {
	q := r.URL.Query()
	return q.Has("on") || q.Has("from")
}

// redirectOld: 302 to the address of to on the door, the query kept.
func redirectOld(w http.ResponseWriter, r *http.Request, door, to string) {
	at := mdtext.PathURL(door, to)
	if r.URL.RawQuery != "" {
		at += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, at, http.StatusFound)
}

// refuseNamed: the name gate (access.NameFor) for a door that answers a
// page by its name, asked of the asker before the store is: 404 for a
// name whose place they don't see, as refusePage's for no page at all, so
// a made place, a listed one not made and none answer alike; badPageName
// for a name its rules or the store refuse; and in words that it couldn't
// be read where the store couldn't be asked (nameUnread). False: the name
// is kept, go ahead (its path may be taken now).
func (sv *Server) refuseNamed(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch sv.wk.Access.NameFor(userOf(r), slug) {
	case access.NameKept:
		return false
	case access.NameUnseen:
		http.NotFound(w, r)
	case access.NameUnjudged:
		sv.nameUnread(w, r, slug)
	default:
		sv.badPageName(w, slug)
	}
	return true
}

// refuseUnread: nameUnread where the store couldn't be asked of slug, whose
// place the asker sees (access.NameUnjudged), for a door whose own answer
// would say that there is no such page. False: not so, nothing answered.
func (sv *Server) refuseUnread(w http.ResponseWriter, r *http.Request, slug string) bool {
	if sv.wk.Access.NameFor(userOf(r), slug) != access.NameUnjudged {
		return false
	}
	sv.nameUnread(w, r, slug)
	return true
}

// nameUnread answers who sees slug's place that the store couldn't be asked
// of it (access.NameUnjudged), its error in the log alone: 500, a page
// asked for as any part that can't be shown (partUnread), but in sharing
// mode "Hidden page" for one not known to be for sharing (refusePage), as
// with its space whole; a change as one
// that changed nothing (writeFailed), on which the editor keeps its text
// and tries again.
func (sv *Server) nameUnread(w http.ResponseWriter, r *http.Request, slug string) {
	err := sv.wk.Pages.NameUnread(userOf(r), slug, slug)
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if sv.refusePage(w, r, sv.newReq(r), slug) {
			return
		}
		partUnread(w, r, err, "")
		return
	}
	writeFailed(w, r, err)
}

// refuseWrite answers a change to a page the user may not change: 404, as
// refusePage, but 403 for a viewer's change to a shared page (readOnly).
// False: go ahead.
func (sv *Server) refuseWrite(w http.ResponseWriter, r *http.Request, slug string) bool {
	switch {
	case sv.wk.Access.ReadOnly(userOf(r), slug):
		http.Error(w, sv.wk.Access.ReadOnlyWhy(userOf(r), slug).String(), http.StatusForbidden)
		return true
	case !sv.wk.Access.CanWrite(userOf(r), slug):
		http.NotFound(w, r)
		return true
	}
	return false
}
