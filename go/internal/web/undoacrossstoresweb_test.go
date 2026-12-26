package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// undoAcrossWebSaid: alice's undo of the changes shas through Changes'
// Undo, and what Changes says when it comes back (its Location).
func undoAcrossWebSaid(d *twoRootsDoors, shas ...string) (string, string) {
	d.t.Helper()
	w := d.do("alice", "POST", "/changes/undo", url.Values{"sha": shas})
	loc := w.Header().Get("Location")
	if w.Code != http.StatusSeeOther || !strings.Contains(loc, "undone=") {
		d.t.Fatalf("undo of %v: %d %q", shas, w.Code, loc)
	}
	return loc, html.UnescapeString(d.do("alice", "GET", loc, nil).Body.String())
}

// Changes says what an undo in two stores did as a whole, both parts
// named whichever of their commits is on top, and what became of its
// parts not made (undo_rest, as the undo's route sets it) in fixed
// words: never an address's own.
func TestUndoAcrossStoresWebSaysEveryPartAndTheRest(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	d.edit("alice", "dev/b", "# B\n\nalice in dev\n")
	d.edit("alice", "main/a", "# A\n\nalice in main\n")
	devEdit, mainEdit := d.git("dev", "rev-parse", "HEAD")+"@dev", d.git("main", "rev-parse", "HEAD")+"@main"
	loc, said := undoAcrossWebSaid(d, devEdit, mainEdit)
	if strings.Contains(loc, "undo_rest") || !strings.Contains(said, "dev/b") || !strings.Contains(said, "main/a as before") && !strings.Contains(said, "main/a, dev/b as before") {
		t.Errorf("an undo in two stores comes back to %q saying %.200q; want both parts said", loc, undoAcrossWebSentence(said))
	}
	for rest, want := range map[string]string{
		"left":       "A change in another space was left as it was, as a file there changed meanwhile.",
		"unfinished": "Its part in another space isn't finished yet: Zonewiki finishes it at its next start.",
		"<b>x</b>":   "",
	} {
		said := html.UnescapeString(d.do("alice", "GET", loc+"&undo_rest="+url.QueryEscape(rest), nil).Body.String())
		if got := undoAcrossWebSentence(said); want != "" && !strings.Contains(got, "as before. "+want) || want == "" && (strings.Contains(got, "another space") || strings.Contains(said, "<b>x")) {
			t.Errorf("Changes with undo_rest=%s says %.200q; want %q", rest, got, want)
		}
	}
}

// undoAcrossWebSentence: Changes' page from its "Undone:" on, for a
// failure's message.
func undoAcrossWebSentence(page string) string {
	if i := strings.Index(page, "Undone:"); i >= 0 {
		return page[i:]
	}
	return "(no Undone)"
}
