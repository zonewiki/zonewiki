package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// A pin route (a list's, a space's), a list's unassigned tasks in My tasks, the list's follow and the editor's switch each answer a body over the server's limit (one sent without
// its length, which only the read finds too long) 413, as a route under
// writesPages does, never as a form without its fields.
func TestAPinRouteAnswersABodyTooLarge413(t *testing.T) {
	t.Parallel()
	sv := web(wikitest.New(t, nil))
	for name, h := range map[string]http.HandlerFunc{"pin-list": sv.pinListRoute, "pin-order": sv.pinOrderRoute, "mine-unassigned": sv.mineUnassignedRoute,
		"follow-list": sv.followListRoute, "editor-choice": sv.editorChoiceRoute, "pin-space": sv.pinSpaceRoute, "pin-space-order": sv.pinSpaceOrderRoute} {
		w := httptest.NewRecorder()
		r := withUser(httptest.NewRequest("POST", "/tasks/"+name, strings.NewReader("pin=1&list="+strings.Repeat("x", 100))), "alice")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Body = http.MaxBytesReader(w, r.Body, 10)
		h(w, r)
		if w.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s: %d %q", name, w.Code, w.Body.String())
		}
	}
}
