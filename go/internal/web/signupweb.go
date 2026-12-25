// The sign-up page (/signup, docs/spec/users.md, Sign-up): the form that
// takes a mail address, and what it says back, the same whatever the
// address; the mail and the account are spaces' signup.go's.

package web

import (
	"errors"
	"net/http"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/spaces"
)

// signupView: the sign-up page (signup.html).
type signupView struct {
	view
	Email, Error string
	Sent         bool // the mail went out: check your inbox
	Domains      []string
}

func (sv *Server) signupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /signup", sv.signupRoute)
	mux.HandleFunc("POST /signup", sv.signupRoute)
}

// signupRoute: GET /signup shows the form, POST /signup mails the link.
func (sv *Server) signupRoute(w http.ResponseWriter, r *http.Request) {
	s := sv.wk.Store.Settings()
	if !sv.wk.Spaces.SignupOn(s) {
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
	v := &signupView{Domains: s.SignupDomains}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		v.Email = strings.TrimSpace(r.PostFormValue("email"))
		if local, domain, ok := strings.Cut(v.Email, "@"); ok {
			v.Email = local + "@" + strings.ToLower(domain)
		}
		switch {
		case !people.ValidEmail(v.Email):
			v.Error, status = "That isn't a mail address. Write it as name@example.org.", http.StatusBadRequest
		case !spaces.DomainAllowed(s, v.Email):
			v.Error, status = "This wiki takes sign-ups only with an address at "+spaces.OrList(s.SignupDomains)+".",
				http.StatusBadRequest
		case !sv.wk.Spaces.SignupsByClient.Take(sv.wk.Spaces, sv.clientKey(r)) || !sv.wk.Spaces.SignupsInAll.Take(sv.wk.Spaces, ""):
			v.Error, status = "Too many sign-ups in the last hour: try again later.", http.StatusTooManyRequests
		default:
			if err := sv.wk.Spaces.MailSignup(s, v.Email); err != nil {
				oplog.Logf("sign-up mail to %s: %v", v.Email, err)
				v.Error, status = "Zonewiki couldn't send the mail: try again later.", http.StatusBadGateway
				if errors.Is(err, spaces.ErrTooManySignups) {
					v.Error, status = "Too many sign-ups are waiting: try again later.", http.StatusTooManyRequests
				}
				break
			}
			v.Sent = true
		}
	}
	sv.page(w, sv.newReq(r), status, "signup.html", "Sign up", shell{noActions: true}, v)
}
