package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// A link made at an address of this computer alone (localhost, a loopback
// address) says so beside it, with the way to the manual's page on opening
// the wiki to other devices, an invite's and a reset's alike; one with
// another host says nothing, also where base-url names it.
func TestALinkToThisComputerSaysSo(t *testing.T) {
	t.Parallel()
	const says = `<a href="/help/self-hosting#reaching-it-from-other-devices">`
	for _, c := range []struct {
		host, base string
		here       bool
	}{
		{"localhost:5080", "", true},
		{"LocalHost", "", true},
		{"wiki.localhost:5080", "", true},
		{"127.0.0.1:5080", "", true},
		{"127.1.2.3", "", true},
		{"[::1]:5080", "", true},
		{"[::ffff:127.0.0.1]:5080", "", true},
		{"192.168.1.20:5080", "", false},
		{"localhost.example.org", "", false},
		{"nas.local", "", false},
		{"localhost:5080", "https://wiki.example.org", false},
		{"wiki.example.org", "http://localhost:5080", true},
	} {
		wk := oneSetWiki(t)
		wikitest.Set(t, &wk.Store.Settings().BaseURL, c.base)
		for kind, name := range map[string]string{"invite": "eve", "reset": "alice"} {
			r := httptest.NewRequest("POST", "/admin/users", nil)
			r.Host = c.host
			w := httptest.NewRecorder()
			web(wk).linkRoute(w, withUser(r, "bob"), kind, name, people.RoleEditor)
			body := w.Body.String()
			if w.Code != http.StatusOK || !strings.Contains(body, "/welcome/") {
				t.Fatalf("%s at %s: %d\n%s", kind, c.host, w.Code, body)
			}
			if strings.Contains(body, says) != c.here {
				t.Errorf("%s at %s, base-url %q: says it is for this computer %v, want %v", kind, c.host, c.base, !c.here, c.here)
			}
		}
	}
}
