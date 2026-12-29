package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// Changes' Undo of changes in two spaces goes back to Changes, which says
// that each space's are undone by themselves; neither page is written.
// Each by itself is undone.
func TestUndoOfTwoSpacesChangesIsRefusedOnChanges(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	d.edit("alice", "dev/b", "# B\n\nalice in dev\n")
	d.edit("alice", "main/a", "# A\n\nalice in main\n")
	heads := func() (dev, main string) {
		return d.git("dev", "rev-parse", "HEAD") + "@dev", d.git("main", "rev-parse", "HEAD") + "@main"
	}
	undo := func(shas ...string) (loc, said string) {
		t.Helper()
		w := d.do("alice", "POST", "/changes/undo", url.Values{"sha": shas})
		if w.Code != http.StatusSeeOther {
			t.Fatalf("undo of %v: %d %.200q", shas, w.Code, w.Body.String())
		}
		loc = w.Header().Get("Location")
		return loc, html.UnescapeString(d.do("alice", "GET", loc, nil).Body.String())
	}
	dev, main := heads()
	if _, said := undo(dev, main); !strings.Contains(said, "Not undone. These changes are in more than one space: undo the changes of each space by themselves.") {
		t.Error("Changes doesn't say why the changes of two spaces weren't undone")
	}
	if nowDev, nowMain := heads(); nowDev != dev || nowMain != main {
		t.Errorf("the heads after the refused undo: %s, %s; want %s, %s", nowDev, nowMain, dev, main)
	}
	for sha, page := range map[string][2]string{dev: {"dev/b", "# B\n"}, main: {"main/a", "# A\n"}} {
		if loc, _ := undo(sha); !strings.Contains(loc, "undone=") || d.text(page[0]) != page[1] {
			t.Errorf("the undo of %s alone: %s, %s holds %q", sha, loc, page[0], d.text(page[0]))
		}
	}
}
