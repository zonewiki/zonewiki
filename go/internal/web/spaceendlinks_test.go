package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// Remove… of dev with its pages moved, through the form: the question
// lists the link the move writes as its words, its yes, sent back as the
// form holds it, ends the space, the page moved with the link plain.
func TestSpaceEndFormListsPlainLinksThenEnds(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/x": "# X\n\n[[gone|<i>g</i>]]\n", "main/z": "# Z\n"})
	noteAcrossWebGit(t, d)
	wikitest.Set(t, &people.ReloadEvery, 0) // the space's file below taken up at once
	gitDoorSpaceFile(t, d.wk, "dev", "members = alice:owns\n")
	form := url.Values{"pages": {"move"}, "to": {place.MainSpaceFile}, "folder": {"old-dev"}}
	w := d.do("alice", "POST", "/spaces/dev/end", form)
	body := w.Body.String()
	m := regexp.MustCompile(`name="confirmed" value="([^"]*)"`).FindStringSubmatch(body)
	if w.Code != http.StatusOK || m == nil || !strings.Contains(body, "become plain text or lead to no page: [[gone|&lt;i&gt;g&lt;/i&gt;]].") {
		t.Fatalf("the question doesn't list the link: %d %.900s", w.Code, body)
	}
	if got := d.text("main", "old-dev/x"); got != "" {
		t.Fatalf("written before the yes: %q", got)
	}
	form.Set("confirmed", html.UnescapeString(m[1]))
	w = d.do("alice", "POST", "/spaces/dev/end", form)
	if got := w.Header().Get("Location"); w.Code != http.StatusSeeOther || got != "/spaces?done=ended" {
		t.Fatalf("the yes doesn't end the space: %d %q", w.Code, got)
	}
	if got := d.text("main", "old-dev/x"); !strings.Contains(got, "# X") || strings.Contains(got, "[[") {
		t.Errorf("main's old-dev/x holds %q", got)
	}
	if got := d.text("dev", "x"); got != "" {
		t.Errorf("dev/x is still there: %q", got)
	}
	if sp := people.ReadSpace(d.wk.Store.StatePath(people.SpaceFilesDir, "dev"), "dev"); !sp.Ended {
		t.Errorf("dev isn't ended: %+v", sp)
	}
}
