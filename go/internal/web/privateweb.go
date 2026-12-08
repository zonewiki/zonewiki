// The ways in to the private home and a group's (docs/spec/users.md,
// Private pages and Groups): GET /private and GET /groups/<group> open
// them, making them first if they are missing (pageops.go, private.go).

package web

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
)

// privateRoute: GET /private opens the signed-in user's private home, GET
// /private/{space} the home of their private space of that name; 404
// without users (there is nothing private then), and for a name they have
// no private space of, another user's too. Only a visit that makes the
// home takes PagesMu, as a page write: the others don't wait for one.
// Just made (?made, after Make the space), a private space's file may not
// be taken up yet, with another request still running: Spaces then says
// it was made once it is (spacesDone).
func (sv *Server) privateRoute(w http.ResponseWriter, r *http.Request) {
	user, space := userOf(r), r.PathValue("space")
	home := sv.wk.PrivateSpaceHome(user, space)
	if home == "" && space != "" && r.URL.Query().Has("made") && place.GroupNameRE.MatchString(space) {
		http.Redirect(w, r, "/spaces?done=private-made&private="+url.QueryEscape(space), http.StatusSeeOther)
		return
	}
	if home == "" || !sv.wk.Writes(sv.wk.PlaceOf(home), user) {
		http.NotFound(w, r) // nothing private without users; and who writes nothing there (a viewer) has no private home
		return
	}
	if sv.wk.SafePath(home) != "" && pagefiles.Exists(sv.wk.SafePath(home)) {
		http.Redirect(w, r, mdtext.PathURL("page", home), http.StatusFound)
		return
	}
	sv.wk.PagesMu.Lock()
	slug, err := sv.wk.EnsurePrivateHome(user, space)
	sv.wk.PagesMu.Unlock()
	if slug == "" && err == nil {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, r, err)
		return
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}

// groupRoute: GET /groups/<group> opens the group's home, spaces/<group>/
// index, and makes it on the first visit of someone in the group who may
// write (committed in their name); 404 to anyone who isn't in the group,
// as for a group that isn't, and without users. Only a visit that makes
// the home takes PagesMu, as a page write.
func (sv *Server) groupRoute(w http.ResponseWriter, r *http.Request) {
	user, group := userOf(r), r.PathValue("group")
	slug := wiki.GroupHomeSlug(group)
	if p, ok := sv.wk.GroupPlace(group); !ok || !sv.wk.Sees(p, user) {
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
	file := sv.wk.SafePath(slug)
	if file == "" || !pagefiles.Exists(file) {
		if !sv.wk.CanWrite(user, slug) {
			http.NotFound(w, r) // a viewer makes nothing: no home until someone else made it
			return
		}
		sv.wk.PagesMu.Lock()
		var err error
		if !pagefiles.Exists(file) {
			if err = os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
				if err = pagefiles.WriteText(file, sv.wk.SpaceHomeText(group)); err == nil {
					err = pagefiles.NotCommitted(sv.wk.GitCommit(user.Name, commitwords.PageCreatedMessage(slug), file))
				}
			}
		}
		sv.wk.PagesMu.Unlock()
		if err != nil {
			serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}
