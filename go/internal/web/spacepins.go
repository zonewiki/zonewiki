// Pinning spaces to the sidebar, and their order, from its edit mode.

package web

import (
	"net/http"
	"net/url"
	"slices"

	"zonewiki/internal/shared"
)

// pinSpaceRoute: POST /api/pin-space, a space's tick in the sidebar's edit mode:
// space (its folder, moreRow.Key) is pinned with pin=1, unpinned with pin=0
// (changeSpacePins). It takes what edit mode offers them and nothing else:
// every other name, of a space or of none, has one answer (pinNoSpace).
func (sv *Server) pinSpaceRoute(w http.ResponseWriter, r *http.Request) {
	sv.changeSpacePins(w, r, func(more *moreMenu) (func([]string) []string, int, string) {
		space, pin := r.PostFormValue("space"), r.PostFormValue("pin")
		switch {
		case pin != "0" && pin != "1":
			return nil, http.StatusBadRequest, "pin is 1 or 0."
		case more.known(space) == "":
			return nil, http.StatusNotFound, pinNoSpace
		}
		return func(pins []string) []string {
			if pin == "0" {
				return slices.DeleteFunc(pins, func(s string) bool { return s == space })
			} else if slices.Contains(pins, space) {
				return pins
			}
			return append(pins, space)
		}, 0, ""
	})
}

// pinSpaceOrderRoute: POST /api/pin-space-order, the pinned spaces in a new
// order (the rows of edit mode, dragged): every space field a folder, in the
// order wanted, as pinOrderRoute has the lists. One that isn't pinned, or isn't
// theirs, counts for nothing.
func (sv *Server) pinSpaceOrderRoute(w http.ResponseWriter, r *http.Request) {
	sv.changeSpacePins(w, r, func(more *moreMenu) (func([]string) []string, int, string) {
		return func(pins []string) []string {
			pins, _ = shared.PinsReordered(pins, r.PostForm["space"], more.known)
			return pins
		}, 0, ""
	})
}

// changeSpacePins: a change of the pinned spaces of the session's user, never of
// a name the form gives, in their watch file: made by what change gives for what
// edit mode offers them, or refused with its status and why. shown: the spaces
// ticked there, pinned in the same write while they never chose (shared.PinsBegun). The
// answer is what the pins change of the sidebar at the view it is on (at, its
// path): the template pinned_lines. Who may not watch (no one, a visitor) gets a
// 404; 500 when their file can't be read or written, or they never chose and
// some spaces can't be read, as one of those may have a line that shown lacks:
// it is left as it is.
func (sv *Server) changeSpacePins(w http.ResponseWriter, r *http.Request, change func(*moreMenu) (func([]string) []string, int, string)) {
	user := userOf(r)
	if !sv.wk.Shared.MayWatch(user) {
		http.NotFound(w, r)
		return
	}
	if !formRead(w, r) {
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
	more := sv.spacesOf(rq, module, viewed).More
	pinned, status, why := change(more)
	if pinned == nil {
		pinRefused(w, status, why)
		return
	}
	unsure, untold := false, sv.wk.Access.PlacesTold(user) != nil
	if !sv.wk.Shared.ChangeWatches(user.Name, func(wt *shared.Watched) bool {
		chosen := wt.Pins != nil
		if unsure = untold && !chosen; unsure {
			return false
		}
		now := pinned(shared.PinsBegun(wt.Pins, chosen, r.PostForm["shown"], more.known))
		if slices.Equal(now, wt.Pins) && (chosen || now == nil) { // nil: an order of nothing chooses nothing
			return false
		}
		wt.Pins = now
		return true
	}) || unsure {
		pinRefused(w, http.StatusInternalServerError, map[bool]string{true: pinSpacesUnread, false: pinUnwritten}[unsure])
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

// pinNoSpace: the one answer for every name edit mode doesn't offer: no space's,
// one the asker isn't in, another user's private one, a closed or archived one.
const pinNoSpace = "There is no such space in your list."

// pinUnwritten, pinSpacesUnread: why a change of the pinned spaces wasn't kept.
const (
	pinUnwritten = "Not saved: the file this wiki keeps your pins in couldn't be read, or couldn't be saved. " +
		"Tell whoever runs this wiki: its log says why."
	pinSpacesUnread = "Not saved: some spaces can't be read now, so which of yours have a line isn't known. " +
		"Tell whoever runs this wiki."
)
