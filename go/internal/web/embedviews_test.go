package web

import (
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// A public wiki's visitor, who sees no task, reads a page as without its
// [[tasks: …]]: no list, no placeholder, no embed's text, and no task's
// title in a [[task:…]]'s place; a signed-in reader of the same page gets
// the list and the chip, but of another member's private task no title:
// alice gets hers, bob not.
func TestAVisitorsPageShowsNoList(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	var task, private *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Zzvisible title", false)
		private = wikitest.NewTask(ph, t, wk, "alice", "Zzprivate title", true)
	})
	text := "# P\n\n[[tasks: list=team]]\n\nText [[tasks:]] and [[task:" + task.ID[:8] + "]].\n\n## [[task:" + task.ID[:8] + "]]\n\n[[task:" + private.ID[:8] + "]]\n"
	for _, o := range []RenderOpts{{}, {Page: "notes/x"}, {Page: "notes/x", EditSlug: "notes/x"}} {
		got := web(wk).renderMd(&shared.Req{User: access.AsUser(store.Visitor)}, text, o)
		for _, no := range []string{`class="tasks-app"`, "ZONETASKSPLACEHOLDER", "[[tasks", "Zzvisible title", "Zzprivate title", "list=team"} {
			if strings.Contains(got, no) {
				t.Errorf("%+v: a visitor's page has %q:\n%s", o, no, got)
			}
		}
		for _, user := range []string{"alice", "bob"} {
			got := web(wk).renderMd(&shared.Req{User: access.AsUser(user)}, text, o)
			if !strings.Contains(got, `class="tasks-app"`) || !strings.Contains(got, "Zzvisible title") {
				t.Errorf("%+v: %s's page has no list or chip:\n%s", o, user, got)
			}
			if has := strings.Contains(got, "Zzprivate title"); has != (user == "alice") {
				t.Errorf("%+v: %s's page has the title of alice's private task: %v\n%s", o, user, has, got)
			}
		}
	}
}

// embedViewsKind: a kind of embed the web has no view of.
type embedViewsKind struct{}

func (embedViewsKind) Name() string                              { return "chat" }
func (embedViewsKind) Pattern() *regexp.Regexp                   { return regexp.MustCompile(`\[\[chat:([^\]]*)\]\]`) }
func (embedViewsKind) Refs(string) []embeds.Ref                  { return nil }
func (embedViewsKind) Rewrite(text string, _ embeds.Move) string { return text }
func (embedViewsKind) Words(_ embeds.Site, text string) string   { return text }
func (embedViewsKind) ForReaders() bool                          { return false }
func (embedViewsKind) Inline() bool                              { return false }

// The web has a view of each kind of the wiki's registry, in its order, a
// [[task:…]]'s read in notes too; a kind it has no view of stops it
// (viewsOf panics), so no kind is half there.
func TestEveryKindOfEmbedHasAView(t *testing.T) {
	wk := wikitest.New(t, nil)
	sv := web(wk)
	var got []string
	for _, v := range sv.views {
		got = append(got, v.Kind()+map[bool]string{true: " inline", false: ""}[v.inline])
	}
	if strings.Join(got, ",") != "tasks,task inline" {
		t.Errorf("views: %v", got)
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "chat") {
			t.Errorf("a kind with no view: %v", r)
		}
	}()
	sv.viewsOf(embeds.Of(append(wk.Pages.Kinds.All(), embedViewsKind{})...))
}

// A text's tokens are the page's own, to a reader and to a visitor, and
// none is left in the words made of it.
func TestEmbedTokensAreThePagesOwn(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	text := "a" + strings.Repeat(" [[tasks: list=team]] [[task:0123abcd]]", 11) + " [[tasks:]] \ue0027\ue003 b"
	for _, user := range []string{"alice", store.Visitor} {
		rq := &shared.Req{User: access.AsUser(user)}
		page, _ := sv.maskEmbeds(rq, text, viewSite{Page: "main/x"}, false)
		masked, without := sv.embedTokens(rq, text)
		if masked != page {
			t.Errorf("%s: %q; the page's: %q", user, masked, page)
		}
		if words := strings.Join(strings.Fields(without(masked)), " "); words != "a b" {
			t.Errorf("%s: left %q", user, words)
		}
	}
}
