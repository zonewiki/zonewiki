package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// On a SQLite wiki the past of a private space alice shared stays hers:
// its pages' histories and versions at the old address open for her,
// without Restore, and Deleted Pages lists the page deleted there; bob,
// let into the space, finds none of it.
func TestOnSQLiteASharedPrivateSpacesPastOpensForItsUser(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"main/index": "# Home\n"})
	alice := access.AsUser("alice")
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "garden", "Garden")
		do(err)
	})
	old, plan, gone := "# Old secret\n", "# Plan\n", "# Gone\n"
	for _, texts := range []map[string]*string{{"~/alice/garden/plan.md": &old, "~/alice/garden/gone.md": &gone},
		{"~/alice/garden/plan.md": &plan, "~/alice/garden/gone.md": nil}} {
		wikitest.LandTexts(t, wk, "alice", "Write", texts)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		es := []people.SpaceEntry{{Who: "bob", Role: people.SpaceReads}}
		_, err := wk.Spaces.SharePrivateOp(ph, alice, "garden", "", "", es, "")
		var ask *shared.AskError
		if !errors.As(err, &ask) {
			t.Fatalf("Share… asked nothing: %v", err)
		}
		_, err = wk.Spaces.SharePrivateOp(ph, alice, "garden", "", "", es, ask.Digest())
		do(err)
	})
	log, err := wk.Pages.PageLog(alice, false, wk.Access.PagePathKey("~/alice/garden/plan"))
	do(err)
	if len(log) != 3 {
		t.Fatalf("%d versions at the old address, want the two writes and the move", len(log))
	}
	sv := web(wk)
	get := func(user string, h http.HandlerFunc, target, name, value string) (int, string) {
		r := withUser(httptest.NewRequest("GET", target, nil), user)
		r.SetPathValue(name, value)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code, w.Body.String()
	}
	first := "~/alice/garden/plan/" + string(log[2].Sha.ID)
	for _, c := range []struct {
		h                   http.HandlerFunc
		target, name, value string
		has                 string
	}{
		{sv.historyView, "/history/~/alice/garden/plan", "slug", "~/alice/garden/plan", string(log[2].Sha.ID)},
		{sv.revisionView, "/revision/" + first, "rest", first, "Old secret"},
		{sv.diffView, "/diff/" + first, "rest", first, "Old secret"},
		{sv.deletedPagesView, "/page/_deleted", "slug", "_deleted", "~/alice/garden/gone"},
	} {
		code, body := get("alice", c.h, c.target, c.name, c.value)
		if code != http.StatusOK || !strings.Contains(body, c.has) {
			t.Errorf("alice's %s: %d, %q not in it", c.target, code, c.has)
		}
		if strings.Contains(body, `action="/restore`) {
			t.Errorf("alice's %s offers Restore into a place that is no one's", c.target)
		}
		code, body = get("bob", c.h, c.target, c.name, c.value)
		if strings.Contains(body, "Old secret") || strings.Contains(body, "garden/gone") || c.name == "rest" && code != http.StatusNotFound || c.value == "~/alice/garden/plan" && code != http.StatusNotFound {
			t.Errorf("bob's %s: %d, alice's past in it", c.target, code)
		}
	}
}
