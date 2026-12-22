package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

var (
	folderMoveChosenRE  = regexp.MustCompile(`<option value="([^"]*)" selected>`)
	folderMovePathRE    = regexp.MustCompile(`id="folder-move-path" value="([^"]*)"`)
	folderMoveConfirmRE = regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
)

// folderMoveForm: the Move folder… dialog's form at where (a folder view)
// as alice's browser would send it: the space selected (the test fails
// where none is: a browser then sends the first), the path and the yes.
func folderMoveForm(d *linksDoors, where string) url.Values {
	d.t.Helper()
	body := d.do("alice", "GET", where, nil).Body.String()
	form := url.Values{}
	for field, re := range map[string]*regexp.Regexp{"space": folderMoveChosenRE, "path": folderMovePathRE, "confirmed": folderMoveConfirmRE} {
		if m := re.FindStringSubmatch(body); m != nil {
			form.Set(field, html.UnescapeString(m[1]))
		} else if field != "confirmed" {
			d.t.Fatalf("the dialog at %s has no %s: %.300s", where, field, body)
		}
	}
	return form
}

// A folder moved to a space's top (an empty path) comes back with its
// question about that space, and the form as the dialog then holds it,
// answered with Yes, moves the pages there and nowhere else.
func TestFolderMoveYesMovesToTheSpaceAskedAbout(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	storetest.GitOn(t, d.wk.Store)
	post := "/move-folder/" + d.rel("dev", "f")
	back := d.do("alice", "POST", post, url.Values{"space": {"ops"}, "path": {""}}).Header().Get("Location")
	if want := "/folder/" + d.rel("dev", "f") + "?move_to=ops"; back != want {
		t.Fatalf("the move to ops's top goes to %q, want asked at %s", back, want)
	}
	form := folderMoveForm(d, back)
	if form.Get("space") != "ops" || form.Get("path") != "" || !strings.HasPrefix(form.Get("confirmed"), "ops#") {
		t.Fatalf("the dialog holds %v, want the space ops, no path and the yes to it", form)
	}
	if w := d.do("alice", "POST", post, form); w.Code != http.StatusFound || w.Header().Get("Location") != "/folder/ops" {
		t.Errorf("the dialog's Yes goes to %d %q, want ops's folder", w.Code, w.Header().Get("Location"))
	}
	linksDoorsTexts(d, map[string]string{"ops/c": "# C\n", "dev/f/c": "", "main/c": "", "main/ops/c": ""})
}

// A yes to a move to one space moves nothing to another, nor to another
// path in the same one: the door asks again, about the new target.
func TestFolderMoveYesCountsForNoOtherTarget(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	storetest.GitOn(t, d.wk.Store)
	from := d.rel("dev", "f")
	yes := folderMoveForm(d, "/folder/"+from+"?move_to=ops").Get("confirmed")
	if yes == "" {
		t.Fatal("the move to ops's top asks nothing")
	}
	files := wikitest.DoorsFiles(t, d.wk)
	for _, c := range []struct{ space, path, asked string }{{"main", "ops", "main/ops"}, {"main", "f", "main/f"}, {"ops", "f", "ops/f"}} {
		w := d.do("alice", "POST", "/move-folder/"+from, url.Values{"space": {c.space}, "path": {c.path}, "confirmed": {yes}})
		if want := "/folder/" + from + "?move_to=" + quote(c.asked); w.Header().Get("Location") != want {
			t.Errorf("ops's yes sent to %s: %d %q, want asked again at %s", c.asked, w.Code, w.Header().Get("Location"), want)
		}
	}
	if changed, _ := spacedDoorsChanged(d.wk.Store.Cfg.Data, files, wikitest.DoorsFiles(t, d.wk), nil); len(changed) > 0 {
		t.Errorf("a yes to another target changed %v", changed)
	}
}

// folderMoveJournal: linksDoorsWiki with alice's private space journal,
// its pages those of journal, and a history.
func folderMoveJournal(t *testing.T, journal map[string]string) *linksDoors {
	t.Helper()
	pages := map[string]string{"dev/x": "# X\n"}
	for inner, text := range journal {
		pages["~/alice/journal/"+inner] = text
	}
	d := &linksDoors{t: t, l: place.SpaceStores, wk: wikitest.New(t, pages)}
	wikitest.OnSpaceStores(t, d.wk, "main", "dev", "ops", "~/alice/home", "~/alice/journal")
	wikitest.WithGroups(t, d.wk, nil, "alice:dev,ops", "bob", "carol:ops")
	gitDoorSpaceFile(t, d.wk, "~alice/journal", "title = Journal\n")
	storetest.GitOn(t, d.wk.Store)
	d.h = web(d.wk).NewHandler()
	return d
}

// The folder view of alice's own private space offers to move all of it:
// to the spaces she writes in but itself, her personal space chosen, whom
// no one new sees, under the space's name.
func TestFolderMoveOffersOnesOwnPrivateSpaceWhole(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	const at = "/folder/~/alice/journal"
	if form := folderMoveForm(d, at); form.Get("space") != "~/alice/home" || form.Get("path") != "journal" {
		t.Errorf("the dialog opens with %v, want her personal space and the path journal", form)
	}
	body := d.do("alice", "GET", at, nil).Body.String()
	if !strings.Contains(body, `<option value="dev">`) || strings.Contains(body, `<option value="~/alice/journal"`) {
		t.Errorf("the dialog's spaces: want dev, not the space itself: %.300s", body)
	}
}

// Once all of alice's private space moved, the door goes on to the new
// folder with a code from a fixed list, which its view says in fixed
// words: the space is still there, and its untouched home with it. Any
// other code says nothing.
func TestFolderMoveSaysTheEmptiedSpaceStays(t *testing.T) {
	const still, homeToo = "The private space the pages came from is still there", "its home page, still as Zonewiki wrote it, stayed in it"
	for code, home := range map[string]bool{"home": true, "space": false} {
		t.Run(code, func(t *testing.T) {
			d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
			if home {
				d.do("alice", "GET", "/folder/dev", nil) // takes up the space's file
				d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
					if slug, err := d.wk.Pages.EnsurePrivateHome(ph, access.AsUser("alice"), "journal"); err != nil || slug == "" {
						t.Fatalf("the space's home: %q, %v", slug, err)
					}
				})
			}
			post := "/move-folder/~/alice/journal"
			form := folderMoveForm(d, d.do("alice", "POST", post, url.Values{"space": {"dev"}, "path": {""}}).Header().Get("Location"))
			where := d.do("alice", "POST", post, form).Header().Get("Location")
			if want := "/folder/dev?emptied=" + code; where != want {
				t.Fatalf("the move goes on to %q, want %q", where, want)
			}
			said := func(where string) string { return html.UnescapeString(d.do("alice", "GET", where, nil).Body.String()) }
			if body := said(where); !strings.Contains(body, still) || strings.Contains(body, homeToo) != home || !strings.Contains(body, "Remove…") {
				t.Errorf("the view at %s: want the space said still there, its home: %v", where, home)
			}
			if body := said("/folder/dev?emptied=Journal+is+gone"); strings.Contains(body, still) || strings.Contains(body, "is gone") {
				t.Error("a code not on the list is said")
			}
		})
	}
}

// A folder that is no space's own goes on with no code.
func TestFolderMoveOfAFolderSaysNoEmptiedSpace(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"trips/a": "# A\n"})
	w := d.do("alice", "POST", "/move-folder/~/alice/journal/trips", url.Values{"space": {"~/alice/journal"}, "path": {"tours"}})
	if got := w.Header().Get("Location"); got != "/folder/~/alice/journal/tours" {
		t.Errorf("a folder of the space moved goes on to %q", got)
	}
}

// The code follows the old copy's where the move has both to say.
func TestEmptiedQueryFollowsTheOldCopys(t *testing.T) {
	for want, c := range map[string][2]string{"": {"", ""}, "?emptied=home": {"", "home"}, "?old_copy=left&old_at=a": {"?old_copy=left&old_at=a", ""},
		"?old_copy=left&old_at=a&emptied=space": {"?old_copy=left&old_at=a", "space"}} {
		if got := withEmptied(c[0], c[1]); got != want {
			t.Errorf("withEmptied(%q, %q) = %q, want %q", c[0], c[1], got, want)
		}
	}
}
