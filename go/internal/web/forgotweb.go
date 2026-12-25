// Forgot your password (/password/forgot, docs/spec/users.md, Forgot your
// password): the form that takes a name or mail address, and what it says
// back, the same whoever it names and in the same time: the link is made
// and mailed after the answer (spaces' forgot.go).

package web

import (
	"net/http"
	"zonewiki/internal/oplog"
	"zonewiki/internal/spaces"
)

// Reset links mailed, at most: a user's a day, so someone typing a user's
// name gets them a fresh link at most so often, and the wiki's an hour, so
// the form is no relay for the mail server (countMail, with the
// confirmation links). Per client: resetsPerClient (internal/wiki/wiki.go).
const (
	resetsPerUserDay  = 3
	resetsPerWikiHour = 50
)

// forgotView: the page (forgot.html).
type forgotView struct {
	view
	Sent bool // the form was sent: the one answer
}

func (sv *Server) forgotRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /password/forgot", sv.forgotRoute)
	mux.HandleFunc("POST /password/forgot", sv.forgotRoute)
}

// forgotRoute: GET /password/forgot shows the form; POST answers the same
// whatever was typed, and hands it to mailReset, which runs after.
func (sv *Server) forgotRoute(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if !sv.wk.Spaces.ResetByMailOn(s) {
		http.NotFound(w, r)
		return
	}
	if _, ok, _, err := sv.signedIn(s, r); err != nil {
		sessionUntold(w)
		return
	} else if ok {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	v := &forgotView{}
	if r.Method == http.MethodPost {
		if !formRead(w, r) { // asks for no one: not counted
			return
		}
		// Counted for every ask read, whoever it names, before anything is
		// looked up: the answer and its time are the same either way.
		v.Sent = true
		if sv.wk.Spaces.ResetsByClient.Take(sv.wk.Spaces, sv.clientKey(r)) {
			go sv.mailReset(r.PostFormValue("who"))
		}
	}
	sv.page(w, sv.newReq(r), http.StatusOK, "forgot.html", "Forgot your password", shell{noActions: true}, v)
}

// mailReset mails a reset link to the user typed names, if they may have
// one (ResetTarget) under the settings in effect and the limits allow; else
// it does nothing, which only the log says.
func (sv *Server) mailReset(typed string) {
	s := sv.wk.Store.Settings()
	u := spaces.ResetTarget(s, typed)
	if u == nil {
		return
	}
	ok, err := sv.countMail("reset", u.Name, resetsPerUserDay, resetsPerWikiHour)
	switch {
	case err != nil:
		oplog.Logf("counting the reset links mailed: %v", err)
	case !ok:
		oplog.Logf("no reset link mailed to %s: too many were sent lately", u.Name)
	default:
		if err := sv.wk.Spaces.MailReset(s, u); err != nil {
			oplog.Logf("reset link mailed to %s: %v", u.Name, err)
		}
	}
}
