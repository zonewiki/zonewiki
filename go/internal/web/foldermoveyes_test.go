package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/place"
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
