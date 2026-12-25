package pages

import (
	"regexp"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/embeds"
	"zonewiki/internal/shared/sharedtest"
)

// renameLinksEmbedsKind: a kind of the tasks' patterns, written here (the
// tasks' kinds and their syntax are above pages), Inline as [[task:…]] is.
type renameLinksEmbedsKind struct {
	re     *regexp.Regexp
	inline bool
}

func (k renameLinksEmbedsKind) Name() string                            { return k.re.String() }
func (k renameLinksEmbedsKind) Pattern() *regexp.Regexp                 { return k.re }
func (renameLinksEmbedsKind) Refs(string) []embeds.Ref                  { return nil }
func (renameLinksEmbedsKind) Rewrite(text string, _ embeds.Move) string { return text }
func (renameLinksEmbedsKind) Words(_ embeds.Site, text string) string   { return text }
func (renameLinksEmbedsKind) ForReaders() bool                          { return false }
func (k renameLinksEmbedsKind) Inline() bool                            { return k.inline }

// renameLinksEmbedsPages: testPages with the tasks' two kinds.
func renameLinksEmbedsPages(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	cn := testPages(t, pages)
	cn.Kinds = embeds.Of(renameLinksEmbedsKind{regexp.MustCompile(`(?i)\[\[tasks:\s*([^\]]*)\]\]`), false},
		renameLinksEmbedsKind{regexp.MustCompile(`\[\[task:([0-9a-fA-F][0-9a-fA-F-]{3,35})\]\]`), true})
	return cn
}

// renameLinksEmbedsText: embeds whose words slug to tasks-list-todo and
// task-abcd1234, and links that only look like embeds, which the
// renderer shows as links to tasks-list-todo and task-abc.
const renameLinksEmbedsText = "See [[tasks: list=todo]], [[task:abcd1234]], [[ Tasks: List=Todo |x]], [[task:abc]] and [[Tasks list todo]].\n"

// A rename's rewrite leaves an embed of the kinds as written, though its
// words slug to the renamed page's name: it names no page
// (Kinds.IsEmbed). A link that only looks like one is re-pointed. In a
// task's text only an Inline kind's embed is one.
func TestRenameLinksLeaveTaskEmbeds(t *testing.T) {
	t.Parallel()
	cn := renameLinksEmbedsPages(t, nil)
	for _, c := range []struct{ old, want string }{
		{"tasks-list-todo", "See [[tasks: list=todo]], [[task:abcd1234]], [[real|x]], [[task:abc]] and [[real]].\n"},
		{"task-abcd1234", renameLinksEmbedsText},
		{"task-abc", "See [[tasks: list=todo]], [[task:abcd1234]], [[ Tasks: List=Todo |x]], [[real]] and [[Tasks list todo]].\n"},
	} {
		if got := cn.RewritePageLinks(renameLinksEmbedsText, "main/"+c.old, "main/real", "main/p", ""); got != c.want {
			t.Errorf("%s → real:\n got %q\nwant %q", c.old, got, c.want)
		}
	}
	task := "[[tasks: list=todo]] [[task:abcd1234]]"
	for old, want := range map[string]string{"tasks-list-todo": "[[real]] [[task:abcd1234]]", "task-abcd1234": task} {
		if got := cn.rewriteLinksSeenBy(cn.Settings(), task, "main/"+old, "main/real", cn.LinksFrom("main/p"), "", cn.PlaceOf("main/p"), true); got != want {
			t.Errorf("%s → real in a task's text: %q, want %q", old, got, want)
		}
	}
}

// pointLinksOp re-points a link to a missing page and gives it its words,
// but leaves an embed whose words slug to that page's name as written.
func TestRenameLinksPointLinksOpLeavesTaskEmbeds(t *testing.T) {
	t.Parallel()
	cn := renameLinksEmbedsPages(t, map[string]string{"main/notes": renameLinksEmbedsText, "main/real": "# Real\n"})
	accesstest.Groups(t, cn.Access, nil, "dana:dev")
	if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), "main/notes", "main/tasks-list-todo", "main/real"); err != nil {
		t.Fatal(err)
	}
	want := "See [[tasks: list=todo]], [[task:abcd1234]], [[real|x]], [[task:abc]] and [[real|Tasks list todo]].\n"
	if got := accesstest.Text(cn.Access, "main/notes.md"); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	// Only an embed of that name: nothing to re-point.
	cn = renameLinksEmbedsPages(t, map[string]string{"main/notes": "[[task:abcd1234]]\n", "main/real": "# Real\n"})
	accesstest.Groups(t, cn.Access, nil, "dana:dev")
	if err := cn.pointLinksOp(sharedtest.HoldPages(t, cn), access.AsUser("dana"), "main/notes", "main/task-abcd1234", "main/real"); err == nil || accesstest.Text(cn.Access, "main/notes.md") != "[[task:abcd1234]]\n" {
		t.Errorf("an embed alone: %v, %q", err, accesstest.Text(cn.Access, "main/notes.md"))
	}
}
