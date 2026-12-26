package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// TestEveryPrefCookieIsSetForItsScheme: each declared preference is set
// whole, as the browser takes it: over https under its __Host- name with
// Secure, Path=/ and no Domain, over http under its own; "" clears it.
func TestEveryPrefCookieIsSetForItsScheme(t *testing.T) {
	t.Parallel()
	for _, pref := range prefCookies {
		age, httpOnly := "", "; HttpOnly"
		if pref.maxAge > 0 {
			age = fmt.Sprintf("; Max-Age=%d", pref.maxAge)
		}
		if pref.script {
			httpOnly = ""
		}
		for _, https := range []bool{true, false} {
			name, secure := pref.name, ""
			if https {
				name, secure = "__Host-"+name, "; Secure"
			}
			w := httptest.NewRecorder()
			setPrefCookie(w, https, pref.name, "x")
			setPrefCookie(w, https, pref.name, "")
			set := w.Header()["Set-Cookie"]
			if want := name + "=x; Path=/" + age + httpOnly + secure + "; SameSite=Lax"; set[0] != want {
				t.Errorf("https %v: set as\n%s, want\n%s", https, set[0], want)
			}
			if want := name + "=; Path=/; Max-Age=0; HttpOnly" + secure + "; SameSite=Lax"; set[1] != want {
				t.Errorf("https %v: cleared as\n%s, want\n%s", https, set[1], want)
			}
		}
	}
}

// TestPrefCookiesGoWithTheSession: signing out clears every declared
// preference the browser sent that isn't said to stay, over https under its
// plain name as well, and leaves the others.
func TestPrefCookiesGoWithTheSession(t *testing.T) {
	t.Parallel()
	for _, https := range []bool{true, false} {
		r := httptest.NewRequest("GET", "/", nil)
		if https {
			r.Header.Set("X-Forwarded-Proto", "https")
		}
		want := []string{sessionCookieName(r)}
		for _, pref := range prefCookies {
			r.AddCookie(&http.Cookie{Name: pref.name, Value: "x"})
			r.AddCookie(&http.Cookie{Name: "__Host-" + pref.name, Value: "x"})
			if !pref.stays {
				want = append(want, pref.name)
				if https {
					want = append(want, "__Host-"+pref.name)
				}
			}
		}
		w := httptest.NewRecorder()
		clearSession(w, r)
		var cleared []string
		for _, c := range w.Result().Cookies() {
			cleared = append(cleared, c.Name)
			if c.MaxAge >= 0 || c.Path != "/" || c.Secure != https {
				t.Errorf("https %v: %s isn't cleared as it was set: %s", https, c.Name, c.Raw)
			}
		}
		slices.Sort(cleared)
		slices.Sort(want)
		if !slices.Equal(cleared, want) {
			t.Errorf("https %v: cleared %s, want %s", https, strings.Join(cleared, " "), strings.Join(want, " "))
		}
	}
}
