package pages

import (
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// renameLinksEmbedsText: task embeds whose words slug to tasks-list-todo
// and task-abc, beside a page link of the same slug.
const renameLinksEmbedsText = "See [[tasks: list=todo]], [[ Tasks: List=Todo |x]], [[task:abc]] and [[Tasks list todo]].\n"

// A rename's rewrite leaves a task embed as written, though its words
// slug to the renamed page's name: it names no page (mdtext.TaskEmbed).
// A page link of that name is re-pointed.
func TestRenameLinksLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	for _, c := range []struct{ old, want string }{
		{"tasks-list-todo", "See [[tasks: list=todo]], [[ Tasks: List=Todo |x]], [[task:abc]] and [[real]].\n"},
		{"task-abc", renameLinksEmbedsText},
	} {
		if got := cn.RewritePageLinks(renameLinksEmbedsText, c.old, "real", "p", ""); got != c.want {
			t.Errorf("%s → real:\n got %q\nwant %q", c.old, got, c.want)
		}
	}
}

// pointLinksOp re-points a link to a missing page and gives it its words,
// but leaves a task embed whose words slug to that page's name as written.
func TestRenameLinksPointLinksOpLeavesTaskEmbeds(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"notes": renameLinksEmbedsText, "real": "# Real\n"})
	withGroups(t, cn, nil, "dana:dev")
	if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), "notes", "tasks-list-todo", "real"); err != nil {
		t.Fatal(err)
	}
	want := "See [[tasks: list=todo]], [[ Tasks: List=Todo |x]], [[task:abc]] and [[real|Tasks list todo]].\n"
	if got := storePage(cn, "notes.md"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// Only an embed of that name: nothing to re-point.
	cn = testPages(t, map[string]string{"notes": "[[task:abc]]\n", "real": "# Real\n"})
	withGroups(t, cn, nil, "dana:dev")
	if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), "notes", "task-abc", "real"); err == nil || storePage(cn, "notes.md") != "[[task:abc]]\n" {
		t.Errorf("an embed alone: %v, %q", err, storePage(cn, "notes.md"))
	}
}
