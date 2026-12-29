package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The dialog of a list's delete into another space says what only its
// landing knew: that the lists changed meanwhile, or that only a part of
// the change is made.
func TestDeleteListDialogSaysWhatItsLandingAnswered(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	for code, c := range map[string]struct {
		said string
		stop func(wk *wiki.Wiki)
	}{
		"listschanged": {"The lists have changed since. Reload and try again.", func(wk *wiki.Wiki) {
			wikitest.AtSequenceIntent(wk, func() {
				text := "[]\n\n"
				wikitest.ByHand(t, wk, "main/_tasks/lists/yard/tasks.json", &text)
			})
		}},
		"listpartly": {"The list isn't deleted: only a part of the change is made.", func(wk *wiki.Wiki) {
			wikitest.FailSequencePart(wk, "dev/_tasks/lists.json")
		}},
	} {
		t.Run(code, func(t *testing.T) {
			d := newHeldBackWiki(t)
			storetest.GitOn(t, d.wk.Store)
			d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := d.wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "yard", false, false, "", ""); err != nil {
					t.Fatal(err)
				}
			})
			form := url.Values{"list": {d.list}, "to": {"yard"}}
			asked := html.UnescapeString(d.form(d.form("/tasks/delete-list", form).Header().Get("Location"), nil).Body.String())
			yes := regexp.MustCompile(`name="confirm" value="([^"]+)"`).FindStringSubmatch(asked)
			if yes == nil {
				t.Fatalf("the delete asks nothing: %.300s", asked)
			}
			form.Set("confirm", yes[1])
			c.stop(d.wk)
			d.dialog("delete list", "/tasks/delete-list", form, code, c.said)
		})
	}
}

// Each refusal a list's landing alone knows has its code, and the dialog
// says it in fixed words, and nothing for a code that is none.
func TestListDialogSaysALandingsRefusal(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	at := "/tasks?list=" + url.QueryEscape(d.list) + "&delete_to=&refused="
	for code, refused := range map[string]error{"listpartly": taskfiles.ErrListPartly, "listschanged": tasks.ErrListsChanged} {
		if got := landingRefusedCode(refused); got != code {
			t.Errorf("%v has the code %q, want %q", refused, got, code)
		}
		for asked, want := range map[string]bool{code: true, code + "x": false} {
			w := d.form(at+asked, nil)
			if said := strings.Contains(html.UnescapeString(w.Body.String()), refused.Error()); w.Code != http.StatusOK || said != want {
				t.Errorf("refused=%s: %d, says it %v, want %v", asked, w.Code, said, want)
			}
		}
	}
}

// A delete that left its list gone and a part of it undone goes back to a
// view of no list, which has no dialog: the view says it by its code, and no
// other code's words, nor for a space alice doesn't see.
func TestAListGoneInPartIsSaidWhereItWas(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	r := httptest.NewRequest("POST", "/tasks/delete-list", nil)
	w := httptest.NewRecorder()
	listRefused(w, r, taskfiles.ErrListGone, "attic", "delete_to", "")
	back := w.Header().Get("Location")
	for at, want := range map[string]bool{back: true, "/tasks?list=cellar/attic&refused=listgone": false, "/tasks?list=attic": false, "/tasks?list=attic&refused=listpartly": false, "/tasks?list=" + url.QueryEscape(d.list) + "&refused=listgone": false} {
		got := d.form(at, nil)
		body := html.UnescapeString(got.Body.String())
		if said := strings.Contains(body, `id="list-gone-in-part">`+taskfiles.ErrListGone.Error()); said != want || strings.Contains(body, taskfiles.ErrListPartly.Error()) {
			t.Errorf("%s: %d, says it %v, want %v", at, got.Code, said, want)
		}
	}
}
