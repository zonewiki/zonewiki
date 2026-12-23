// The Appearance settings (/appearance; Light and dark in
// docs/spec/rendering.md): whether this browser shows Zonewiki light or
// dark, or as its device. The choice is a cookie of the browser's, so the
// server draws each page in it and no script has to change one.

package web

import (
	"html/template"
	"net/http"
	"zonewiki/internal/shared"
)

func (sv *Server) appearanceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /appearance", sv.appearancePage)
	mux.HandleFunc("POST /appearance", sv.chooseTheme)
}

// themeCookie: light or dark, chosen for this browser; none, or any other
// value, is as the device. It says nothing of who uses the browser, so
// signing out leaves it and the login page follows it.
const themeCookie = "zone-theme"

// knownTheme: value where it is a theme to choose, else "", as the device.
func knownTheme(value string) string {
	if value == "light" || value == "dark" {
		return value
	}
	return ""
}

// chosenTheme: the theme the browser of the request chose (knownTheme).
func chosenTheme(rq *shared.Req) string {
	if rq.Asked == nil {
		return ""
	}
	value, _ := rq.Asked.Cookie(themeCookie)
	return knownTheme(value)
}

// themeMedia: the media the light and the dark stylesheets are linked for
// under theme; "" for dark: not at all. Paper is always light.
func themeMedia(theme string) (light, dark string) {
	switch theme {
	case "light":
		return "all", ""
	case "dark":
		return "print", "screen"
	}
	return "print, (prefers-color-scheme: light)", "screen and (prefers-color-scheme: dark)"
}

// appearanceView: the page (appearance.html).
type appearanceView struct {
	view
	BreadcrumbHTML template.HTML
	Choices        []themeChoice
}

// themeChoice: one of the page's three buttons.
type themeChoice struct {
	Value, Label string
	On           bool // the one in effect
}

func (sv *Server) appearancePage(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	v := &appearanceView{BreadcrumbHTML: sv.breadcrumb(rq, sv.settingsCrumb(rq, "Appearance"), "", false, "", "")}
	for _, c := range []themeChoice{{Value: "", Label: "Automatic"}, {Value: "light", Label: "Light"}, {Value: "dark", Label: "Dark"}} {
		c.On = c.Value == chosenTheme(rq)
		v.Choices = append(v.Choices, c)
	}
	sv.page(w, rq, http.StatusOK, "appearance.html", "Appearance", shell{settings: "appearance"}, v)
}

// chooseTheme: POST /appearance, theme= light or dark; anything else is
// Automatic, which clears the cookie.
func (sv *Server) chooseTheme(w http.ResponseWriter, r *http.Request) {
	c := &http.Cookie{Name: hostCookieName(r, themeCookie), Value: knownTheme(r.PostFormValue("theme")), Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: isHTTPS(r), SameSite: http.SameSiteLaxMode}
	if c.Value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
	http.Redirect(w, r, "/appearance", http.StatusSeeOther)
}
