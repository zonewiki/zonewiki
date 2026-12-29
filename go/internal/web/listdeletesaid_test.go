package web

import (
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The dialog of a list's delete into another space says what only its
// landing knew, that the lists changed meanwhile; one that stopped with its
// tasks in both lists is answered itself (code ""), and so is one refused as
// git ignores a file it puts, which is named, a list's new place too.
func TestDeleteListDialogSaysWhatItsLandingAnswered(t *testing.T) {
	t.Parallel()
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	const ignored = "Nothing was written: this change reaches two spaces kept apart, and a .gitignore names “main/_tasks/lists/%s/tasks.json”, a file it would write, so no version of it would be kept."
	ignore := func(wk *wiki.Wiki) {
		text := "tasks.json\n"
		wikitest.ByHand(t, wk, "main/.gitignore", &text)
	}
	for name, c := range map[string]struct {
		code, said string
		stop       func(wk *wiki.Wiki)
	}{
		"ignored":        {"", fmt.Sprintf(ignored, "yard"), ignore},
		"ignored, place": {"", fmt.Sprintf(ignored, "shop"), ignore},
		"changed": {"listschanged", "The lists have changed since. Reload and try again.", func(wk *wiki.Wiki) {
			wikitest.AtSequenceIntent(wk, func() {
				text := "[]\n\n"
				wikitest.ByHand(t, wk, "main/_tasks/lists/yard/tasks.json", &text)
			})
		}},
		"stopped": {"", "The list isn't deleted: its tasks may be in both lists, as a write failed. Compare the two, and delete the old one only once the new one is whole and committed.", func(wk *wiki.Wiki) {
			wikitest.FailSequencePart(wk, "dev/_tasks/lists.json")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			d := newHeldBackWiki(t)
			storetest.GitOn(t, d.wk.Store)
			d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				if _, err := d.wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "yard", false, false, "", ""); err != nil {
					t.Fatal(err)
				}
			})
			door, form := "/tasks/delete-list", url.Values{"list": {d.list}, "to": {"yard"}}
			if name == "ignored, place" {
				door, form = "/tasks/list-for", url.Values{"list": {d.list}, "for": {""}}
			}
			asked := html.UnescapeString(d.form(d.form(door, form).Header().Get("Location"), nil).Body.String())
			yes := regexp.MustCompile(`name="confirm" value="([^"]+)"`).FindStringSubmatch(asked)
			if yes == nil {
				t.Fatalf("the door asks nothing: %.300s", asked)
			}
			form.Set("confirm", yes[1])
			c.stop(d.wk)
			if c.code == "" {
				if w := d.form(door, form); w.Code != http.StatusConflict || w.Header().Get("Location") != "" || strings.TrimSpace(w.Body.String()) != c.said {
					t.Errorf("answers %d %s, want %q", w.Code, w.Body, c.said)
				}
				return
			}
			d.dialog("delete list", door, form, c.code, c.said)
		})
	}
}

// Each refusal a list's landing alone knows has its code, and the dialog
// says it in fixed words, and nothing for a code that is none.
func TestListDialogSaysALandingsRefusal(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	at := "/tasks?list=" + url.QueryEscape(d.list) + "&delete_to=&refused="
	for code, refused := range map[string]error{"listschanged": tasks.ErrListsChanged} {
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
