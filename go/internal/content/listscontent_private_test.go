package content

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/jsonobj"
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
	accesstest.Users(t, cn.Access, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	storetest.GitOn(t, cn.Store, "~/alice/home", "~/alice/journal") // a page's move between her two spaces needs their histories
	accesstest.Land(t, cn.Access, "alice", "Create the journal's pages", map[string]string{
		layouttest.Private("alice", "journal", "day.md"):  "# Day\n\n[[tasks: list=todo]]\n",
		layouttest.Private("alice", "journal", "away.md"): "# Away\n\n[[tasks: list=todo]]\n",
	})
	accesstest.Land(t, cn.Access, "alice", "Create note", map[string]string{layouttest.Own("alice", "note.md"): "# Note\n\n[[tasks: list=todo]]\n"})
	ph := sharedtest.HoldPages(t, cn)
	mustList(t, ph, cn, "alice", "todo", true)
	listsContentJournalList(t, cn, "todo")
	alice, day := access.AsUser("alice"), layouttest.Private("alice", "journal", "day")
	lists := cn.TaskLists(alice)
	if l, ok := cn.ListOnPage("todo", day, lists); !ok || l.Owner != listsContentJournalOwner {
		t.Errorf("the embed shows %+v %v", l, ok)
	}
	if got := tasksyntax.ListRefIn("todo", cn.ListsOwnerAt(day)); got != "private/journal/todo" {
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
	if text, _ := accesstest.PageText(cn.Access, day); !strings.Contains(text, "[[tasks: list=todo]]") {
		t.Errorf("a rename of her own list rewrote the journal's page: %s", text)
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Own("alice", "note")); !strings.Contains(text, "[[tasks: list=chores]]") {
		t.Errorf("a rename of her own list left her own page: %s", text)
	}
	if _, err := cn.RenameListOp(ph, alice, "private/journal/todo", "days", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := accesstest.PageText(cn.Access, day); !strings.Contains(text, "[[tasks: list=days]]") {
		t.Errorf("a rename of the journal's list left its page: %s", text)
	}
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Own("alice", "note"), layouttest.Private("alice", "journal", "note"), "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Private("alice", "journal", "note")); !strings.Contains(text, "[[tasks: list=private/chores]]") {
		t.Errorf("a move into the journal: %s", text)
	}
	if _, _, err := cn.RenamePageOp(ph, alice, day, layouttest.Own("alice", "day"), "", ""); err != nil {
		t.Fatal(err)
	}
	if text, _ := accesstest.PageText(cn.Access, layouttest.Own("alice", "day")); !strings.Contains(text, "[[tasks: list=private/journal/days]]") {
		t.Errorf("a move out of the journal: %s", text)
	}
}

// A private space's tasks are its user's own as her personal ones are:
// in her My tasks, "me" to her (an embed's assignee=me) and to no one
// else, and a rename of a tag of hers reaches them.
func TestAPrivateSpacesTasksAreItsUsersOwn(t *testing.T) {
	t.Parallel()
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	alice := access.AsUser("alice")
	var task *access.Task
	all, _ := cn.TaskFiles.All(alice)
	for _, x := range all {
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

// What Zonewiki writes of a private space's lists names none of them to
// another user, in a private space with a made one's name too: a list
// made, renamed and deleted into a shared one, and
// a task moved out of it to the main space. Bob, who is in the main
// space, reads Zonewiki's words alone; a list's name reaches him where its
// user makes the list his, or writes it herself.
func TestNoOtherReaderIsToldAPrivateSpacesListOnSQLiteToo(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/dev", "title = Dev\n")
	storetest.GitOn(t, cn.Store, "~/alice/dev")
	ph, alice := sharedtest.HoldPages(t, cn), access.AsUser("alice")
	made := func(name string) {
		t.Helper()
		if ref, err := cn.CreateListOp(ph, alice, name, true, false, "dev", ""); err != nil || ref != "private/dev/"+name {
			t.Fatalf("%s made: %q, %v", name, ref, err)
		}
	}
	made("attic")
	made("hoard")
	mustList(t, ph, cn, "alice", "board", false)
	if _, err := cn.RenameListOp(ph, alice, "private/dev/attic", "burrow", ""); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"One", "Two"} {
		task := newTestTask(t, ph, cn, "alice", title, false, "list", "private/dev/burrow")
		if title == "One" {
			data := jsonobj.Obj{}
			data.Set("list", "board")
			_, asked := cn.UpdateTask(alice, task.ID, data, "")
			data.Set("confirm", sharedtest.ConfirmOf(t, asked, "board"))
			if _, err := cn.UpdateTask(alice, task.ID, data, ""); err != nil {
				t.Fatal(err)
			}
		}
	}
	_, asked := cn.DeleteListOp(ph, alice, "private/dev/burrow", "board", false, "", "")
	if _, err := cn.DeleteListOp(ph, alice, "private/dev/burrow", "board", false, sharedtest.AskDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if said := pastContentChangesSay(cn, "alice"); !strings.Contains(said, "Rename list #attic to #burrow") || !strings.Contains(said, "Delete list #burrow") {
		t.Errorf("alice's Changes:\n%s", said)
	}
	if said := pastContentChangesSay(cn, "bob"); strings.Contains(said, "attic") || strings.Contains(said, "burrow") || strings.Contains(said, "hoard") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	accesstest.Land(t, cn.Access, "alice", "Plan for #hoard", map[string]string{"main/plan.md": "# Plan\n"})
	if said := pastContentChangesSay(cn, "bob"); !strings.Contains(said, "Plan for #hoard") {
		t.Errorf("bob doesn't read what alice wrote in the main space:\n%s", said)
	}
}
