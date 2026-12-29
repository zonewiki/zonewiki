package web

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"

	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// editFrameChip: the count of the breadcrumb's backlinks chip in body, ""
// without one.
func editFrameChip(body string) string {
	if m := regexp.MustCompile(`class="bl-count">← (\d+)<`).FindStringSubmatch(body); m != nil {
		return m[1]
	}
	return ""
}

// The editor's frame (frameEditor) shows its user no more than the view
// does: Bob's private page that links to the shared page x is in neither
// the view's nor the editor's rails or chip for Alice, who sees the shared
// page y that links there in both; Bob sees his page in both. The editor
// has no Commit in its file row, and its own ⋯ menu. A viewer, who reads x,
// gets no editor and no frame.
func TestEditFrameShowsWhatTheViewShows(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"main/x":                          "# X\n\nShared.\n",
		"main/y":                          "# Y\n\nSee [[x]].\n",
		layouttest.Own("bob", "moonbeam"): "# Moonbeam plan\n\nSee [[/main/x]].\n",
		layouttest.Own("bob", "index"):    "# Bob\n",
		layouttest.Own("alice", "index"):  "# Alice\n",
		layouttest.Own("carol", "index"):  "# Carol\n",
	})
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleViewer
	storetest.GitOn(t, wk.Store) // the view's menu has History and Watch
	for _, c := range []struct {
		who, chip string
		sees      bool
	}{{"alice", "1", false}, {"bob", "2", true}} {
		view, edit := team15aGet(t, wk, c.who, "/page/main/x"), team15aGet(t, wk, c.who, "/edit/main/x")
		if view.Code != http.StatusOK || edit.Code != http.StatusOK {
			t.Fatalf("%s: view %d, edit %d", c.who, view.Code, edit.Code)
		}
		for name, body := range map[string]string{"view": view.Body.String(), "edit": edit.Body.String()} {
			if !strings.Contains(body, `href="/page/main/y"`) {
				t.Errorf("%s's %s: no backlink from y", c.who, name)
			}
			if strings.Contains(body, "Moonbeam") != c.sees {
				t.Errorf("%s's %s: Bob's page shown %v", c.who, name, !c.sees)
			}
			if got := editFrameChip(body); got != c.chip {
				t.Errorf("%s's %s: chip %q, want %q", c.who, name, got, c.chip)
			}
		}
		if !strings.Contains(view.Body.String(), `menu-watch"`) || !strings.Contains(view.Body.String(), `href="/history/main/x"`) {
			t.Errorf("%s's view menu: no Watch or History", c.who)
		}
		b := edit.Body.String()
		if strings.Contains(b, "commit-file-form") {
			t.Errorf("%s's editor has Commit", c.who)
		}
		// The ⋯ is the editor's: the switch, Rename… and Delete…, coming
		// back to the editor; none of the view's other items or dialogs.
		for _, want := range []string{`id="editor-switch-item"`, `data-action="rename"`, `data-action="delete"`, `name="from" value="edit"`, `id="page-delete-dialog"`} {
			if !strings.Contains(b, want) {
				t.Errorf("%s's editor menu: no %s", c.who, want)
			}
		}
		for _, not := range []string{`data-action="print"`, `href="/history/main/x"`, `id="present-btn"`, `menu-watch"`, `data-action="tell"`, `data-action="privacy"`, `value="page"`} {
			if strings.Contains(b, not) {
				t.Errorf("%s's editor menu has the view's %s", c.who, not)
			}
		}
	}
	if v := team15aGet(t, wk, "carol", "/page/main/x"); v.Code != http.StatusOK {
		t.Fatalf("carol's view: %d", v.Code)
	}
	edit := team15aGet(t, wk, "carol", "/edit/main/x")
	if edit.Code != http.StatusForbidden {
		t.Errorf("carol's editor: %d", edit.Code)
	}
	if b := edit.Body.String(); strings.Contains(b, `href="/page/main/y"`) || strings.Contains(b, "bl-count") || strings.Contains(b, "editor-textarea") {
		t.Error("carol's refused editor shows a frame or the editor")
	}
}

// The title is edited in place (TitleInText) where the editor opens a
// whole page whose text starts with its # title, after frontmatter and
// blank lines: the frame has no h1. A section, a new page, a chat page
// (always in markdown, its frontmatter first) and a text without a title
// first keep the frame's h1. The buttons are in the editor's bar, with
// the formatting bar, not in the header. The saved page's file row comes
// along above the title, read-only, who sees the page first in it; no
// meta row with the frontmatter's tags and tldr, which the text shows.
func TestEditFrameLeavesTheTitleToTheText(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		layouttest.Own("alice", "titled"): "# Titled page\n\nText.\n\n## Part\n\nMore.\n",
		layouttest.Own("alice", "front"):  "---\ntags: [shed]\n---\n\n# Front page\n\nText.\n",
		layouttest.Own("alice", "plain"):  "---\ntldr: Short.\n---\nJust text.\n\n# Late title\n",
		layouttest.Own("alice", "index"):  "# Alice\n",
		layouttest.Own("alice", "chat"):   "---\nchat: true\n---\n# Chat page\n\nMe: hi\n",
	})
	wikitest.WithUsers(t, wk, "alice")
	frameH1 := regexp.MustCompile(`<header class="page-header frame-header">\s*<h1>`)
	for _, c := range []struct {
		target, tag string
		inText      bool
	}{
		{"/edit/~/alice/home/titled", "", true},
		{"/edit/~/alice/home/front", "shed", true},
		{"/edit/~/alice/home/plain", "Short.", false},
		{"/edit/~/alice/home/chat", "", false},
		{"/edit/~/alice/home/titled?section=1", "", false},
		{"/edit/~/alice/home/new-one", "", false},
	} {
		w := team15aGet(t, wk, "alice", c.target)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d", c.target, w.Code)
		}
		b := w.Body.String()
		if got := !frameH1.MatchString(b); got != c.inText {
			t.Errorf("%s: frame's h1 left out %v, want %v", c.target, got, c.inText)
		}
		if got := strings.Contains(b, " title-in-text"); got != c.inText {
			t.Errorf("%s: title in text %v, want %v", c.target, got, c.inText)
		}
		bar := regexp.MustCompile(`(?s)<div class="edit-bar">\s*<div class="page-header-actions">.*? aria-label="Done" disabled>.*?</button>.*?</div>\s*<div class="format-bar" id="format-bar"`)
		if !bar.MatchString(b) || strings.Count(b, `class="page-header-actions"`) != 1 || strings.Count(b, `id="format-bar"`) != 1 {
			t.Errorf("%s: the buttons and the formatting bar aren't in the editor's bar alone", c.target)
		}
		// Between the bar and the title, as the view has it above its title.
		row := regexp.MustCompile(`(?s)<div class="page-file-row">(.*?)</div>\s*<header class="page-header frame-header">`).FindStringSubmatch(b)
		if row == nil {
			t.Fatalf("%s: no file row above the title", c.target)
		}
		if !strings.Contains(row[1], `</svg> Private: only you see this page.</a>`) || !strings.Contains(row[1], `<a class="page-seen" href="/private"><svg class="ic" data-ic="private"`) || strings.Count(b, `class="page-seen"`) != 1 {
			t.Errorf("%s: the row doesn't say who sees the page, once: %s", c.target, row[1])
		}
		// The frontmatter's tags and tldr are the text's, shown and
		// changed there: the editor has no meta row (a second, stale copy).
		if strings.Contains(b, `class="page-meta-wrapper"`) || c.tag != "" && (strings.Contains(row[1], c.tag) || !strings.Contains(b, c.tag)) {
			t.Errorf("%s: a meta row, or %q in the file row, or not in the text: %s", c.target, c.tag, row[1])
		}
	}
}

// A page's Edit and ⋯ come once, before its file row and title, so Tab goes
// from the breadcrumb to them; a page from the uncommitted list has its own
// buttons in the header, after the title.
func TestAPagesButtonsComeBeforeItsFileRow(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{layouttest.Own("alice", "shed"): "# Shed\n\nText.\n"})
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Cfg.Caps.History = true
	for target, want := range map[string]string{
		"/page/~/alice/home/shed":                  `(?s)<div class="page-top">\s*<div class="page-header-actions">\s*<a href="/edit/[^"]*" class="btn btn-head">Edit</a>\s*<button[^>]* class="btn page-menu-btn".*?</button>\s*</div>\s*<div class="page-file-row">.*?</div>\s*<header class="page-header frame-header">\s*<h1>Shed</h1>\s*</header>`,
		"/page/~/alice/home/shed?from=uncommitted": `(?s)<header class="page-header frame-header">\s*<h1>Shed</h1>\s*<div class="page-header-actions">.*?← Uncommitted</a>\s*</div>\s*</header>`,
	} {
		w := team15aGet(t, wk, "alice", target)
		if b := w.Body.String(); w.Code != http.StatusOK || !regexp.MustCompile(want).MatchString(b) || strings.Count(b, `class="page-header-actions"`) != 1 {
			t.Errorf("%s: %d, the buttons aren't in their place, once: %s", target, w.Code, b)
		}
	}
}
