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
	post := func(route http.HandlerFunc, space, path string, form url.Values) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://wiki.local/spaces/"+space+"/"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("space", space)
		w := httptest.NewRecorder()
		route(w, withUser(r, "alice"))
		return w
	}
	_, unlockPages := wk.Shared.LockPages()
	m := confirmed.FindStringSubmatch(post(sv.spaceEndRoute, "barn", "end", url.Values{}).Body.String())
	ended := m != nil && post(sv.spaceEndRoute, "barn", "end", url.Values{"confirmed": {m[1]}}).Code == http.StatusSeeOther
	unlockPages()
	if !ended {
		t.Fatal("the barn isn't ended")
	}
	for _, c := range []struct {
		space, path string
		form        url.Values
		route       http.HandlerFunc
		op          func() error
	}{
		{"garden", "members", url.Values{"members": {"alice:owns"}}, sv.spaceMembersRoute, func() error {
			return wk.Spaces.SpaceMembersOp(alice, "garden", []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, "")
		}},
		{"yard", "end", url.Values{}, sv.spaceEndRoute, func() error {
			_, err := wk.Spaces.EndSpaceOp(alice, "yard", "", "", "", "", false)
			return err
		}},
		{"shed", "make-private", url.Values{}, sv.spaceMakePrivateRoute, func() error { return wk.Spaces.MakePrivateOp(alice, "shed", "") }},
		{"barn", "restore", url.Values{}, sv.spaceRestoreRoute, func() error { return wk.Spaces.RestoreSpaceOp(alice, "barn", "") }},
	} {
		_, unlockPages := wk.Shared.LockPages()
		w := post(c.route, c.space, c.path, c.form)
		var ask *shared.AskError
		err := c.op()
		unlockPages()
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
