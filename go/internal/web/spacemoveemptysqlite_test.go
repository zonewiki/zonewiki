package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// On a SQLite wiki the move of an empty private space, shared with bob,
// is a version that changed no file: his Changes doesn't list it, and by
// its address no page of the space, nor of alice's, says that it moved or
// from where.
func TestOnSQLiteAnEmptySpacesMoveIsToldToNoOne(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"main/index": "# Home\n"})
	alice := access.AsUser("alice")
	es := []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "hollow", "Hollow"); err != nil {
			t.Fatal(err)
		}
		_, err := wk.Spaces.SharePrivateOp(ph, alice, "hollow", "", "", es, "")
		var ask *shared.AskError
		if !errors.As(err, &ask) {
			t.Fatalf("Share… asked nothing: %v", err)
		}
		if _, err = wk.Spaces.SharePrivateOp(ph, alice, "hollow", "", "", es, ask.Digest()); err != nil {
			t.Fatal(err)
		}
	})
	text := "# Seen\n"
	wikitest.LandTexts(t, wk, "alice", "Write seen", map[string]*string{"hollow/seen.md": &text})
	log, err := wk.Pages.PageLog(alice, false, wk.Access.PagePathKey("hollow/seen"))
	if err != nil || len(log) != 1 {
		t.Fatalf("the page's log: %+v, %v", log, err)
	}
	seen, err := strconv.Atoi(string(log[0].Sha.ID))
	if err != nil || seen < 3 {
		t.Fatalf("the page's version %d, %v; want it after the move and the space's own", seen, err)
	}
	mux := http.NewServeMux()
	web(wk).historyRoutes(mux)
	get := func(path string) (int, string) {
		r := withUser(httptest.NewRequest("GET", path, nil), "bob")
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	code, body := get("/changes")
	if code != 200 || !strings.Contains(body, "Write seen") {
		t.Fatalf("bob's Changes: %d, without the page's version", code)
	}
	for _, said := range []string{"~/alice", "Move ~", "Moved in", "Moved “"} {
		if i := strings.Index(body, said); i >= 0 {
			t.Errorf("bob's Changes says %q: …%s…", said, body[max(0, i-150):min(len(body), i+100)])
		}
	}
	bob := access.AsUser("bob")
	bob.Under = wk.Store.LatestSettings()
	listed, err := wk.Content.WikiChanges(bob, history.ChangesOf{}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range listed {
		if len(e.Files) == 0 {
			t.Errorf("bob's Changes lists a version without files, as %q by %q", e.Msg, e.Author)
		}
	}
	for _, slug := range []string{"hollow/seen", "hollow/index", "~/alice/hollow/index"} {
		for v := 1; v < seen; v++ { // the move's version among them
			for _, door := range []string{"/revision/", "/diff/"} {
				if code, body := get(fmt.Sprintf("%s%s/%d", door, slug, v)); code != 404 || strings.Contains(body, "alice") {
					t.Errorf("bob's %s%s at the version %d: %d, or alice named", door, slug, v, code)
				}
			}
		}
	}
}
