package content

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/tasksyntax"
)

// On a page of a private space a plain list name means the space's own
// list: the list an embed shows and the address it is keyed by, the
// address the editor offers, a rename of the space's list rewriting it
// (and one of her personal list of the name not), and a move of a page
// between the space and her personal space keeping what it shows (named
// there by the list's address: they are two spaces).
func TestAPlainListNameInAPrivateSpaceIsTheSpaces(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice", "bob")
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	storetest.GitOn(t, cn.Store, "~/alice/home", "~/alice/journal") // a page's move between her two spaces needs their histories
	storeLand(t, cn, "alice", "Create the journal's pages", map[string]string{
		layouttest.Private("alice", "journal", "day.md"):  "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Private("alice", "journal", "away.md"): "# Away\n\n[[tasks: list=todo]]\n",
	})
	storeLand(t, cn, "alice", "Create note", map[string]string{layouttest.Own("alice", "note.md"): "# Note\n\n[[tasks: list=todo]]\n"})
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", true)
	listsContentJournalList(t, cn, "todo")
	alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
	lists := cn.TaskLists(alice)
	if l, ok := cn.ListOnPage("todo", day, lists); !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("the embed shows %+v %v", l, ok)
	}
	if got := tasksyntax.ListRefIn("todo", cn.ListsHome(day)); got != "private/journal/todo" {
		t.Errorf("the embed's plain name is keyed %q", got)
	}
	if got := cn.ListHomeOf(day); got != "private/journal" {
		t.Errorf("ListHomeOf: %q", got)
	}
	if refs := cn.ListRefsOn(day, lists); !slices.Contains(refs, "todo") || !slices.Contains(refs, "private/todo") {
		t.Errorf("the editor offers %v", refs)
	}
	if name, private, space, ok := cn.NewListAt(alice, "errands", day); !ok || name != "errands" || !private || space != "journal" {
		t.Errorf("a plain name on a private space's page makes %q %v %q %v, not the space's list", name, private, space, ok)
	}
	if _, err := cn.RenameListOp(ph, alice, "private/todo", "chores", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := x1PageText(cn, day); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("a rename of her own list rewrote the journal's page: %s", text)
	}
	if text, _ := x1PageText(cn, layouttest.Own("alice", "note")); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("a rename of her own list left her own page: %s", text)
	}
	if _, err := cn.RenameListOp(ph, alice, "private/journal/todo", "days", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := x1PageText(cn, day); !strings.Contains(text, "[[tasks: list=days]]") {
		t.Errorf("a rename of the journal's list left its page: %s", text)
	}
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Own("alice", "note"), layouttest.Private("alice", "journal", "note"), "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := x1PageText(cn, layouttest.Private("alice", "journal", "note")); !strings.Contains(text, "[[tasks: list=private/chores]]") {
		t.Errorf("a move into the journal: %s", text)
	}
	if _, _, err := cn.RenamePageOp(ph, alice, day, layouttest.Own("alice", "day"), "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := x1PageText(cn, layouttest.Own("alice", "day")); !strings.Contains(text, "[[tasks: list=private/journal/days]]") {
		t.Errorf("a move out of the journal: %s", text)
	}
}

// A private space's tasks are its user's own as her personal ones are:
// in her My tasks, "me" to her (an embed's assignee=me) and to no one
// else, and a rename of a tag of hers reaches them.
func TestAPrivateSpacesTasksAreItsUsersOwn(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	alice := access.AsUser("alice")
	var task *access.Task
	for _, x := range cn.TaskFiles.All(alice) {
		if x.ID == "j-todo" {
			task = x
		}
	}
	if task == nil || !cn.MineFilter(alice, cn.TaskLists(alice))(task) {
		t.Fatalf("not in alice's My tasks: %+v", task)
	}
	if !cn.AssigneeParamMatches(task, "me", alice) {
		t.Error("a journal task isn't \"me\" to alice")
	}
	if cn.AssigneeParamMatches(task, "me", access.AsUser("bob")) || cn.AssigneeParamMatches(task, "none", alice) {
		t.Error("a journal task is someone else's or no one's")
	}
	if !slices.Contains(cn.TagOwners(alice, false), listsContentJournalOwner) {
		t.Errorf("a rename of alice's tag misses her journal: %v", cn.TagOwners(alice, false))
	}
	for _, who := range []access.Asker{access.AsUser("bob"), {Name: "alice", NoPrivate: true}} {
		if slices.Contains(cn.TagOwners(who, false), listsContentJournalOwner) || slices.Contains(cn.TagOwners(who, true), listsContentJournalOwner) {
			t.Errorf("%+v renames tags in alice's journal", who)
		}
	}
}
