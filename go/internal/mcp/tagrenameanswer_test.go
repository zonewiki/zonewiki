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
	"zonewiki/internal/wiki/wikitest"
)

// rename_task_tag says one commit only where it made one, the commits
// per space where it made several, and a rename made in some spaces only
// as that.
func TestTagRenameAnswerSaysItsCommits(t *testing.T) {
	t.Parallel()
	if got := tagRenameAnswer("Renamed tag #a to #b", 1, nil, 1, "", unversioned{}); got != "Renamed tag #a to #b, in one commit: 1 task." {
		t.Errorf("one store: %q", got)
	}
	left := pages.TagRenamedInPartSaid("later", false)
	got := tagRenameAnswer("Renamed tag #a to #b", 2, []string{"x", "y"}, 2, left, unversioned{})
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
		return tagRenameAnswer("Renamed tag #"+from+" to #"+to, 0, []string{"main/a"}, 1, pages.TagRenamedInPartSaid("", kept), unversioned{})
	}
	for _, c := range []struct{ user, tag, name, want string }{
		{"alice", "theirs", "new", "The tag can't be renamed: all it would change is in tasks and pages you can read but not change"},
		{"carol", "theirs", "new", "There is no such tag: no task or page you see has it"},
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
