// Invite and reset links in the browser (docs/spec/users.md, Invite and
// reset links): the Users tab's open links, the routes that make and revoke
// one, and the welcome page a link opens (/welcome/<token>), on the links
// links.go keeps.
package main

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// linkRow: an open link as the Users tab lists it.
type linkRow struct {
	User, Kind, Role, By, Expires string
}

// openLinks: the open links an admin made, for the Users tab, by name
// (sign-ups' are no one's to revoke: they expire within a day).
func (wk *Wiki) openLinks() []linkRow {
	links, err := wk.readLinks()
	if err != nil {
		logf("%v", err)
	}
	links = slices.DeleteFunc(links, func(l welcomeLink) bool { return l.Kind == "signup" || !madeByAdmin(wk.settings(), l) })
	sort.Slice(links, func(i, j int) bool { return links[i].User < links[j].User })
	var rows []linkRow
	for _, l := range links {
		rows = append(rows, linkRow{User: l.User, Kind: l.Kind, Role: l.Role, By: l.By,
			Expires: l.Expires.In(wk.zone()).Format("2 Jan 2006 15:04")})
	}
	return rows
}

// The Users tab's link routes (admins only: adminOnly).

// inviteRoute: POST /admin/users/invite, name and role: the Users tab with the
// link, shown once.
func (wk *Wiki) inviteRoute(w http.ResponseWriter, r *http.Request) {
	wk.linkRoute(w, r, "invite", r.PostFormValue("name"), r.PostFormValue("role"))
}

// resetRoute: POST /admin/users/{name}/reset.
func (wk *Wiki) resetRoute(w http.ResponseWriter, r *http.Request) {
	if wk.targetUser(w, r) == nil {
		return
	}
	wk.linkRoute(w, r, "reset", r.PathValue("name"), "")
}

func (wk *Wiki) linkRoute(w http.ResponseWriter, r *http.Request, kind, name, role string) {
	if !wk.mayMakeLink(userOf(r).Name) {
		wk.showUsers(w, r, http.StatusTooManyRequests, "", fmt.Sprintf("You made %d links in the last hour: "+
			"try again later.", linksPerHour))
		return
	}
	token, err := wk.makeLink(wk.latestSettings(), kind, name, role, userOf(r).Name)
	if err != nil {
		wk.showUsers(w, r, http.StatusConflict, "", "not made: "+err.Error())
		return
	}
	v := wk.usersData(r)
	v.Link, v.LinkUser, v.LinkKind = linkURL(siteURL(wk.settings().BaseURL, r, ""), token), name, kind
	wk.page(w, newReq(r), http.StatusOK, "users.html", "Admin · Users", shell{}, v)
}

// revokeRoute: POST /admin/users/{name}/revoke, name's open link.
func (wk *Wiki) revokeRoute(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	found, err := wk.revokeLink(name)
	if err != nil {
		serverError(w, r, err)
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
	Waiting           bool   // a sign-up done, waiting for an admin's approval
}

func (wk *Wiki) welcomeRoute(w http.ResponseWriter, r *http.Request) {
	// The address holds the token: no other site is told it (every page's
	// Referrer-Policy: same-origin, contentPolicy). Not no-referrer: under
	// it a browser sends the form with "Origin: null", which the Origin
	// check refuses, and the link wouldn't work.
	rq, key := newReq(r), wk.clientKey(r)
	dead := func(status int, msg string) {
		wk.page(w, rq, status, "welcome.html", "Link", shell{noActions: true}, &welcomeView{Dead: true, Error: msg})
	}
	var link *welcomeLink
	ok, wait := wk.welcomeThrottle.try(wk, key, "", func() bool {
		link = wk.findLink(r.PathValue("token"))
		return link != nil && wk.settings().Users != nil && (link.Kind != "signup" || wk.signupOn(wk.settings()))
	})
	if wait > 0 {
		dead(http.StatusTooManyRequests, waitMessage(wait))
		return
	}
	if !ok {
		dead(http.StatusNotFound, "")
		return
	}
	v, status := &welcomeView{User: link.User, Kind: link.Kind, Email: link.Email}, http.StatusOK
	if r.Method == http.MethodPost {
		password := r.PostFormValue("password")
		if link.Kind == "signup" {
			v.User = strings.ToLower(strings.TrimSpace(r.PostFormValue("username")))
		}
		switch {
		case link.Kind == "signup" && v.User == "":
			v.Error = "Choose a user name."
		case utf8.RuneCountInString(password) < passwordMin:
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
			_, wait := wk.welcomeThrottle.try(wk, key, "names "+link.Hash, func() bool {
				hash, pending, err = wk.useSignup(link, v.User, password)
				return err == nil
			})
			if wait > 0 {
				v.Error, status = waitMessage(wait), http.StatusTooManyRequests
				break
			}
			if err != nil {
				v.Error = err.Error()
				break
			}
			if pending {
				v.Waiting = true
				break
			}
			wk.setSessionHash(w, r, v.User, hash)
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		default:
			hash, err := wk.useLink(link, password)
			if err != nil {
				v.Error = err.Error()
				break
			}
			wk.setSessionHash(w, r, link.User, hash)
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
	wk.page(w, rq, status, "welcome.html", title, shell{noActions: true}, v)
}
