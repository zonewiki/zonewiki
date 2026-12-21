package web

import (
	"net/http"
	"net/url"
	"testing"

	"zonewiki/internal/place"
)

// Under SpaceStores a folder's move to a typed path with a climb ("." or
// "..") is a bad request and moves nothing: never slugged into another
// folder (x/../g as x/g).
func TestFolderMoveRefusesATypedClimb(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	for _, typed := range []string{"x/../g", "./g", " .. /g"} {
		w := d.do("alice", "POST", "/move-folder/"+d.rel("dev", "f"), url.Values{"space": {"dev"}, "path": {typed}})
		if w.Code != http.StatusBadRequest {
			t.Errorf("%q typed: %d %q, want a bad request", typed, w.Code, w.Header().Get("Location"))
		}
	}
	linksDoorsTexts(d, map[string]string{"dev/f/c": "# C\n", "dev/x/g/c": "", "dev/g/c": ""})
}

// The other doors that slug a typed name write nothing of a climb either:
// a new page is a bad request, a rename renames nothing (the name falls
// back to the page's own, unchanged).
func TestPageDoorsWriteNothingOfATypedClimb(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/c": "# C\n"})
	for _, typed := range []string{"ops/../dev/d", "dev/./d"} {
		if w := d.do("alice", "POST", "/new", url.Values{"slug": {typed}}); w.Code != http.StatusBadRequest {
			t.Errorf("new page %q: %d %q, want a bad request", typed, w.Code, w.Header().Get("Location"))
		}
		d.do("alice", "POST", "/rename/"+d.rel("dev", "c"), url.Values{"new_name": {typed}})
	}
	if w := d.do("alice", "POST", "/new", url.Values{"slug": {"../d"}, "in": {"dev"}}); w.Code != http.StatusBadRequest {
		t.Errorf("new page ../d in dev: %d %q, want a bad request", w.Code, w.Header().Get("Location"))
	}
	linksDoorsTexts(d, map[string]string{"dev/c": "# C\n", "dev/d": "", "ops/dev/d": ""})
}
