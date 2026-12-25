package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// A rename posted in sharing mode (a dialog open since before it) is made,
// and its address tells the shared screen no number of the settings kept.
func TestATagRenameWhileSharingPutsNoNumberInTheAddress(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\n[[tasks: tag=old]]\n", "dev/b": "# B\n"})
	gitDoorSpaceFile(t, wk, "dev", "members = bob:owns, alice:reads\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob") // the file taken up
	lists := `{"lists": [{"name": "l", "owners": ["bob"], "new": "old"}]}`
	wikitest.LandTexts(t, wk, "bob", "Set dev's lists", map[string]*string{"dev/_tasks/lists.json": &lists})
	r := httptest.NewRequest("POST", "/tasks/rename", strings.NewReader(url.Values{"tag": {"old"}, "new_name": {"new"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
	w := httptest.NewRecorder()
	underPagesLock(web(wk), web(wk).renameTagRoute)(w, withAsker(r, access.AsUser("alice"), ""))
	if to := w.Header().Get("Location"); w.Code != http.StatusFound || to != "/tasks?tag=new" {
		t.Errorf("%d, to %s", w.Code, to)
	}
}
