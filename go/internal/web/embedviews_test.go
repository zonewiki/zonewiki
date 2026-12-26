package web

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// A public wiki's visitor, who sees no task, reads a page as without its
// [[tasks: …]]: no list, no placeholder, no embed's text, and no task's
// title in a [[task:…]]'s place; a signed-in reader of the same page gets
// the list and the chip, but of another member's private task no title:
// alice gets hers, bob not. The side column's headings say the same titles.
func TestAVisitorsPageShowsNoList(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	var task, private *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Zzvisible title", false)
		private = wikitest.NewTask(ph, t, wk, "alice", "Zzprivate title", true)
	})
	text := "# P\n\n[[tasks: list=team]]\n\nText [[tasks:]] and [[task:" + task.ID[:8] + "]].\n\n## [[task:" + task.ID[:8] + "]]\n\n[[task:" + private.ID[:8] + "]]\n\n## [[task:" + private.ID[:8] + "]]\n"
	var toc []render.TOCEntry
	column := func() string { // of the last render, which adds to toc
		defer func() { toc = nil }()
		return strings.Join(labelsOf(toc), "|")
	}
	noTask := "task " + task.ID[:8]
	noPrivate := "task " + private.ID[:8]
	for _, o := range []RenderOpts{{}, {Page: "notes/x"}, {Page: "notes/x", EditSlug: "notes/x"}} {
		o.HeadingIDs, o.TOC = render.HeadingAsID, &toc
		got := web(wk).renderMd(&shared.Req{User: access.AsUser(store.Visitor)}, text, o)
		for _, no := range []string{`class="tasks-app"`, "ZONETASKSPLACEHOLDER", "[[tasks", "Zzvisible title", "Zzprivate title", "list=team"} {
			if strings.Contains(got, no) {
				t.Errorf("%+v: a visitor's page has %q:\n%s", o, no, got)
			}
		}
		if got := column(); got != noTask+"|"+noPrivate {
			t.Errorf("a visitor's side column: %q", got)
		}
		for user, second := range map[string]string{"alice": "Zzprivate title", "bob": noPrivate} {
			got := web(wk).renderMd(&shared.Req{User: access.AsUser(user)}, text, o)
			if !strings.Contains(got, `class="tasks-app"`) || !strings.Contains(got, "Zzvisible title") {
				t.Errorf("%+v: %s's page has no list or chip:\n%s", o, user, got)
			}
			if has := strings.Contains(got, "Zzprivate title"); has != (user == "alice") {
				t.Errorf("%+v: %s's page has the title of alice's private task: %v\n%s", o, user, has, got)
			}
			if got := column(); got != "Zzvisible title|"+second {
				t.Errorf("%s's side column: %q", user, got)
			}
		}
	}
}

// Who is taken off a space reads its task's title no more, neither in a
// page's article nor in its side column, though the page showed them before.
func TestAPageShowsNoTaskOfASpaceItsReaderLost(t *testing.T) {
	t.Parallel()
	d := newAtOnceWiki(t)
	ref := "[[task:" + d.task[:8] + "]]"
	shows := func(user string) (article, column bool) {
		var toc []render.TOCEntry
		got := web(d.wk).renderMd(&shared.Req{User: access.AsUser(user)}, "# P\n\nText "+ref+"\n\n## "+ref+"\n",
			RenderOpts{Page: "main/x", HeadingIDs: render.HeadingAsID, TOC: &toc})
		return strings.Contains(got, "a wall"), strings.Contains(strings.Join(labelsOf(toc), "|"), "a wall")
	}
	for _, user := range []string{"alice", "bob"} {
		if article, column := shows(user); !article || !column {
			t.Fatalf("%s, in dev: the title in the article %v, in the side column %v", user, article, column)
		}
	}
	d.change("alice", "/spaces/dev/members", url.Values{"members": {"alice:owns"}, "was": {"alice:owns, bob:writes"}})
	for user, in := range map[string]bool{"alice": true, "bob": false} {
		if article, column := shows(user); article != in || column != in {
			t.Errorf("%s, once bob is taken off dev: the title in the article %v, in the side column %v, not %v", user, article, column, in)
		}
	}
}

// labelsOf: the side column's labels.
func labelsOf(toc []render.TOCEntry) (labels []string) {
	for _, e := range toc {
		labels = append(labels, e.Label)
	}
	return labels
}

// A page's [[task:…]]s: a row where one is alone in its item, its overdue
// date on the chip, in the side column its title, or "task" and the id where
// there is none; a token the text itself has stays as written. The sources
// come last in the side column. A new task typed under a [[tasks:]] of the
// main space starts in its general list, offered before it is made.
func TestAPagesTasksInItsArticleAndSideColumn(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.Clock(t, wk, time.Date(2026, 3, 4, 10, 0, 0, 0, time.Local))
	wikitest.WithUsers(t, wk, "alice")
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, t, wk, "alice", "Late task", false, "due_date", "2026-03-01")
	})
	ref := "[[task:" + task.ID[:8] + "]]"
	text := "---\nsources: [\"[s](http://x)\"]\n---\n# P\n\n- " + ref + "\n- text\n\n## About " + ref + "\n\n## Gone [[task:ffff0000]]\n\n## Odd \ue0029\ue003\n"
	var toc []render.TOCEntry
	sv, rq := web(wk), &shared.Req{User: access.AsUser("alice")}
	got := sv.renderMd(rq, text, RenderOpts{Page: "main/notes/x", HeadingIDs: render.HeadingAsID, TOC: &toc})
	for _, want := range []string{`<li class="task-ref-item"><span class="task-ref"`, "<li>text</li>", `task-ref-due overdue" title="Due 2026-03-01"`,
		"Odd \ue0029\ue003", `<h2 id="sources">Sources</h2>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in the page:\n%s", want, got)
		}
	}
	if got := strings.Join(labelsOf(toc), "|"); got != "About Late task|Gone task ffff0000|Odd \ue0029\ue003|Sources" {
		t.Errorf("the side column: %q", got)
	}
	lists := wk.Tasks.TaskListsFor(rq)
	general, made, choices := sv.embedNewList(rq, appView{kind: viewAll, page: "main/notes/x", home: "main"}, lists)
	if _, there := lists[general]; general == "" || made || there || choices[general].Ref != general || len(choices) != len(lists)+1 {
		t.Errorf("a new task's list: %q, made %v, of %v; the lists there: %v", general, made, choices, lists)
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
	t.Parallel()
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
	t.Parallel()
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
