package web

import (
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The key a space's question page carries (members, End, Make private,
// Restore) is the Digest of the question the page shows, as the op
// returned it: no second read after the op asked, which another owner's
// change could make fit words the page doesn't show.
func TestASpaceQuestionsKeyIsTheDigestOfItsWords(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	alice := access.AsUser("alice")
	for _, name := range []string{"garden", "yard", "shed", "barn"} {
		entries := []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}
		if name == "garden" {
			entries = append(entries, wiki.SpaceEntry{Who: "bob", Role: people.SpaceWrites})
		}
		if _, err := wk.Spaces.MakeSpaceOnHost(name, entries, false); err != nil {
			t.Fatal(err)
		}
	}
	sv := web(wk)
	confirmed := regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
	post := func(ph shared.PagesHeld, route func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request), space, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://wiki.local/spaces/"+space+"/"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("space", space)
		w := httptest.NewRecorder()
		route(ph, w, withUser(r, "alice"))
		return w
	}
	// A route registered without writesPages, called as one that is.
	plain := func(h http.HandlerFunc) func(shared.PagesHeld, http.ResponseWriter, *http.Request) {
		return func(_ shared.PagesHeld, w http.ResponseWriter, r *http.Request) { h(w, r) }
	}
	var m []string
	var ended bool
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		m = confirmed.FindStringSubmatch(post(ph, sv.spaceEndRoute, "barn", "end", url.Values{}).Body.String())
		ended = m != nil && post(ph, sv.spaceEndRoute, "barn", "end", url.Values{"confirmed": {m[1]}}).Code == http.StatusSeeOther
	})
	if !ended {
		t.Fatal("the barn isn't ended")
	}
	for _, c := range []struct {
		space, path string
		form        url.Values
		route       func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request)
		op          func(ph shared.PagesHeld) error
	}{
		{"garden", "members", url.Values{"members": {"alice:owns"}}, plain(sv.spaceMembersRoute), func(shared.PagesHeld) error {
			return wk.Spaces.SpaceMembersOp(alice, "garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, "")
		}},
		{"yard", "end", url.Values{}, sv.spaceEndRoute, func(ph shared.PagesHeld) error {
			_, err := wk.Spaces.EndSpaceOp(ph, alice, "yard", "", "", "", "", false)
			return err
		}},
		{"shed", "make-private", url.Values{}, sv.spaceMakePrivateRoute, func(ph shared.PagesHeld) error { return wk.Spaces.MakePrivateOp(ph, alice, "shed", "") }},
		{"barn", "restore", url.Values{}, plain(sv.spaceRestoreRoute), func(shared.PagesHeld) error { return wk.Spaces.RestoreSpaceOp(alice, "barn", "") }},
	} {
		var w *httptest.ResponseRecorder
		var ask *shared.AskError
		var err error
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			w = post(ph, c.route, c.space, c.path, c.form)
			err = c.op(ph)
		})
		if !errors.As(err, &ask) {
			t.Fatalf("%s asks nothing: %v", c.path, err)
		}
		page := html.UnescapeString(w.Body.String())
		m := confirmed.FindStringSubmatch(page)
		if w.Code != http.StatusOK || m == nil || !strings.Contains(page, ask.Text()) {
			t.Fatalf("%s: %d, the page doesn't ask %q", c.path, w.Code, ask.Text())
		}
		if m[1] != ask.Digest() {
			t.Errorf("%s: the page's key %q, the Digest of its question %q", c.path, m[1], ask.Digest())
		}
	}
}
