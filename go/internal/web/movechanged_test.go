package web

import (
	"errors"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// moveChangedWiki: a linksDoors wiki on SpaceStores with history, whose
// next sequence finds ops/o changed by hand once its intent is written:
// a move from dev into ops, which re-points ops/o in its first part, is
// then refused as changed meanwhile, nothing moved.
func moveChangedWiki(t *testing.T, pages map[string]string) *linksDoors {
	t.Helper()
	d := linksDoorsWiki(t, place.SpaceStores, pages)
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.AtSequenceIntent(d.wk, func() {
		text := "# O\n\nby hand\n"
		wikitest.ByHand(t, d.wk, d.rel("ops", "o.md"), &text)
	})
	return d
}

// moveChangedSaid: the dialog at where (the door's redirect) says the
// changed-meanwhile refusal in its fixed words, and the same address
// with any other code says none.
func moveChangedSaid(d *linksDoors, where string) {
	d.t.Helper()
	const said = "changed meanwhile. Move it again."
	if body := html.UnescapeString(d.do("alice", "GET", where, nil).Body.String()); !strings.Contains(body, said) {
		d.t.Errorf("the dialog at %s doesn't say the refusal: %.300s", where, body)
	}
	forged := strings.Replace(where, "refused=changed", "refused=Nothing+moved", 1)
	if body := html.UnescapeString(d.do("alice", "GET", forged, nil).Body.String()); strings.Contains(body, said) || strings.Contains(body, "Nothing moved") {
		d.t.Errorf("the dialog at %s says words of the link's", forged)
	}
}

// A rename across stores refused at its landing as changed meanwhile
// (a page it re-points changed by hand between the check and the
// landing) sends the name back to its dialog with the refusal's code
// from a fixed list (refused=changed), and the dialog says it in fixed
// words, with the question again; a code not on the list says nothing.
func TestRenameDialogSaysAMoveChangedMeanwhile(t *testing.T) {
	d := moveChangedWiki(t, map[string]string{"dev/c": "# C\n", "ops/o": "[[{dev/c}]]\n"})
	w := linksDoorsMoveConfirmed(d, "dev", "c", "ops")
	where := "/page/" + d.rel("dev", "c") + "?rename_name=" + d.rel("ops", "c") + "&refused=changed"
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the move changed meanwhile: %d %q %.200s, want %s", w.Code, got, w.Body.String(), where)
	}
	moveChangedSaid(d, where)
	linksDoorsTexts(d, map[string]string{"ops/c": "", "dev/c": "# C\n", "ops/o": "# O\n\nby hand\n"})
}

// A folder's move refused likewise sends the folder back to its Move
// folder… dialog with the code (the dialog's words are renameAsk's,
// moveRefusedSaid; under SpaceStores the folder view offers no Move
// folder… to test them through: FolderTargets asks place.Folder, the
// OneStore folder, an open point of the report).
func TestFolderMoveDoorSendsAMoveChangedMeanwhile(t *testing.T) {
	d := moveChangedWiki(t, map[string]string{"dev/f/c": "# C\n", "ops/o": "[[{dev/f/c}]]\n"})
	from, to := d.rel("dev", "f"), d.rel("ops", "f")
	var ask *shared.AskError
	if _, err := d.wk.Pages.CheckFolderMove(access.AsUser("alice"), from, to, ""); !errors.As(err, &ask) {
		t.Fatalf("the folder move asks nothing: %v", err)
	}
	w := d.do("alice", "POST", "/move-folder/"+from, url.Values{"space": {"ops"}, "path": {"f"}, "confirmed": {ask.Confirm(to)}})
	where := "/folder/" + from + "?move_to=" + quote(to) + "&refused=changed"
	if got := w.Header().Get("Location"); w.Code != http.StatusFound || got != where {
		t.Fatalf("the folder move changed meanwhile: %d %q, want %s", w.Code, got, where)
	}
	linksDoorsTexts(d, map[string]string{"ops/f/c": "", "dev/f/c": "# C\n", "ops/o": "# O\n\nby hand\n"})
}
