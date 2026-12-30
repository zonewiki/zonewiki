package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// exportUntoldWiki: spacesUntoldWiki with a task in the main space's list
// team and one of alice's in dev's list general.
func exportUntoldWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk, _ := spacesUntoldWiki(t)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "alice", "Water", false)
		wikitest.NewTask(ph, t, wk, "alice", "Ship", false, "list", "dev/general")
	})
	return wk
}

// Where a file that would say which spaces are a user's can't be read, an
// export of tasks is refused rather than made without that space's: of a
// made space's to everyone alike, as who is in it can't be told; of a private
// one's to its owner alone. An export of lists that were found (kept) is given.
func TestAnExportIsRefusedWhereASpaceMayBeMissing(t *testing.T) {
	t.Parallel()
	exportedAt := regexp.MustCompile(`"exported_at": ?"[^"]*"`)
	for name, c := range map[string]struct{ file, text, refused, kept string }{
		"the spaces' folder":              {"", "", "alice bob dana", ""},
		"the main space, garbled":         {"main", spacesUntoldBad, "alice bob dana", "?list=dev/general"},
		"a made space, garbled":           {"dev", spacesUntoldBad, "alice bob dana", "?list=team"},
		"a made space, a link":            {"dev", "", "alice bob dana", "?list=team"},
		"a private space, garbled":        {"~alice/journal", spacesUntoldBad, "alice", "?list=dev/general ?list=team"},
		"a user's private spaces' folder": {"~alice", "", "alice", "?list=dev/general ?list=team"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := exportUntoldWiki(t)
			users := []string{"alice", "bob", "dana"}
			queries := []string{"", "?list=mine", "?tag=x", "?list=dev/general", "?list=nosuch", "?lists=team|nosuch", "?list=team"}
			export := func(who, query string) (*httptest.ResponseRecorder, string) {
				w := team15aGet(t, wk, who, "/api/tasks/export"+query)
				return w, exportedAt.ReplaceAllString(w.Body.String(), "")
			}
			whole := map[string]string{}
			for _, who := range users {
				for _, query := range queries {
					_, whole[who+query] = export(who, query)
				}
			}
			if !strings.Contains(whole["alice"], "Ship") || strings.Contains(whole["bob"], "Ship") || !strings.Contains(whole["bob?list=team"], "Water") {
				t.Fatalf("exports of a whole wiki: %v", whole)
			}
			check := func(when, refused string) {
				t.Helper()
				for _, who := range users {
					for _, query := range queries {
						w, got := export(who, query)
						found := strings.Contains(c.kept, query) && query != "" && strings.Contains(whole[who+query], `"title"`)
						if strings.Contains(refused, who) && !found {
							brokenPastRefused(t, w)
							if w.Header().Get("Content-Disposition") != "" {
								t.Errorf("%s, export%s: a refusal as a file", when, query)
							}
						} else if w.Code != http.StatusOK || got != whole[who+query] {
							t.Errorf("%s, %s, export%s: %d %.300s", when, who, query, w.Code, got)
						}
					}
				}
			}
			away, back := spacesUntoldAway(t, wk, c.file, c.text)
			away()
			check("unread", c.refused)
			back()
			check("read again", "")
		})
	}
}

// The files away, or back, at any moment while the export is made: it has
// dev's task or is refused.
func TestAnExportIsRefusedByWhatItsOwnReadLeftOut(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		query string
		heals bool
	}{{"", false}, {"", true}, {"?list=dev/general", false}, {"?list=dev/general", true}} {
		fell := 0
		for at, changed := 1, true; changed; at++ {
			wk := exportUntoldWiki(t)
			away, back := spacesUntoldAway(t, wk, "", "")
			change := away
			if c.heals {
				away()
				change = back
			}
			changed = false
			r, used := withUser(httptest.NewRequest("GET", "/api/tasks/export"+c.query, nil), "alice"), 0
			w := httptest.NewRecorder()
			ctx := oneSetCtx{r.Context(), &used, at, func() { changed = true; change() }}
			if err := web(wk).apiExport(w, r.WithContext(ctx)); err != nil {
				t.Fatal(err)
			}
			if given := w.Code == http.StatusOK; given != strings.Contains(w.Body.String(), "Ship") {
				t.Errorf("%+v, at %d: %d %.300s", c, at, w.Code, w.Body)
			}
			if changed {
				fell++
			}
		}
		if fell == 0 {
			t.Errorf("%+v: no change fell while the export was made: the test sees nothing", c)
		}
	}
}
