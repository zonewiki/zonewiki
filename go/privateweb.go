// The ways in to the private home and a group's (docs/spec/users.md,
// Private pages and Groups): GET /private and GET /groups/<group> open
// them, making them first if they are missing (private.go).
package main

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"zonewiki/internal/mdtext"
)

// privateRoute: GET /private opens the signed-in user's private home; 404
// without users (there is nothing private then). Only a visit that makes
// the home takes pagesMu, as a page write: the others don't wait for one.
func (wk *Wiki) privateRoute(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	home := wk.privateHomeSlug(user)
	if home == "" || !wk.placeOf(home).writes(wk, user) {
		http.NotFound(w, r) // nothing private without users; and who writes nothing there (a viewer) has no private home
		return
	}
	if wk.safePath(home) != "" && exists(wk.safePath(home)) {
		http.Redirect(w, r, mdtext.PathURL("page", home), http.StatusFound)
		return
	}
	wk.pagesMu.Lock()
	slug, err := wk.ensurePrivateHome(user)
	wk.pagesMu.Unlock()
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

// groupRoute: GET /groups/<group> opens the group's home, groups/<group>/
// index, and makes it on the first visit of someone in the group who may
// write (committed in their name); 404 to anyone who isn't in the group,
// as for a group that isn't, and without users. Only a visit that makes
// the home takes pagesMu, as a page write.
func (wk *Wiki) groupRoute(w http.ResponseWriter, r *http.Request) {
	user, group := userOf(r), r.PathValue("group")
	slug := groupHomeSlug(group)
	if p, ok := wk.placeAt(groupFolder(group)); !ok || !p.sees(wk, user) {
		// Just made (?made, after Make the group): settings take effect
		// between requests, so with another request still running the maker
		// may not be in it yet. The Groups page then says it was made, of a
		// group there is only (groupsDone), and nothing of its pages.
		if r.URL.Query().Has("made") && groupNameRE.MatchString(group) {
			http.Redirect(w, r, "/groups?done=made&group="+url.QueryEscape(group), http.StatusSeeOther)
			return
		}
		http.NotFound(w, r)
		return
	}
	file := wk.safePath(slug)
	if file == "" || !exists(file) {
		if !wk.canWrite(user, slug) {
			http.NotFound(w, r) // a viewer makes nothing: no home until someone else made it
			return
		}
		wk.pagesMu.Lock()
		var err error
		if !exists(file) {
			if err = os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
				if err = writeText(file, groupHomeText(group)); err == nil {
					err = notCommitted(wk.gitCommit(user.Name, "Create "+slug, file))
				}
			}
		}
		wk.pagesMu.Unlock()
		if err != nil {
			serverError(w, r, err)
			return
		}
	}
	http.Redirect(w, r, mdtext.PathURL("page", slug), http.StatusFound)
}
