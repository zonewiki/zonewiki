package web

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// draftNoteWiki: a git wiki of alice and bob whose pages are committed
// as given, and its server.
func draftNoteWiki(t *testing.T, pages map[string]string) (*wiki.Wiki, *Server) {
	t.Helper()
	wikitest.OnDiskOnly(t, "drafts noted by the git store's Land, a hand edit on disk")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for slug, text := range pages {
		wikitest.WritePageNow(t, wk, slug, text)
		paths = append(paths, filepath.Join(wk.Store.Cfg.Data, slug+".md"))
	}
	if err := wikitest.LandFiles(wk, "", "Add the pages", paths...); err != nil {
		t.Fatal(err)
	}
	return wk, web(wk)
}

// draftNoteRow: sv's file row of slug for rq, in the view (commits) or
// the editor.
func draftNoteRow(sv *Server, rq *shared.Req, slug string, commits bool) fileRowView {
	return sv.fileRow(rq, pageFrame{Slug: slug}, sv.wk.Access.PagePathKey(slug), "# "+slug+"\n", commits)
}

// A page's text not yet in a version says whose edits it is in place of
// "uncommitted": the reader's own with Continue editing and Save as a
// version, another's by name with the changes a link away, a visitor's
// unnamed. Nothing to a visitor reading, in sharing mode or in the
// editor, and nothing where the draft is ticks alone or no writer is
// noted (a hand edit): there the row says "uncommitted" as before.
func TestDraftNoteSaysWhoseEdits(t *testing.T) {
	wk, sv := draftNoteWiki(t, map[string]string{"p": "# P\n", "v": "# V\n", "t": "# T\n\n- [ ] one\n", "h": "# H\n"})
	wikitest.AutoSaveAs(t, wk, "bob", "p", "# P\n\nbob typed\n")
	wikitest.AutoSaveAs(t, wk, store.Visitor, "v", "# V\n\na visitor typed\n")
	wikitest.AutoSaveAs(t, wk, "bob", "t", "# T\n\n- [x] one <!--d:2026-12-17T09:00:00-->\n")
	wikitest.WritePageNow(t, wk, "h", "# H\n\nby hand\n")
	alice, bob := &shared.Req{User: asker.User("alice")}, &shared.Req{User: asker.User("bob")}
	for _, c := range []struct {
		name    string
		rq      *shared.Req
		slug    string
		commits bool
		want    *draftView
	}{
		{"own", bob, "p", true, &draftView{Own: true, Slug: "p", Edit: true}},
		{"another's", alice, "p", true, &draftView{By: "bob", Slug: "p"}},
		{"a visitor's", alice, "v", true, &draftView{Slug: "v"}},
		{"a visitor reading", &shared.Req{User: asker.User(store.Visitor)}, "p", true, nil},
		{"sharing mode", &shared.Req{User: asker.User("alice"), Sharing: true}, "p", true, nil},
		{"in the editor", alice, "p", false, nil},
		{"ticks alone", alice, "t", true, nil},
		{"no writer noted", alice, "h", true, nil},
	} {
		row := draftNoteRow(sv, c.rq, c.slug, c.commits)
		if (row.Draft == nil) != (c.want == nil) || row.Draft != nil && *row.Draft != *c.want {
			t.Errorf("%s: %+v, want %+v", c.name, row.Draft, c.want)
		}
		if c.commits && c.rq.User.Name != store.Visitor && row.Commit == nil {
			t.Errorf("%s: no Commit for a page not committed", c.name)
		}
	}
	other := string(macro("file_row", draftNoteRow(sv, alice, "p", true)))
	if !strings.Contains(other, "bob's edits, not saved yet") || !strings.Contains(other, `href="/diff-uncommitted/p"`) || strings.Contains(other, "uncommitted</") {
		t.Errorf("another's draft's row: %s", other)
	}
	own := string(macro("file_row", draftNoteRow(sv, bob, "p", true)))
	if !strings.Contains(own, "Your edits, not saved yet") || !strings.Contains(own, `href="/edit/p"`) || !strings.Contains(own, ">Save as a version</button>") {
		t.Errorf("one's own draft's row: %s", own)
	}
	if hand := string(macro("file_row", draftNoteRow(sv, alice, "h", true))); !strings.Contains(hand, " — uncommitted") || strings.Contains(hand, "not saved yet") {
		t.Errorf("a hand edit's row: %s", hand)
	}
}

// Where the store can't say who wrote a draft no name is shown, never a
// guess; nor where none is noted.
func TestDraftNoteNamesNoOneItCantTell(t *testing.T) {
	t.Parallel()
	if d := draftBy("alice", "bob", errors.New("the store is closed")); d != nil {
		t.Errorf("a writer the store couldn't read: %+v", d)
	}
	if d := draftBy("alice", "", nil); d != nil {
		t.Errorf("no writer: %+v", d)
	}
}
