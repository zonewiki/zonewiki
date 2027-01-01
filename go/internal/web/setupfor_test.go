package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The question the setup form asks, and what it says where it has no answer.
const (
	setupForAsks   = "Who is this wiki for?"
	setupForChoose = "Choose who this wiki is for."
	setupForNobody = "members = \n"
	setupForFirst  = "members = everyone:writes, admins:owns\n"
)

// setupForWiki: a wiki without users as its first start leaves it (without
// the list ConfigWiki gives the main space, and its line in the log), with files (by their path in
// its folder) in it.
func setupForWiki(t *testing.T, files map[string]string) *wiki.Wiki {
	t.Helper()
	wk, _ := wikitest.ConfigWiki(t, "")
	wk.SessionKey = []byte(strings.Repeat("k", 64))
	if err := errors.Join(os.Remove(wk.Store.StatePath(people.SpaceFilesDir, place.MainSpaceFile)), os.Remove(wk.Store.StatePath(people.SpacesLogName))); err != nil {
		t.Fatal(err)
	}
	for rel, text := range files {
		setupForPut(t, wk, rel, text)
	}
	return wk
}

// setupForPut: text in the wiki's file rel, as a hand puts it.
func setupForPut(t *testing.T, wk *wiki.Wiki, rel, text string) {
	t.Helper()
	at := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setupForList: what the main space's list holds, "" where it isn't there.
func setupForList(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(people.SpaceFileName(place.MainSpaceFile))))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// setupForForm: alice's form, with answer ("" for none).
func setupForForm(answer string) url.Values {
	form := url.Values{"username": {"alice"}, "password": {"alice-pw-1"}, "again": {"alice-pw-1"}}
	if answer != "" {
		form.Set("for", answer)
	}
	return form
}

// The form asks who a new wiki is for, neither answer chosen; each names the
// wiki with its list of the main space. Without an answer, or with one the
// form doesn't have, it comes back with what is missing, read with the
// question, and nothing is written.
func TestSetupAsksWhoTheWikiIsFor(t *testing.T) {
	t.Parallel()
	for answer, list := range map[string]string{"me": setupForNobody, "others": setupForFirst, "": "", "everyone": ""} {
		wk := setupForWiki(t, nil)
		if body := setupSend(t, web(wk), nil).Body.String(); !strings.Contains(body, setupForAsks) || strings.Contains(body, " checked") || strings.Contains(body, "setup-for-error") {
			t.Fatalf("the form as it opens: %s", body)
		}
		w := setupSend(t, web(wk), setupForForm(answer))
		if got := setupForList(t, wk); got != list {
			t.Errorf("%q: the main space's list %q, want %q", answer, got, list)
		}
		if named := wk.Store.Settings().Users["alice"] != nil; named != (list != "") {
			t.Errorf("%q: alice a user: %v", answer, named)
		}
		if list != "" {
			if w.Code != http.StatusSeeOther || wk.Store.Settings().NobodyInMain() != (answer == "me") {
				t.Errorf("%q: %d, nobody in the main space: %v", answer, w.Code, wk.Store.Settings().NobodyInMain())
			}
			continue
		}
		body := w.Body.String()
		if w.Code != http.StatusBadRequest || !strings.Contains(body, `aria-describedby="setup-for-error"`) ||
			!strings.Contains(body, `id="setup-for-error" role="alert">`+setupForChoose) || strings.Count(body, setupForChoose) != 1 {
			t.Errorf("%q: %d %s", answer, w.Code, body)
		}
	}
}

// A form that comes back for its password keeps the answer its sender chose.
func TestSetupKeepsTheAnswerOfAFormThatComesBack(t *testing.T) {
	t.Parallel()
	form := setupForForm("me")
	form.Set("again", "another-pw")
	body := setupSend(t, web(setupForWiki(t, nil)), form).Body.String()
	if !strings.Contains(body, `value="me" checked`) || strings.Contains(body, `value="others" checked`) || !strings.Contains(body, "The passwords differ.") {
		t.Errorf("%s", body)
	}
	form.Set("for", "them") // not an answer the form has, so it isn't held
	if body = setupSend(t, web(setupForWiki(t, map[string]string{"main/plans.md": "# Plans\n"})), form).Body.String(); strings.Contains(body, `name="for"`) {
		t.Errorf("an answer the form doesn't know: %s", body)
	}
}

// Where the wiki isn't new, or is open to visitors, the form asks nothing
// and says nothing of why, and names the wiki as it is, its list left. An
// answer sent all the same is never dropped: the form comes back without
// saying what is there, in one sentence for both answers, and nothing is
// written.
func TestSetupAsksNothingWhereTheWikiIsNotNew(t *testing.T) {
	own := people.SpaceFileName(place.MainSpaceFile)
	for name, c := range map[string]struct {
		files  map[string]string
		public bool
		list   string // after a naming without an answer
	}{
		"a page":   {map[string]string{"main/plans.md": "# Plans\n"}, false, setupForFirst},
		"a list":   {map[string]string{own: "members = admins:owns\n"}, false, "members = admins:owns\n"},
		"imported": {map[string]string{".zone/imported": "x\n"}, false, setupForFirst},
		"public":   {nil, true, setupForFirst},
	} {
		wk := setupForWiki(t, c.files)
		if c.public {
			wikitest.Set(t, &wk.Store.Cfg.Public, "main")
		}
		opened, was := setupSend(t, web(wk), nil), setupForList(t, wk)
		if opened.Code != http.StatusOK || !strings.Contains(opened.Body.String(), `name="again"`) {
			t.Fatalf("%s: %d %s", name, opened.Code, opened.Body)
		}
		said := map[string]bool{}
		for _, answer := range []string{"me", "others"} {
			w := setupSend(t, web(wk), setupForForm(answer))
			body := w.Body.String()
			if w.Code != http.StatusBadRequest || !strings.Contains(body, `<p class="login-error">Your choice of who this wiki is for couldn&#39;t be kept`) {
				t.Errorf("%s, %s: %d %s", name, answer, w.Code, body)
			}
			if wk.Store.Settings().Users != nil || setupForList(t, wk) != was {
				t.Errorf("%s, %s: written: %q", name, answer, setupForList(t, wk))
			}
			said[body] = true
		}
		if w := setupSend(t, web(wk), setupForForm("everyone")); w.Code != http.StatusBadRequest || wk.Store.Settings().Users != nil ||
			!strings.Contains(w.Body.String(), `<p class="login-error">`+setupForChoose) {
			t.Errorf("%s, an answer the form doesn't have: %d %s", name, w.Code, w.Body)
		}
		if len(said) != 1 {
			t.Errorf("%s: the two answers are told apart", name)
		}
		for body := range said {
			for _, page := range []string{body, opened.Body.String()} {
				for _, hint := range []string{setupForAsks, "plans", ".zone", "imported", "PUBLIC", wk.Store.Cfg.Data} {
					if strings.Contains(page, hint) {
						t.Errorf("%s: the form says %q: %s", name, hint, page)
					}
				}
			}
		}
		var w *httptest.ResponseRecorder
		logged := serverStateStderr(t, func() { w = setupSend(t, web(wk), setupForForm("")) })
		if !strings.Contains(logged, "who the wiki is for isn't asked (/setup): ") {
			t.Errorf("%s: the log doesn't say why it isn't asked: %s", name, logged)
		}
		if w.Code != http.StatusSeeOther || setupForList(t, wk) != c.list {
			t.Errorf("%s: without an answer: %d, the list %q, want %q", name, w.Code, setupForList(t, wk), c.list)
		}
	}
}

// setupForDrawn: alice's form as a browser sends the one drawn in body: what
// she types, with the answer the form itself holds (a hidden field, or a
// chosen one).
func setupForDrawn(body string) url.Values {
	form := setupForForm("")
	for _, m := range regexp.MustCompile(`<input type="(?:hidden|radio)" name="for" value="([^"]*)"( checked)?`).FindAllStringSubmatch(body, -1) {
		if m[2] != "" || strings.Contains(m[0], `"hidden"`) {
			form.Add("for", m[1])
		}
	}
	return form
}

// An answer sent is never dropped, whatever else the form comes back for:
// where the question is gone by then (a page came meanwhile), the form holds
// the answer, and sent again is refused for it aloud. Only then, its sender
// told, does it name the wiki without one.
func TestSetupHoldsAnAnswerWhoseQuestionIsGone(t *testing.T) {
	const format, kept = ".zone/format", "4 unnamed\n"
	for name, c := range map[string]struct {
		field, value   string // what the first send has wrong
		rel, bad, good string // or a file of the wiki, mended after it
		says           string
	}{
		"the passwords differ":          {"again", "another-pw", "", "", "", "The passwords differ."},
		"no user name":                  {"username", "", "", "", "", "Choose a user name"},
		"a naming refused":              {"", "", format, "4 un\n", kept, "be named in the browser now"},
		"a settings file with an error": {"", "", people.ConfigName(), "query-log = maybe\n", "", "see Zonewiki&#39;s log"},
	} {
		for _, answer := range []string{"me", "others"} {
			wk := setupForWiki(t, map[string]string{format: kept})
			sv := web(wk)
			if body := setupSend(t, sv, nil).Body.String(); !strings.Contains(body, setupForAsks) {
				t.Fatalf("%s: not asked: %s", name, body)
			}
			setupForPut(t, wk, "main/plans.md", "# Plans\n")
			form := setupForForm(answer)
			if c.field != "" {
				form.Set(c.field, c.value)
			}
			if c.rel != "" {
				setupForPut(t, wk, c.rel, c.bad)
			}
			w := setupSend(t, sv, form)
			if body := w.Body.String(); w.Code != http.StatusBadRequest || !strings.Contains(body, c.says) || strings.Contains(body, setupForAsks) {
				t.Fatalf("%s, %s: %d %s", name, answer, w.Code, body)
			}
			if c.rel != "" {
				setupForPut(t, wk, c.rel, c.good)
			}
			w = setupSend(t, sv, setupForDrawn(w.Body.String()))
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "Your choice of who this wiki is for couldn&#39;t be kept") ||
				wk.Store.Settings().Users != nil || setupForList(t, wk) != "" {
				t.Errorf("%s, %s, sent again as drawn: %d, the list %q: %s", name, answer, w.Code, setupForList(t, wk), w.Body)
				continue
			}
			if w = setupSend(t, sv, setupForDrawn(w.Body.String())); w.Code != http.StatusSeeOther {
				t.Errorf("%s, %s, sent once told: %d %s", name, answer, w.Code, w.Body)
			}
		}
	}
}

// So does a form that comes back because its user isn't in effect: a host's
// save over the naming, a page come with it.
func TestSetupHoldsTheAnswerOfANamingSavedOver(t *testing.T) {
	wk := setupForWiki(t, nil)
	sv := web(wk)
	saved := wikitest.WriteOverNext(t, wk, func(old, _ string) string {
		setupForPut(t, wk, "main/plans.md", "# Plans\n")
		return old
	})
	w := setupSend(t, sv, setupForForm("me"))
	saved()
	if body := w.Body.String(); w.Code != http.StatusBadRequest || !strings.Contains(body, "send the form again") || strings.Contains(body, setupForAsks) {
		t.Fatalf("%d %s", w.Code, body)
	}
	if w = setupSend(t, sv, setupForDrawn(w.Body.String())); w.Code != http.StatusBadRequest || setupForList(t, wk) != setupForNobody || wk.Store.Settings().Users != nil {
		t.Errorf("sent again as drawn: %d, the list %q: %s", w.Code, setupForList(t, wk), w.Body)
	}
}

// An answer that can't be kept is said at once, not tried a second time:
// what was in the way may be gone by then, and the wiki would be named with
// an answer the log says isn't kept.
func TestSetupTriesARefusedAnswerOnce(t *testing.T) {
	wk := setupForWiki(t, map[string]string{"main/plans.md": "# Plans\n"})
	sv := web(wk)
	logged := serverStateStderr(t, func() { setupSend(t, sv, setupForForm("others")) })
	if n := strings.Count(logged, "the answer who the wiki is for isn't kept (/setup): "); n != 1 {
		t.Errorf("tried %d times: %s", n, logged)
	}
}
