// A page refused in the browser: the answer to a request to open or to
// change a page its user may not (404, 403, or the hidden page of sharing
// mode), on the checks pages.go and access.go make; and a page's name as
// typed into a form (typedSlug), with the answer to one no page can have
// (nameUnusablePage, badPageName).

package web

import (
	"cmp"
	"net/http"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// noSuchPage answers the address of a page, a folder or a space that isn't
// there, or that who asks may not see: 404, one answer for both. Opened in
// a browser it comes in the frame of any page, which is made of who asks
// alone: a request of its own at the wiki's top, so that nothing in it
// (the sidebar's open place) goes by the address, nor by what was read
// before the refusal. But a visitor's Sign in comes back to the address, as
// on every view (loginHref): it repeats what they typed, alike for both.
// Bare for a change, for the API and for a script's fetch (byScript), whose
// caller reads the text, and where the frame can't be drawn.
func (sv *Server) noSuchPage(w http.ResponseWriter, r *http.Request) {
	bare := func() { http.NotFound(w, r) }
	if (r.Method != http.MethodGet && r.Method != http.MethodHead) || strings.HasPrefix(r.URL.Path, "/api/") || byScript(r) {
		bare()
		return
	}
	rq := sv.newReq(r)
	rq.Asked.Path = "/"
	sv.page(w, rq, http.StatusNotFound, "nosuchpage.html", "No such page", shell{undrawn: bare}, &hiddenView{
		BreadcrumbHTML: sv.breadcrumb(rq, []access.Crumb{{Label: "No such page", Href: ""}}, "", false, "", "")})
}

// refuseFound: refusePage for the doors that read a page's history (its
// versions, a version, a diff, what is uncommitted in it): also 404 for a
// page whose past the user doesn't read (CanSeePath: the wiki's guide,
// whose history is the main space's, to who isn't in it and doesn't write
// the guide).
func (sv *Server) refuseFound(w http.ResponseWriter, r *http.Request, rq *shared.Req, slug string) bool {
	return sv.refuseShown(w, r, rq, slug, func() bool { return sv.wk.Access.CanSeePath(rq.User, slug+".md") })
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
		sv.noSuchPage(w, r)
	case hidden:
		sv.hiddenPageView(w, rq)
	default:
		return false
	}
	return true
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
		sv.noSuchPage(w, r)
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
		sv.noSuchPage(w, r)
		return true
	}
	return false
}

// typedSlug: the slug a page's typed name says (place.Slug); "" too
// for a space's key followed by nothing a slug keeps ("dev/!!!"), which
// Slug gives as the key alone: a space's folder, no page's name.
func (sv *Server) typedSlug(typed string) string {
	typed = strings.TrimRight(strings.TrimSpace(typed), "/")
	slug := place.Slug(typed)
	if key, _, ok := place.StoreOf(typed + "/."); ok && slug == key && typed != key {
		return ""
	}
	return slug
}

// typedNewSlug: the slug the name typed into the rename dialog of the page
// slug says: a name alone, without a slash, is one in the page's own
// folder, so it leads to no other space, and a note keeps its stamp before
// it (noteStamp), so it stays a note; any other is a full address as typed
// (typedSlug, "" too for what it can't name).
func (sv *Server) typedNewSlug(slug, typed string) string {
	name := sv.typedSlug(typed)
	if name == "" || strings.Contains(typed, "/") {
		return name
	}
	folder := slug[:strings.LastIndex(slug, "/")+1]
	return folder + sv.noteStamp(slug, folder+name) + name
}

// noteStamp: what a name typed alone lacks of the note slug's own: its
// stamp and "_"; "" where slug is no note, or typed (the name, in the
// note's folder) begins with a stamp itself.
func (sv *Server) noteStamp(slug, typed string) string {
	if !sv.wk.Access.IsQuicknote(slug) || place.QuicknoteRE().MatchString(typed+"_x") {
		return ""
	}
	return place.QuicknoteRE().FindStringSubmatch(slug)[1] + "_"
}

// refusedName: the name a refused rename to newSlug goes back to its
// dialog with: as typed where the slug lost the slash ("/x", "main/") that
// told it from a name alone, so the dialog refuses the same name again.
func refusedName(newSlug, typed string) string {
	if strings.Contains(newSlug, "/") {
		return newSlug
	}
	return typed
}

// nameUnusablePage: 400 for a typed name the layout slugs to nothing (a
// climb, "!!!"), saying so quoting it (pages.NameUnusable), never slugged
// into another name; a bare Bad Request where nothing was typed.
func (sv *Server) nameUnusablePage(w http.ResponseWriter, typed string) {
	if strings.TrimSpace(typed) == "" {
		badRequestPage(w)
		return
	}
	http.Error(w, pages.NameUnusable(typed).Error(), http.StatusBadRequest)
}

// badPageName: 400 for a slug SafePath refuses, with the reason where it
// is a name a person may have typed (NameRefusedIn).
func (sv *Server) badPageName(w http.ResponseWriter, slug string) {
	why, _ := pagefiles.NameRefusedIn(slug)
	http.Error(w, cmp.Or(why.String(), "Bad Request"), http.StatusBadRequest)
}

// refuseUnsafeName: badPageName for a name NameRefused refuses, answered before
// whose the page is is asked (the doors that read a page's past ask that
// first): it depends on the name alone, so every door says it alike.
// False: go ahead.
func (sv *Server) refuseUnsafeName(w http.ResponseWriter, slug string) bool {
	_, refused := pagefiles.NameRefusedIn(slug)
	if refused {
		sv.badPageName(w, slug)
	}
	return refused
}
