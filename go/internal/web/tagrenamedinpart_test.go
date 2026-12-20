package web

import (
	"strings"
	"testing"
	"zonewiki/internal/pages"
)

// A tag's rename made in some spaces only goes to the tag's view with
// renamed=<kind>, and the view says so below its heading; made whole it
// goes there plainly and says nothing.
func TestTagRenamedInPartSaidOnTheTagsView(t *testing.T) {
	t.Parallel()
	if got := tagRenamedTo("#new", ""); got != "/tasks?tag=new" {
		t.Errorf("made whole: %q", got)
	}
	if got := tagRenamedTo("new", "left"); got != "/tasks?tag=new&renamed=left" {
		t.Errorf("made in part: %q", got)
	}
	wk := tagUndoChangedWiki(t)
	said := pages.TagRenamedInPartSaid("left")
	if body := team15aGet(t, wk, "alice", "/tasks?tag=old&renamed=left").Body.String(); !strings.Contains(body, `id="tag-renamed-in-part"`) || !strings.Contains(body, said) {
		t.Errorf("the tag's view doesn't say it was renamed in part:\n%s", body)
	}
	if body := team15aGet(t, wk, "alice", "/tasks?tag=old").Body.String(); strings.Contains(body, `id="tag-renamed-in-part"`) {
		t.Error("the tag's view says a rename in part unasked")
	}
}
