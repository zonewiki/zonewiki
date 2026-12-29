package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// newPageUnreadSpaces: brokenPastWeb with a private space of bob's, journal,
// and the files of the spaces named broken given a text that is no space's.
func newPageUnreadSpaces(t *testing.T, broken ...string) (*wiki.Wiki, func(user, method, target string, form url.Values) *httptest.ResponseRecorder) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	wikitest.Rewrite(t, wk.Store.StatePath(people.SpaceFilesDir, "~bob", "journal"), "title = Journal\n")
	for _, name := range broken {
		wikitest.Rewrite(t, wk.Store.StatePath(people.SpaceFilesDir, name), "title = \"broken\n[\n")
	}
	oneSetTakes(wk)
	return wk, do
}

var (
	newPageUnreadIn     = regexp.MustCompile(`name="in" value="([^"]*)"`)
	newPageUnreadChoice = regexp.MustCompile(`<option value="([^"]*)"( selected)?>`)
)

// newPageUnreadChosen: the place the form in body sends as it is left: its
// folder, or For's choice as a browser takes it, the first where none is
// selected ("main" for the main space's); "" where there is no form of it.
func newPageUnreadChosen(body string) string {
	if in := newPageUnreadIn.FindStringSubmatch(body); in != nil {
		return in[1]
	}
	_, body, _ = strings.Cut(body, `class="new-page-form`)
	all := newPageUnreadChoice.FindAllStringSubmatch(body, -1)
	if len(all) == 0 {
		return ""
	}
	at := max(0, slices.IndexFunc(all, func(m []string) bool { return m[2] != "" }))
	if all[at][1] == "" {
		return "main"
	}
	return all[at][1]
}

// The New page form and Import open with the place their address names
// chosen, or are refused: never with another. A place that isn't there is
// refused as one the asker can't choose; while a space's file can't be read,
// as what couldn't be read, the same for that space and one that isn't
// there. A folder's view tells its folder as New page does.
func TestAFormOpensWithThePlaceItsAddressNamesOrNotAtAll(t *testing.T) {
	t.Parallel()
	unread := wiki.MsgPartUnread.With().String()
	places := []struct{ target, space, chosen string }{ // space: whose file the place rests on
		{"/new", "", "main"}, {"/import", "", "main"}, {"/new?in=main", "", "main"}, {"/new?in=main&for=group:nosuch", "", "main"}, {"/new?for=private", "", "private"}, {"/new?private=1", "", "private"},
		{"/new?for=group:zeta", "", "group:zeta"}, {"/new?in=zeta/f", "", "zeta/f"}, {"/import?for=group:zeta", "", "group:zeta"}, {"/import?private=1", "", "private"},
		{"/new?in=dev", "dev", "dev"}, {"/new?in=dev/f", "dev", "dev/f"}, {"/new?for=group:dev", "dev", "group:dev"}, {"/import?for=group:dev", "dev", "group:dev"},
		{"/new?for=private:journal", "~bob/journal", "private:journal"}, {"/import?for=private:journal", "~bob/journal", "private:journal"},
		{"/new?in=main/nosuch", "", ""}, {"/new?in=dev/", "?", ""}, {"/new?for=x", "", ""},
		{"/new?in=nosuch", "?", ""}, {"/new?for=group:nosuch", "?", ""}, {"/import?for=group:nosuch", "?", ""}, {"/folder/nosuch", "?", ""},
	}
	for _, broken := range []string{"", "dev", "~bob/journal"} {
		_, do := newPageUnreadSpaces(t, slices.DeleteFunc([]string{broken}, func(s string) bool { return s == "" })...)
		for _, c := range places {
			w := do("bob", "GET", c.target, nil)
			body, untold := w.Body.String(), broken != "" && (c.space == broken || c.space == "?")
			switch chosen := newPageUnreadChosen(body); {
			case untold && (w.Code != http.StatusInternalServerError || strings.TrimSpace(body) != unread):
				t.Errorf("%q broken, %s: %d, %q chosen; want 500 %q", broken, c.target, w.Code, chosen, unread)
			case !untold && (chosen != c.chosen || (w.Code == http.StatusOK) != (c.chosen != "") || w.Code >= 500):
				t.Errorf("%q broken, %s: %d, %q chosen; want %q", broken, c.target, w.Code, chosen, c.chosen)
			}
		}
		if broken == "" {
			continue
		}
		for _, form := range []url.Values{{"for": {"group:nosuch"}}, {"for": {"private:nosuch"}}, {"in": {"nosuch"}}} {
			form.Set("slug", "plan")
			if w := do("bob", "POST", "/new", form); w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != wiki.MsgNothingChanged.With().String() {
				t.Errorf("%q broken, POST /new %s: %d %.200s", broken, form.Encode(), w.Code, w.Body)
			}
		}
	}
}

// A space's file that breaks as a form is made for it, wherever that falls:
// the form has the place asked for chosen, or a part couldn't be read.
func TestAFormWhoseSpaceBreaksAsItIsMadeOpensWithNoOther(t *testing.T) {
	t.Parallel()
	wk, _ := newPageUnreadSpaces(t)
	sv := web(wk)
	for _, c := range []struct {
		target, space, chosen string
		show                  http.HandlerFunc
	}{
		{"/new?for=group:dev", "dev", "group:dev", sv.newPageForm}, {"/new?for=private:journal", "~bob/journal", "private:journal", sv.newPageForm},
		{"/import?for=group:dev", "dev", "group:dev", sv.importForm}, {"/import?for=private:journal", "~bob/journal", "private:journal", sv.importForm},
	} {
		file := wk.Store.StatePath(people.SpaceFilesDir, c.space)
		whole, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		unread := 0
		for at, used := 1, 1; used >= at-1; at++ { // past the last use of the request's context
			used = 0
			r, w := withUser(httptest.NewRequest("GET", c.target, nil), "bob"), httptest.NewRecorder()
			c.show(w, r.WithContext(oneSetCtx{r.Context(), &used, at, func() {
				wikitest.Rewrite(t, file, "title = \"broken\n[\n")
				oneSetTakes(wk)
			}}))
			if w.Code == http.StatusInternalServerError {
				unread++
			} else if chosen := newPageUnreadChosen(w.Body.String()); w.Code != http.StatusOK || chosen != c.chosen {
				t.Errorf("%s, broken at %d: %d, %q chosen", c.target, at, w.Code, chosen)
			}
			wikitest.Rewrite(t, file, string(whole))
			oneSetTakes(wk)
		}
		if unread == 0 {
			t.Errorf("%s: never broken before its choices were read, the test sees nothing", c.target)
		}
	}
}

// A viewer, whose every new page is refused, is offered no private space of
// theirs, and asked for in one the form is refused.
func TestNewPageOffersAViewerNoPrivateSpace(t *testing.T) {
	t.Parallel()
	wk, do := newPageUnreadSpaces(t)
	wk.Store.Settings().Users["bob"].Role = people.RoleViewer
	if w := do("bob", "GET", "/new", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "private:journal") {
		t.Errorf("/new: %d, journal offered %v", w.Code, strings.Contains(w.Body.String(), "private:journal"))
	}
	if w := do("bob", "GET", "/new?for=private:journal", nil); w.Code != http.StatusForbidden {
		t.Errorf("asked for in journal: %d, %q chosen", w.Code, newPageUnreadChosen(w.Body.String()))
	}
}

// In sharing mode a space it hides that can't be listed is answered byte for
// byte as one that isn't there, by New page and the folder's view.
func TestSharingModeTellsNothingOfAnUnlistedSpaceItHides(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	for _, door := range []string{"/new?in=", "/folder/"} {
		want := do("bob, sharing", "GET", door+"nosuch", nil)
		for _, folder := range []string{"dev", "dev/f"} {
			if w := do("bob, sharing", "GET", door+folder, nil); w.Code != http.StatusNotFound || w.Code != want.Code || w.Body.String() != want.Body.String() {
				t.Errorf("%s%s: %d, %s: %d, the same bytes %v", door, folder, w.Code, "nosuch", want.Code, w.Body.String() == want.Body.String())
			}
		}
	}
}
