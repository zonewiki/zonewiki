// Invite and reset links in the browser (docs/spec/users.md, Invite and
// reset links): the Users tab's open links, the routes that make and revoke
// one, and the welcome page a link opens (/welcome/<token>), on the links
// spaces' links.go keeps.

package web

import (
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
)

// linkRow: an open link as the Users tab lists it.
type linkRow struct {
	User, Kind, Role, By, Expires string
	Mailed                        bool // a reset the user asked for by mail
}

// openLinks: the open links an admin made, for the Users tab, by name
// (sign-ups' are no one's to revoke: they expire within a day); unread:
// they can't be read, so which are open isn't known.
func (sv *Server) openLinks() (rows []linkRow, unread bool) {
	links, err := sv.wk.Spaces.ReadLinks()
	if err != nil {
		oplog.Logf("the Users tab lists no open links: %v", err)
		return nil, true
	}
	links = slices.DeleteFunc(links, func(l spaces.WelcomeLink) bool {
		return l.Kind == "signup" || !spaces.LinkHolds(sv.wk.Store.Settings(), l)
	})
	sort.Slice(links, func(i, j int) bool { return links[i].User < links[j].User })
	for _, l := range links {
		rows = append(rows, linkRow{User: l.User, Kind: l.Kind, Role: l.Role, By: l.By, Mailed: l.Mailed,
			Expires: l.Expires.In(sv.wk.Store.Zone()).Format("2 Jan 2006 15:04")})
	}
	return rows, false
}

// The Users tab's link routes (admins only: adminOnly).

// inviteRoute: POST /admin/users/invite, name and role: the Users tab with the
// link, shown once.
func (sv *Server) inviteRoute(w http.ResponseWriter, r *http.Request) {
	sv.linkRoute(w, r, "invite", r.PostFormValue("name"), r.PostFormValue("role"))
}

// resetRoute: POST /admin/users/{name}/reset.
func (sv *Server) resetRoute(w http.ResponseWriter, r *http.Request) {
	if sv.targetUser(w, r) == nil {
		return
	}
	sv.linkRoute(w, r, "reset", r.PathValue("name"), "")
}

func (sv *Server) linkRoute(w http.ResponseWriter, r *http.Request, kind, name, role string) {
	if !sv.wk.Spaces.MayMakeLink(userOf(r).Name) {
		sv.showUsers(w, r, http.StatusTooManyRequests, "", fmt.Sprintf("You made %d links in the last hour: "+
			"try again later.", spaces.LinksPerHour))
		return
	}
	var token string
	err := sv.wk.Spaces.WhileAdmin(userOf(r), func() (err error) {
		token, err = sv.wk.Spaces.MakeLink(sv.wk.Store.Settings(), kind, name, role, userOf(r).Name)
		return err
	})
	if !sv.adminMade(w, r, func(w http.ResponseWriter, r *http.Request, err error) {
		sv.showUsers(w, r, http.StatusConflict, "", "not made: "+sv.withoutDataPath(err))
	}, err) {
		return
	}
	var v *usersView
	if !sv.wk.Spaces.ForAdmin(userOf(r), func() { v = sv.usersData(r) }) { // as showUsers
		http.NotFound(w, r)
		return
	}
	v.Link, v.LinkUser, v.LinkKind = spaces.LinkURL(siteURL(sv.wk.Store.Settings().BaseURL, r, ""), token), name, kind
	v.LinkHere = thisComputerOnly(v.Link)
	sv.page(w, sv.newReq(r), http.StatusOK, "users.html", "Admin · Users", shell{}, v)
}

// thisComputerOnly: the address link leads to the computer it is opened
// on, whichever that is (localhost, a loopback address), so it is no use
// on another.
func thisComputerOnly(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && ip.IsLoopback()
}

// revokeRoute: POST /admin/users/{name}/revoke, name's open link.
func (sv *Server) revokeRoute(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	found := false
	err := sv.wk.Spaces.WhileAdmin(userOf(r), func() (err error) {
		found, err = sv.wk.Spaces.RevokeLink(name)
		return err
	})
	if !sv.adminMade(w, r, serverError, err) {
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/admin/users?done=revoke&user="+name, http.StatusSeeOther)
}

// The welcome page: /welcome/<token>, signed out. Opening it changes
// nothing (mail scanners and chat previews open links); only its form
// uses the link.

// welcomeView: the welcome page (welcome.html).
type welcomeView struct {
	view
	User, Kind, Error string
	Email             string // a sign-up's address
	Dead              bool   // the link doesn't work
	Unread            bool   // the links can't be read: whether it works isn't known
	Waiting           bool   // a sign-up done, waiting for an admin's approval
	ShareLinks        bool   // the wiki has share links, for the words on what a reset ends
}

// welcomeLink: the link token opens, nil if none does, which counts as a
// wrong try of the client key's (wait: how long it must wait, unchecked).
// unread: the links can't be read, so no one knows; no try is counted.
func (sv *Server) welcomeLink(key, token string) (link *spaces.WelcomeLink, wait time.Duration, unread error) {
	s := sv.wk.Store.Settings() // the one set it asks: a change may take effect under it
	ok, wait := sv.welcomeThrottle.TryTold(sv.wk.Store, key, "", func() store.TryOutcome {
		link, unread = sv.wk.Spaces.FindLink(token)
		switch {
		case unread != nil:
			return store.TryNeither
		case link == nil, link.Kind == "signup" && !sv.wk.Spaces.SignupOn(s):
			return store.TryWrong
		}
		return store.TryRight
	})
	if !ok {
		link = nil
	}
	return link, wait, unread
}

//zone:complex 19
func (sv *Server) welcomeRoute(w http.ResponseWriter, r *http.Request) {
	// The address holds the token: no other site is told it (every page's
	// Referrer-Policy: same-origin, contentPolicy). Not no-referrer: under
	// it a browser sends the form with "Origin: null", which the Origin
	// check refuses, and the link wouldn't work.
	rq, key := sv.newReq(r), sv.clientKey(r)
	dead := func(status int, msg string) {
		sv.page(w, rq, status, "welcome.html", "Link", shell{noActions: true}, &welcomeView{Dead: true, Error: msg})
	}
	link, wait, unread := sv.welcomeLink(key, r.PathValue("token"))
	if wait > 0 {
		dead(http.StatusTooManyRequests, waitMessage(wait))
		return
	}
	if unread != nil { // the same for every link, one that works or not
		oplog.Logf("whether a welcome link works can't be told: %v", unread)
		sv.page(w, rq, http.StatusServiceUnavailable, "welcome.html", "Link", shell{noActions: true}, &welcomeView{Unread: true})
		return
	}
	if link == nil {
		dead(http.StatusNotFound, "")
		return
	}
	v, status := &welcomeView{User: link.User, Kind: link.Kind, Email: link.Email, ShareLinks: sv.wk.Store.Cfg.ShareLinks}, http.StatusOK
	if r.Method == http.MethodPost {
		password := r.PostFormValue("password")
		if link.Kind == "signup" {
			v.User = strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
		}
		switch {
		case link.Kind == "signup" && v.User == "":
			v.Error = "Choose a user name."
		case utf8.RuneCountInString(password) < people.PasswordMin:
			v.Error = "Choose a password of at least 8 characters."
		case password != r.PostFormValue("again"):
			v.Error = "The passwords differ."
		case link.Kind == "signup":
			// A name refused (taken, or none) counts as a wrong try, under
			// the link and apart from its own check, which a link that
			// works passes: else one sign-up link tried every name, as
			// fast as the form is sent, to learn which are taken.
			var hash string
			var pending bool
			var err error
			_, wait := sv.welcomeThrottle.Try(sv.wk.Store, key, "names "+link.Hash, func() bool {
				hash, pending, err = sv.wk.Spaces.UseSignup(link, v.User, password)
				return err == nil
			})
			if wait > 0 {
				v.Error, status = waitMessage(wait), http.StatusTooManyRequests
				break
			}
			if err != nil {
				v.Error = sv.withoutDataPath(err)
				break
			}
			if pending {
				v.Waiting = true
				break
			}
			sv.setSessionHash(w, r, v.User, hash)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		default:
			hash, err := sv.wk.Spaces.UseLink(link, password)
			if err != nil {
				v.Error = sv.withoutDataPath(err)
				break
			}
			sv.setSessionHash(w, r, link.User, hash)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	title := "Welcome"
	switch link.Kind {
	case "reset":
		title = "New password"
	case "signup":
		title = "Sign up"
	}
	sv.page(w, rq, status, "welcome.html", title, shell{noActions: true}, v)
}
