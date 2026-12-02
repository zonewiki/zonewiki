package main

import (
	"os"
	"slices"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Dates as <time> elements the browser shows in the wiki's locale (js/util.js
// localizeDates); another year's with its year, date-format = iso as ISO.
func TestShortDate(t *testing.T) {
	wk := wikitest.New(t, nil)
	for _, c := range [][3]string{
		{"2026-10-05", "2026-10-18", `<time class="local-date" datetime="2026-10-05">Oct 5</time>`},
		{"2025-10-05T09:30", "2026-10-18", `<time class="local-date" datetime="2025-10-05">Oct 5, 2025</time>`},
		{"<b>", "2026-10-18", "&lt;b&gt;"},
	} {
		if got := web(wk).shortDate(c[0], c[1]); got != c[2] {
			t.Errorf("shortDate(%q) = %q, want %q", c[0], got, c[2])
		}
	}
	wk.Settings().DateFormat = "iso"
	if got := web(wk).shortDate("2026-10-05T09:30", "2026-10-18"); got != `<time class="local-date" datetime="2026-10-05">2026-10-05</time>` {
		t.Errorf("iso: %q", got)
	}
}

// ownList: user's private list "own", made when it isn't there.
func ownList(t *testing.T, wk *wiki.Wiki, user string) string {
	t.Helper()
	if _, ok := wk.TaskLists(wiki.AsUser(user))["own"]; !ok {
		if _, err := wk.CreateListOp(wiki.AsUser(user), "own", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "own"
}

// teamList: the shared list "team", made when it isn't there.
func teamList(t *testing.T, wk *wiki.Wiki, user string) string {
	t.Helper()
	if _, ok := wiki.ResolveList("team", wk.TaskLists(wiki.AsUser(user))); !ok {
		if _, err := wk.CreateListOp(wiki.AsUser(user), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	return "team"
}

// newTestTask creates a task as user through the API's path; private asks
// for it to be theirs alone: in their private list "own". With users a
// shared task is always in a list: one that isn't private and names none
// (more: "list") is in the shared list "team"; pass "list", "" for the
// user's Inbox. Without users it is in no list.
func newTestTask(t *testing.T, wk *wiki.Wiki, user, title string, private bool, more ...string) *wiki.Task {
	t.Helper()
	data := wiki.JSONObj{}
	data.Set("title", title)
	if private {
		data.Set("list", ownList(t, wk, user))
	} else if wk.InboxOwner(wiki.AsUser(user)) != "" && !slices.Contains(more, "list") {
		data.Set("list", teamList(t, wk, user))
	}
	for i := 0; i+1 < len(more); i += 2 {
		data.Set(more[i], more[i+1])
	}
	task, err := wk.CreateTask(wiki.AsUser(user), data, "Create task")
	if err != nil {
		t.Fatal(err)
	}
	return task
}

func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}
