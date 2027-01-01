package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// unlockedWriter: a recorder that asks for the page lock as the answer is
// written: held is whether it was held still.
type unlockedWriter struct {
	*httptest.ResponseRecorder
	lock func()
	held bool
}

func (w *unlockedWriter) WriteHeader(status int) {
	got := make(chan bool)
	go func() { w.lock(); close(got) }()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		w.held = true
	}
	w.ResponseRecorder.WriteHeader(status)
}

// A refused Confirm or Dismiss of a guide's change draws every change that
// waits again, which may take seconds: with the page lock let go. One whose
// form can't be read is refused before anything is asked of it.
func TestARefusedGuideProposalIsAnsweredWithoutTheLock(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# Guide\n"})
	wikitest.WithGroups(t, wk, nil, "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	mux := http.NewServeMux()
	web(wk).guideProposalsRoutes(mux)
	for _, act := range []string{"confirm", "dismiss"} {
		r := withUser(httptest.NewRequest("POST", "/guide-proposals/"+act, strings.NewReader(url.Values{"id": {"none"}}.Encode())), "dana")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := &unlockedWriter{ResponseRecorder: httptest.NewRecorder(), lock: func() { wk.Shared.WithPagesLocked(func(shared.PagesHeld) {}) }}
		mux.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no longer waits") || w.held {
			t.Errorf("%s: %d, the lock held: %v, %.200s", act, w.Code, w.held, w.Body)
		}
		r = withUser(httptest.NewRequest("POST", "/guide-proposals/"+act, strings.NewReader("id=%zz")), "dana")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		broken := httptest.NewRecorder()
		if mux.ServeHTTP(broken, r); broken.Code != http.StatusBadRequest {
			t.Errorf("%s with a form that can't be read: %d, %.200s", act, broken.Code, broken.Body)
		}
	}
}
