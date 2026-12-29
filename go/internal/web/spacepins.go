// Pinning a space to the sidebar, from the menu of All your spaces.

package web

import (
	"net/http"
	"net/url"
	"slices"

	"zonewiki/internal/shared"
)

// pinSpaceRoute: POST /api/pin-space, a space's button in the menu of All your
// spaces: space (its folder, menuSpace.Key) is pinned with pin=1, unpinned
// with pin=0, in the watch file of the session's user, never a name the form
// gives. It takes what that menu offers them and nothing else: every other
// name, of a space or of none, has one answer (pinNoSpace). The answer is what
// the pins change of the sidebar at the view the button is on (at, its path),
// the lines and the menu's buttons: the template pinned_lines. Who may not watch (no one, a visitor) gets a 404;
// 500 when their file can't be read or written, which is left as it is.
func (sv *Server) pinSpaceRoute(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	if !sv.wk.Shared.MayWatch(user) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
		return
	}
	pin := r.PostFormValue("pin")
	if pin != "0" && pin != "1" {
		pinRefused(w, http.StatusBadRequest, "pin is 1 or 0.")
		return
	}
	rq := sv.newReq(r)
	at := *rq.Asked
	at.Path = ""
	if view, err := url.Parse(r.PostFormValue("at")); err == nil {
		at.Path = view.Path
	}
	rq.Asked = &at
	module, viewed := sv.currentPlace(rq, "")
	space := r.PostFormValue("space")
	if !sv.spacesOf(rq, module, viewed).offers(space) {
		pinRefused(w, http.StatusNotFound, pinNoSpace)
		return
	}
	if !sv.wk.Shared.ChangeWatches(user.Name, func(wt *shared.Watched) bool {
		if slices.Contains(wt.Pins, space) == (pin == "1") {
			return false
		}
		if pin == "1" {
			wt.Pins = append(wt.Pins, space)
		} else {
			wt.Pins = slices.DeleteFunc(wt.Pins, func(s string) bool { return s == space })
		}
		return true
	}) {
		pinRefused(w, http.StatusInternalServerError, pinUnwritten)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(macro("pinned_lines", sv.spacesOf(rq, module, viewed))))
}

// pinRefused: the answer of a pin that isn't kept, its why for the page to say.
func pinRefused(w http.ResponseWriter, status int, why string) {
	writeJSON(w, status, map[string]string{"error": why})
}

// pinNoSpace: the one answer for every name the menu doesn't offer: no space's,
// one the asker isn't in, another user's private one, a closed or archived one.
const pinNoSpace = "There is no such space in your menu."

// pinUnwritten: why a pin wasn't kept.
const pinUnwritten = "The pin wasn't saved: the file this wiki keeps your pins in couldn't be read, or couldn't be saved. " +
	"Tell whoever runs this wiki: its log says why."
