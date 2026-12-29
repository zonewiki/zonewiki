package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki/wikitest"
)

// A tag's rename made in some spaces only goes to the tag's view with
// renamed=<why>, and the view says so below its heading; made whole it
// goes there plainly and says nothing.
func TestTagRenamedInPartSaidOnTheTagsView(t *testing.T) {
	t.Parallel()
	if got := tagRenamedTo("#new", "", false, 0); got != "/tasks?tag=new" {
		t.Errorf("made whole: %q", got)
	}
	if got := tagRenamedTo("new", storage.LeftOldChanged, false, 0); got != "/tasks?tag=new&renamed=old+changed" {
		t.Errorf("made in part: %q", got)
	}
	wk := tagUndoChangedWiki(t)
	for why, reason := range map[string]string{"uncommitted": "commit it there, then rename", "new+changed": "changed meanwhile", "old+changed": "changed meanwhile", "failed": "a write failed"} {
		if body := team15aGet(t, wk, "alice", "/tasks?tag=old&renamed="+why).Body.String(); !strings.Contains(body, `id="tag-renamed-in-part"`) || !strings.Contains(body, reason) {
			t.Errorf("%s: the tag's view doesn't say it was renamed in part:\n%s", why, body)
		}
	}
	for _, at := range []string{"", "&renamed=left"} { // no word of today's
		if body := team15aGet(t, wk, "alice", "/tasks?tag=old"+at).Body.String(); strings.Contains(body, `id="tag-renamed-in-part"`) {
			t.Errorf("the tag's view says a rename in part at %q", at)
		}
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
	kept, only := html.EscapeString(pages.TagRenamedInPartSaid("", true, 0)), html.EscapeString("The tag can't be renamed: all it would change is in tasks, pages and tabs you can read but not change")
	rename := func(user, tag, name string) (to, body string) {
		w := postForm(underPagesLock(web(wk), web(wk).renameTagRoute), user, "/tasks/rename", "main/p", url.Values{"tag": {tag}, "new_name": {name}})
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

// The Rename tag… dialog says how many tabs and tags of new tasks its user
// sees but can't change, and the new tag's view how many kept the old one
// (kept_tabs, a whole number). Sharing her screen, or where she can't write
// tasks or the count isn't known, neither says a number; who isn't in the
// space is told of none.
func TestATagRenameSaysTheSettingsKept(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\n[[tasks: tag=old]]\n", "dev/b": "# B\n"})
	gitDoorSpaceFile(t, wk, "dev", "members = bob:owns, alice:reads\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol") // the file taken up
	registry := func(text string) {
		t.Helper()
		wikitest.LandTexts(t, wk, "bob", "Set dev's lists", map[string]*string{"dev/_tasks/lists.json": &text})
	}
	registry(`{"lists": [{"name": "l", "owners": ["bob"], "new": "old", "tabs": [{"name": "T", "filter": "#old"}]}]}`)
	const line = `id="tag-rename-kept"`
	says := func(user, target, want string, is bool) {
		t.Helper()
		if body := team15aGet(t, wk, user, target).Body.String(); strings.Contains(body, want) != is {
			t.Errorf("%s at %s, %q there: %v, want %v", user, target, want, !is, is)
		}
	}
	says("alice", "/tasks?tag=old", line+">2 filter tabs or settings for new tasks that you can't change keep the old name.", true)
	says("carol", "/tasks?tag=old", line, false)
	says("alice", "/tasks?tag=other", line, false)
	menu := func(sharing, write bool) *tasksPageView {
		v := &tasksPageView{Write: write}
		web(wk).tagMenuOf(&shared.Req{User: access.AsUser("alice"), Sharing: sharing}, url.Values{"tag": {"old"}, "kept_tabs": {"2"}}, v, "all")
		return v
	}
	if v := menu(false, true); v.SettingsKept != 2 || v.RenamedInPart != pages.TagRenamedInPartSaid("", false, 2) {
		t.Errorf("alice's view: %d kept, says %q", v.SettingsKept, v.RenamedInPart)
	}
	if v := menu(true, true); v.SettingsKept != 0 || v.RenamedInPart != "" {
		t.Errorf("sharing: %d kept, says %q", v.SettingsKept, v.RenamedInPart)
	}
	if v := menu(false, false); v.SettingsKept != 0 {
		t.Errorf("who can't rename: %d kept", v.SettingsKept)
	}
	w := postForm(underPagesLock(web(wk), web(wk).renameTagRoute), "alice", "/tasks/rename", "main/p", url.Values{"tag": {"old"}, "new_name": {"new"}})
	if to := w.Header().Get("Location"); to != "/tasks?tag=new&kept_tabs=2" {
		t.Errorf("renamed, to %s", to)
	}
	says("alice", "/tasks?tag=new&kept_tabs=2", html.EscapeString(pages.TagRenamedInPartSaid("", false, 2)), true)
	says("alice", "/tasks?tag=new&kept_tabs=two", `id="tag-renamed-in-part"`, false)
	registry(`{"lists": [`)
	says("alice", "/tasks?tag=old", line, false)
	// The rename refuses then, in the words of every write that can't read a registry.
	w = postForm(underPagesLock(web(wk), web(wk).renameTagRoute), "alice", "/tasks/rename", "main/p", url.Values{"tag": {"new"}, "new_name": {"newer"}})
	if body := strings.TrimSpace(w.Body.String()); w.Code != http.StatusServiceUnavailable || body != taskfiles.ErrCorrupt.Error() {
		t.Errorf("a broken registry: %d %s", w.Code, body)
	}
}
