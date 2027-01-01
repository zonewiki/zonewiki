package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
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

// A change that an admin's assistant proposed, from the places that say it
// waits to the page that shows it, and there dismissed, confirmed, and found
// in the guide already; then the guide's change is news to another user.
func TestAProposedChangeIsShownAndAnswered(t *testing.T) {
	const guide = "main/wiki-guide"
	wk, _ := wikitest.ConfigWiki(t, strings.ReplaceAll("[user dana]\nPW\nrole = admin\n[user erin]\nPW\nrole = admin\n[user alice]\nPW\n[user bob]\nPW\n", "PW", "password = "+people.HashPassword("p")))
	storetest.GitOn(t, wk.Store)
	text := "# Guide\n\nOld rule.\n"
	wikitest.LandTexts(t, wk, "erin", "Say it", map[string]*string{guide + ".md": &text})
	if _, err := wk.Spaces.MakeSpaceOnHost("garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	wikitest.LandTexts(t, wk, "alice", "Say it", map[string]*string{layouttest.Space("garden", "AGENTS.md"): &text})
	sv := web(wk)
	mux := http.NewServeMux()
	sv.guideProposalsRoutes(mux)
	shown := func(do func(http.ResponseWriter, *http.Request), who, path string, form url.Values, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		if form != nil {
			r = httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		if do(w, withUser(r, who)); w.Code != want {
			t.Fatalf("%s to %s: %d, want %d: %.300s", path, who, w.Code, want, w.Body)
		}
		return w
	}
	dana := access.AsUser("dana")
	dana.ByToken = true
	for _, c := range []struct{ act, text, done, drawn string }{
		{"dismiss", "# Guide\n\nA rule.", "Dismissed: ", "Old rule."},
		{"confirm", "# Guide\n\nNew rule.", "Confirmed: ", "Old rule."},
		{"confirm", "# Guide\n\nNewer rule.", "The guide read so already: ", "already reads as this change proposes."},
	} {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			_, _, err := wk.Pages.ProposeGuideOp(ph, dana, guide, pages.GuideChange{Summary: "say <how>\u200bnow", Via: "Claude"}, true, func(string) (string, error) { return c.text, nil })
			if err != nil {
				t.Fatal(err)
			}
		})
		if g := sv.guideWaits(sv.newReq(withUser(httptest.NewRequest("GET", "/", nil), "erin")), guide); !g.Waits {
			t.Error("the guide's page doesn't say that a change waits")
		}
		if body := shown(sv.adminWikiPage, "erin", "/admin/wiki", nil, http.StatusOK).Body.String(); !strings.Contains(body, "An assistant proposed a change of this guide") {
			t.Errorf("the Wiki tab doesn't say that a change waits: %s", body)
		}
		if c.done == "The guide read so already: " { // erin writes it herself meanwhile
			wikitest.LandTexts(t, wk, "erin", "Say it alike", map[string]*string{guide + ".md": &c.text})
		}
		body := shown(mux.ServeHTTP, "erin", "/guide-proposals", nil, http.StatusOK).Body.String()
		for _, want := range []string{"<strong>dana</strong>", "say &lt;how&gt;", `<b class="unseen">U&#43;200B</b>now`, "through Claude", c.drawn} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: no %q in %s", c.done, want, body)
			}
		}
		waiting, _, err := wk.Pages.WaitingGuides(access.AsUser("erin"))
		if err != nil || len(waiting) != 1 {
			t.Fatal(waiting, err)
		}
		shown(mux.ServeHTTP, "bob", "/guide-proposals", nil, http.StatusNotFound)
		to := shown(mux.ServeHTTP, "erin", "/guide-proposals/"+c.act, url.Values{"id": {waiting[0].ID}}, http.StatusSeeOther).Header().Get("Location")
		if body := shown(mux.ServeHTTP, "erin", to, nil, http.StatusOK).Body.String(); !strings.Contains(body, c.done) || strings.Contains(body, "say &lt;how&gt;") {
			t.Errorf("after %s: %s", c.done, body)
		}
	}
	broken := wk.Pages.StatePath("guide-proposals/dana/" + guide + ".json")
	if err := os.WriteFile(broken, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if body := shown(mux.ServeHTTP, "erin", "/guide-proposals", nil, http.StatusOK).Body.String(); !strings.Contains(body, "can't be read, so it can only be dismissed") {
		t.Errorf("a change that can't be read isn't said: %s", body)
	}
	shown(mux.ServeHTTP, "erin", "/guide-proposals/dismiss", url.Values{"who": {"dana"}, "page": {guide}}, http.StatusSeeOther)
	if _, err := os.Stat(broken); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dismissed, the change that can't be read is there still: %v", err)
	}
	if body := shown(sv.spacesRoute, "alice", "/spaces", nil, http.StatusOK).Body.String(); !strings.Contains(body, `href="/edit/garden/AGENTS"`) {
		t.Errorf("Manage… of a space leads its owner to no guide: %s", body)
	}
	if v := sv.spaceGuideOf(sv.newReq(withUser(httptest.NewRequest("GET", "/folder/garden", nil), "alice")), "garden"); v == nil || len(v.Pages) != 1 || v.Wiki {
		t.Errorf("the space's folder leads to %+v", v)
	}
	sha := regexp.MustCompile(`data-guide="(\w+@main/wiki-guide)"`)
	rows := func() []string {
		return sha.FindStringSubmatch(shown(sv.updatesPage, "alice", "/updates?rows=1", nil, http.StatusOK).Body.String())
	}
	news := rows()
	if news == nil {
		t.Fatal("the guide's change is no news to alice")
	}
	row := url.Values{"guide": {news[1], "no change named"}}
	if shown(sv.updatesReadRoute, "alice", "/updates/read", row, http.StatusNoContent); rows() != nil {
		t.Error("the guide's change is news still, though marked read")
	}
	if shown(sv.updatesUnreadRoute, "alice", "/updates/unread", row, http.StatusNoContent); rows() == nil {
		t.Error("the guide's change is no news, though marked unread")
	}
	if body := shown(sv.assistantPage, "alice", "/assistant", nil, http.StatusOK).Body.String(); !strings.Contains(body, `<a href="/page/`+guide+`">`) {
		t.Errorf("no way to the guide in %s", body)
	}
}
