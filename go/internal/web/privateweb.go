// The ways in to the private home and a group's (docs/spec/users.md,
// Private pages and Groups): GET /private and GET /groups/<group> open
// them, making them first if they are missing (content/pageops.go,
// access/private.go).

package web

import (
	"errors"
	"net/http"
	"net/url"
	"syscall"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// privateRoute: GET /private opens the signed-in user's private home, GET
// /private/{space} the home of their private space of that name; 404 to
// who is no user (nothing is private to them), and for a name they have
// no private space of, another user's too. Only a visit that makes the
// home takes the page lock, as a page write: the others don't wait for one.
// Just made (?made, after Make the space), a private space's file may not
// be taken up yet, with another request still running: Spaces then says
// it was made once it is (spacesDone).
func (sv *Server) privateRoute(w http.ResponseWriter, r *http.Request) {
	user, space := userOf(r), r.PathValue("space")
	home := sv.wk.Access.PrivateSpaceHome(user, space)
	if home == "" && space != "" && r.URL.Query().Has("made") && place.GroupNameRE.MatchString(space) {
		http.Redirect(w, r, "/spaces?done=private-made&private="+url.QueryEscape(space), http.StatusSeeOther)
		return
	}
	if home == "" || !sv.wk.Access.Writes(sv.wk.Access.PlaceOf(home), user) {
		http.NotFound(w, r) // nothing private to who is no user; and who writes nothing there (a viewer) has no private home
		return
	}
	// A home that can't be looked at is neither there nor made anew; one a
	// file is in the way of can't be there, which EnsurePrivateHome refuses.
	if there, err := sv.wk.Pages.PageThere(sv.newReq(r), home); err != nil && !errors.Is(err, syscall.ENOTDIR) {
		partUnread(w, r, err, "")
		return
	} else if there {
		http.Redirect(w, r, mdtext.PathURL("page", home), http.StatusFound)
		return
	}
	var slug string
	var err error
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		slug, err = sv.wk.Pages.EnsurePrivateHome(ph, user, space)
	})
	if slug == "" && err == nil {
		http.NotFound(w, r)
		return
	}
	if pe, ok := refusal.RefusalOf(err); ok { // a file in the way, told only to its owner
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return
	}
	if err != nil {
		writeFailed(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

// groupRoute: GET /groups/<group> opens the group's home, spaces/<group>/
// index, and makes it on the first visit of someone in the group who may
// write (committed in their name); 404 to anyone who isn't in the group,
// as for a group that isn't, and to who is no user. Only a visit that makes
// the home takes the page lock, as a page write.
func (sv *Server) groupRoute(w http.ResponseWriter, r *http.Request) {
	user, group := userOf(r), r.PathValue("group")
	slug := sv.wk.Access.GroupHomeSlug(group)
	if p, ok := sv.wk.Access.GroupPlace(group); !ok || !sv.wk.Access.Sees(p, user) {
		// Just made (?made, after Make the space): a space's file is taken
		// up between requests, so with another request still running the
		// maker may not be in it yet. Spaces then says it was made, of a
		// space they are in only (spacesDone), and nothing of its pages.
		if r.URL.Query().Has("made") && place.GroupNameRE.MatchString(group) {
			http.Redirect(w, r, "/spaces?done=made&space="+url.QueryEscape(group), http.StatusSeeOther)
			return
		}
		http.NotFound(w, r)
		return
	}
	there, err := sv.wk.Pages.PageThere(sv.newReq(r), slug)
	if err != nil {
		partUnread(w, r, err, "") // neither there nor made anew
		return
	}
	if !there {
		if !sv.wk.Access.CanWrite(user, slug) {
			http.NotFound(w, r) // a viewer makes nothing: no home until someone else made it
			return
		}
		sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			err = sv.wk.Spaces.MakeGroupHomeOp(ph, user, group)
		})
		if pe, refused := refusal.RefusalOf(err); refused {
			if pe.Kind == refusal.RefusedNotFound || pe.Kind == refusal.RefusedReadOnly {
				http.NotFound(w, r) // its write taken away since the check above
			} else {
				http.Error(w, pe.Text(), refusalStatus(pe.Kind)) // a full wiki, as /private says it
			}
			return
		}
		if err != nil {
			writeFailed(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}
