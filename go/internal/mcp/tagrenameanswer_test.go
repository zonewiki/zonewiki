package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/spaces"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki/wikitest"
)

// rename_task_tag says one commit only where it made one, the commits
// per space where it made several, and a rename made in some spaces only
// as that.
func TestTagRenameAnswerSaysItsCommits(t *testing.T) {
	t.Parallel()
	if got := tagRenameAnswer("Renamed tag #a to #b", 1, nil, 0, 1, "", unversioned{}); got != "Renamed tag #a to #b, in one commit: 1 task." {
		t.Errorf("one store: %q", got)
	}
	left := pages.TagRenamedInPartSaid(storage.LeftFailed, false, 0)
	got := tagRenameAnswer("Renamed tag #a to #b", 2, []string{"x", "y"}, 0, 2, left, unversioned{})
	if !strings.HasPrefix(got, "Renamed tag #a to #b, in 2 commits, one per space kept apart: 2 tasks, 2 pages (x, y). ") || !strings.Contains(got, left) {
		t.Errorf("two stores, made in part: %q", got)
	}
}

// rename_task_tag says that some keep the old tag to who reads them but
// can't change them, and refuses a tag only on such in the web dialog's
// words; who isn't in their space hears what they would without it.
func TestTagRenameToolSaysWhatItsUserOnlyReads(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\n[[tasks: tag=both]]\n",
		"dev/b": "# B\n\n[[tasks: tag=both]]\n\n[[tasks: tag=theirs]]\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol")
	entries, err := spaces.ParseSpaceEntries(wk.Store.Settings(), "bob:owns, alice:reads")
	if err == nil {
		err = wk.Access.SetSpaceMembers("", "dev", entries)
	}
	if err != nil {
		t.Fatal(err)
	}
	tl, ph := toolsFor(wk), sharedtest.HoldPages(t, wk.Shared)
	renamed := func(from, to string, kept bool) string {
		return tagRenameAnswer("Renamed tag #"+from+" to #"+to, 0, []string{"main/a"}, 0, 1, pages.TagRenamedInPartSaid("", kept, 0), unversioned{})
	}
	for _, c := range []struct{ user, tag, name, want string }{
		{"alice", "theirs", "new", "The tag can't be renamed: all it would change is in tasks, pages and tabs you can read but not change"},
		{"carol", "theirs", "new", "There is no such tag: no task, page or filter tab you see has it"},
		{"alice", "both", "new", renamed("both", "new", true)},
		{"carol", "new", "both", renamed("new", "both", false)},
		{"carol", "both", "new", renamed("both", "new", false)},
	} {
		got, err := tl.renameTaskTag(ph, jsonobj.Obj{"tag": json.RawMessage(`"` + c.tag + `"`), "new_tag": json.RawMessage(`"` + c.name + `"`)}, "", access.AsUser(c.user))
		if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s, #%s to #%s:\n got %s\nwant %s", c.user, c.tag, c.name, got, c.want)
		}
	}
}

// rename_task_tag says how many tabs and tags of new tasks it changed, and
// how many of those its user sees kept the old tag; who isn't in the space
// that keeps them isn't told.
func TestTagRenameToolCountsTheSettings(t *testing.T) {
	t.Parallel()
	const one = "Renamed tag #a to #b, in one commit: 0 tasks, 1 filter tab or setting for new tasks."
	if got := tagRenameAnswer("Renamed tag #a to #b", 0, nil, 1, 1, "", unversioned{}); got != one {
		t.Errorf("one: %q", got)
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\n[[tasks: tag=old]]\n", "dev/b": "# B\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol")
	entries, err := spaces.ParseSpaceEntries(wk.Store.Settings(), "bob:owns, alice:reads")
	if err == nil {
		err = wk.Access.SetSpaceMembers("", "dev", entries)
	}
	if err != nil {
		t.Fatal(err)
	}
	list := func(owners string) *string {
		text := `{"lists": [{"name": "l", "owners": [` + owners + `], "new": "old", "tabs": [{"name": "T", "filter": "#old"}]}]}`
		return &text
	}
	wikitest.LandTexts(t, wk, "bob", "Add a list", map[string]*string{"main/_tasks/lists.json": list(`"alice", "carol"`)})
	wikitest.LandTexts(t, wk, "bob", "Add a list", map[string]*string{"dev/_tasks/lists.json": list(`"bob"`)})
	tl, ph := toolsFor(wk), sharedtest.HoldPages(t, wk.Shared)
	for _, c := range []struct {
		user, tag, name string
		kept            int
	}{{"alice", "old", "new", 2}, {"carol", "new", "newer", 0}} {
		got, err := tl.renameTaskTag(ph, jsonobj.Obj{"tag": json.RawMessage(`"` + c.tag + `"`), "new_tag": json.RawMessage(`"` + c.name + `"`)}, "", access.AsUser(c.user))
		want := tagRenameAnswer("Renamed tag #"+c.tag+" to #"+c.name, 0, []string{"main/a"}, 2, 1, pages.TagRenamedInPartSaid("", false, c.kept), unversioned{})
		if err != nil || got != want || !strings.Contains(got, ", 2 filter tabs or settings for new tasks") {
			t.Errorf("%s: %v\n got %s\nwant %s", c.user, err, got, want)
		}
	}
}
