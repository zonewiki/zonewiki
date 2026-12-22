package web

import (
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/place"
)

// typedClimbSaid: the words a door refuses a typed name with that slugs
// to nothing (pages.NameUnusable), quoting it, spaces trimmed.
func typedClimbSaid(typed string) string {
	return strconv.Quote(strings.TrimSpace(typed)) + " can't be a page's or folder's name"
}

// Under SpaceStores a folder's move to a typed path the layout slugs to
// nothing (a climb, "." or "..", or "!!!") is a 400 saying so, quoting
// the path, and moves nothing: never slugged into another folder (x/../g
// as x/g).
func TestFolderMoveRefusesATypedClimb(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	for _, typed := range []string{"x/../g", "./g", ".. /g", "!!!"} {
		w := d.do("alice", "POST", "/move-folder/"+d.rel("dev", "f"), url.Values{"space": {"dev"}, "path": {typed}})
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), typedClimbSaid(typed)) {
			t.Errorf("%q typed: %d %q %q, want a 400 saying %s", typed, w.Code, w.Header().Get("Location"), w.Body.String(), typedClimbSaid(typed))
		}
	}
	// A forged space with a climb is refused alike, never cleaned (dev/.. as the top).
	if w := d.do("alice", "POST", "/move-folder/"+d.rel("dev", "f"), url.Values{"space": {"dev/.."}, "path": {"g"}}); w.Code != http.StatusBadRequest {
		t.Errorf("space dev/..: %d %q, want a 400", w.Code, w.Header().Get("Location"))
	}
	linksDoorsTexts(d, map[string]string{"dev/f/c": "# C\n", "dev/x/g/c": "", "dev/g/c": "", "g/c": ""})
}

// The main space's top is no folder to move to, however the form names it
// (its space with no path, or no space and its folder as the path): the
// view opens again with the refusal and nothing is moved.
func TestFolderMoveRefusesTheMainSpacesTop(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"main/notes/c": "# C\n"})
	for _, c := range [][2]string{{"main", ""}, {"main", " / "}, {"", ""}, {"", "main"}, {"", "main/"}, {"", "main/!!!"}} {
		w := d.do("alice", "POST", "/move-folder/main/notes", url.Values{"space": {c[0]}, "path": {c[1]}})
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != "/folder/main/notes?move_to=" {
			t.Errorf("space %q, path %q: %d %q, want back to the folder's view", c[0], c[1], w.Code, got)
		}
	}
	linksDoorsTexts(d, map[string]string{"main/notes/c": "# C\n", "main/c": ""})
}

// The other doors that slug a typed name write nothing of a climb either
// and say why: a new page is a 400 saying so, a rename goes back to its
// dialog, which says it, nothing renamed.
func TestPageDoorsWriteNothingOfATypedClimb(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/c": "# C\n"})
	for _, typed := range []string{"ops/../dev/d", "dev/./d", "!!!", "dev/!!!", "~/alice/home/-/", "~alice/x"} {
		if w := d.do("alice", "POST", "/new", url.Values{"slug": {typed}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), typedClimbSaid(typed)) {
			t.Errorf("new page %q: %d %q %q, want a 400 saying %s", typed, w.Code, w.Header().Get("Location"), w.Body.String(), typedClimbSaid(typed))
		}
		w := d.do("alice", "POST", "/rename/"+d.rel("dev", "c"), url.Values{"new_name": {typed}})
		where := "/page/" + d.rel("dev", "c") + "?rename_name=" + quote(typed)
		if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
			t.Errorf("rename to %q: %d %q, want back to %s", typed, w.Code, got, where)
			continue
		}
		if body := html.UnescapeString(d.do("alice", "GET", where, nil).Body.String()); !strings.Contains(body, typedClimbSaid(typed)) {
			t.Errorf("the rename dialog at %s doesn't say %s", where, typedClimbSaid(typed))
		}
	}
	if w := d.do("alice", "POST", "/new", url.Values{"slug": {"../d"}, "in": {"dev"}}); w.Code != http.StatusBadRequest {
		t.Errorf("new page ../d in dev: %d %q, want a bad request", w.Code, w.Header().Get("Location"))
	}
	linksDoorsTexts(d, map[string]string{"dev/c": "# C\n", "dev/d": "", "ops/dev/d": ""})
}
