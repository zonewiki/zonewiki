package web

import (
	"html"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/pages"
	"zonewiki/internal/wiki/wikitest"
)

// A tag's rename made in some spaces only goes to the tag's view with
// renamed=<kind>, and the view says so below its heading; made whole it
// goes there plainly and says nothing.
func TestTagRenamedInPartSaidOnTheTagsView(t *testing.T) {
	t.Parallel()
	if got := tagRenamedTo("#new", "", false); got != "/tasks?tag=new" {
		t.Errorf("made whole: %q", got)
	}
	if got := tagRenamedTo("new", "left", false); got != "/tasks?tag=new&renamed=left" {
		t.Errorf("made in part: %q", got)
	}
	wk := tagUndoChangedWiki(t)
	said := pages.TagRenamedInPartSaid("left", false)
	if body := team15aGet(t, wk, "alice", "/tasks?tag=old&renamed=left").Body.String(); !strings.Contains(body, `id="tag-renamed-in-part"`) || !strings.Contains(body, said) {
		t.Errorf("the tag's view doesn't say it was renamed in part:\n%s", body)
	}
	if body := team15aGet(t, wk, "alice", "/tasks?tag=old").Body.String(); strings.Contains(body, `id="tag-renamed-in-part"`) {
		t.Error("the tag's view says a rename in part unasked")
	}
}

// A rename of a tag that a space the user only reads has too goes to the
// new tag's view with kept=1, which says some keep the old one; a tag only
// there comes back to the dialog with why it can't be renamed. Who isn't in
// the space gets neither word.
func TestATagRenameSaysWhatItsUserOnlyReads(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\n[[tasks: tag=both]]\n",
		"dev/b": "# B\n\n[[tasks: tag=both]]\n\n[[tasks: tag=theirs]]\n"})
	gitDoorSpaceFile(t, wk, "dev", "members = bob:owns, alice:reads\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol") // the file taken up
	kept, only := html.EscapeString(pages.TagRenamedInPartSaid("", true)), html.EscapeString("The tag can't be renamed: all it would change is in tasks and pages you can read but not change")
	rename := func(user, tag, name string) (to, body string) {
		w := saveChangedPost(wk, user, "/tasks/rename", url.Values{"tag": {tag}, "new_name": {name}}, underPagesLock(web(wk), web(wk).renameTagRoute))
		to = w.Header().Get("Location")
		return to, team15aGet(t, wk, user, to).Body.String()
	}
	if to, body := rename("alice", "theirs", "new"); to != "/tasks?tag=theirs&rename_name=new" || !strings.Contains(body, only) {
		t.Errorf("a tag alice only reads: to %s, which doesn't say why:\n%s", to, body)
	}
	if to, body := rename("carol", "theirs", "new"); to != "/tasks?tag=theirs&rename_name=new" || strings.Contains(body, only) {
		t.Errorf("a tag carol doesn't see: to %s, or she is told of it", to)
	}
	if to, body := rename("alice", "both", "shared"); to != "/tasks?tag=shared&kept=1" || !strings.Contains(body, kept) {
		t.Errorf("a tag alice reads in dev too: to %s, which doesn't say so:\n%s", to, body)
	}
	if to, body := rename("carol", "shared", "again"); to != "/tasks?tag=again" || strings.Contains(body, kept) {
		t.Errorf("carol, not in dev: to %s, or she is told some is kept", to)
	}
}
