package web

import (
	"net/http"
	"slices"
	"zonewiki/internal/shared"
)

// prefCookie: a preference this browser keeps in a cookie. Left at its zero
// it is the careful one: for the browser's session, out of its scripts'
// reach, and forgotten with the user's session.
type prefCookie struct {
	name   string // before hostCookieName
	maxAge int    // seconds kept, 0 until the browser is closed
	script bool   // the browser's script writes it too (setPreference, js/util.js), so not HttpOnly
	stays  bool   // left as a session ends or begins: it names no space and no one
}

const prefYear = 365 * 24 * 3600

// prefCookies: every preference cookie, what each holds at its name's own
// comment; the server sets, and names to the script, no other (prefNamed).
var prefCookies = []prefCookie{
	{name: tasksPlaceCookie},
	{name: recentSpacesCookie, maxAge: prefYear},
	{name: themeCookie, maxAge: prefYear, stays: true},
	{name: sharingCookie, maxAge: prefYear, script: true, stays: true}, // cleared, it would turn sharing mode off on a shared screen
	{name: navCookie, maxAge: prefYear, script: true, stays: true},
	{name: foldCookie, maxAge: prefYear, script: true, stays: true},
}

// prefNamed: the preference cookie called name; one not in prefCookies
// panics, as nothing would clear it when its user signs out.
func prefNamed(name string) prefCookie {
	return prefCookies[slices.IndexFunc(prefCookies, func(p prefCookie) bool { return p.name == name })]
}

// prefCookieName: what the preference cookie name, one the browser's script
// writes, is called (hostCookieName) for the request rq was made of
// (newReq); the plain name for one made without.
func prefCookieName(rq *shared.Req, name string) string {
	return cookieNameFor(rq.Asked != nil && rq.Asked.HTTPS, prefNamed(name).name)
}

// setPrefCookie: keeps value in the preference cookie name (prefNamed), ""
// clears it. A browser drops a __Host- cookie without Secure or Path=/ and
// says nothing, so every preference the server sets goes through here.
func setPrefCookie(w http.ResponseWriter, https bool, name, value string) {
	pref := prefNamed(name)
	name = cookieNameFor(https, name)
	if value == "" {
		clearCookie(w, https, name)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: pref.maxAge,
		HttpOnly: !pref.script, Secure: https, SameSite: http.SameSiteLaxMode})
}

// clearCookie: tells the browser to drop the cookie called name in full.
func clearCookie(w http.ResponseWriter, https bool, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: https, SameSite: http.SameSiteLaxMode})
}

// forgetRemembered: clears the preferences that don't stay, as a session
// ends or begins: they name spaces, which the next person on the browser
// may not be in. Only a cookie the request has is cleared; over https the
// plain names too, left from before the cookies were named for the scheme.
func forgetRemembered(w http.ResponseWriter, r *http.Request) {
	for _, pref := range prefCookies {
		for _, name := range slices.Compact([]string{hostCookieName(r, pref.name), pref.name}) {
			if _, err := r.Cookie(name); err == nil && !pref.stays {
				clearCookie(w, isHTTPS(r), name)
			}
		}
	}
}
