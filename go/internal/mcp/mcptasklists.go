// The MCP tools for task lists: create_task_list and rename_task_list.

package mcp

import (
	"fmt"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// renameTaskListTool: a list renamed, with its tasks, the pins, and the
// embeds and links on pages that name it (RenameListOp); or, where
// new_name names a space, moved there (moveTaskList).
func (tl *Tools) renameTaskListTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	ref, err := strArg(args, "list", true)
	if err != nil {
		return "", err
	}
	name, err := strArg(args, "new_name", true)
	if err != nil {
		return "", err
	}
	if err := tl.listReached(ref, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	// A new name written with a space is a move there, but in the list's
	// own space, where it is a rename (north/jobs to north/chores).
	if to := tasksyntax.ParseListAddress(name); to.Space != "" {
		owner, found := tl.wk.Tasks.ListSpaceOwner(user, to.Space)
		l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), tl.wk.Tasks.TaskLists(user))
		if !found || !ok || l.Owner != owner {
			return tl.moveTaskList(ph, args, ref, to, base, suffix, user)
		}
		name = to.Name
	}
	done, err := tl.wk.Tasks.RenameListOp(ph, user, ref, name, suffix, func(pages []string) error { return tl.checkGuides(args, pages, user) })
	if err != nil {
		return "", err
	}
	unversioned := tl.unversionedPages(ph, done.Pages...).and(unversionedOf(tl.wk.Tasks.GitIgnoredList(user, done.Ref)))
	out := fmt.Sprintf("Renamed the list %s to %s%s: %d %s", tasksyntax.CleanList(ref), done.Ref, unversioned.commits(", in one commit"), done.Tasks, history.Plural(done.Tasks, "task"))
	if len(done.Pages) > 0 {
		out += fmt.Sprintf(", %d %s (%s)", len(done.Pages), history.Plural(len(done.Pages), "page"), strings.Join(done.Pages, ", "))
	}
	return out + ".\n" + base + tasksyntax.ListHref(done.Ref) + unversioned.note() + guideLeftNote(done.GuideLeft), nil
}

// guideLeftNote: that a shared guide still names the list as it was before
// its rename or its move (left: GuideLeft); "" where none does.
func guideLeftNote(left bool) string {
	if !left {
		return ""
	}
	return "\nNote: where a guide names the list it stays as it was, as no assistant changes the guide: who writes it (an admin the wiki's, an owner a space's) changes it in the browser."
}

// moveTaskList: rename_task_list with a new_name that names a space
// ("recipes/todo", "main/todo"): the list ref moved there under its name,
// as Who sees… moves a shared list (SetListPlaceOp) and Make shared… a
// private one (ShareListOp), asked first: confirm is the yes to the
// question the first try was refused with (moveHint), of the list's
// address there. Moved and renamed in one call it isn't, nor into a
// personal space.
func (tl *Tools) moveTaskList(ph shared.PagesHeld, args jsonobj.Obj, ref string, to wiki.ListAddress, base string, suffix commitwords.Subject, user asker.Asker) (string, error) {
	if err := tl.listReached(to.String(), user); err != nil {
		return "", err
	}
	owner, _ := tl.wk.Tasks.ListSpaceOwner(user, to.Space)
	if owner.Personal() {
		return "", ToolErr("A list doesn't move into a personal space: a shared list stays shared")
	}
	l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), tl.wk.Tasks.TaskLists(user))
	if ok && to.Name != l.Name {
		return "", ToolErr("Move the list or rename it, not both in one call: new_name " + strconv.Quote(to.Space+"/"+l.Name) + " moves it")
	}
	confirm, err := strArg(args, "confirm", false)
	if err != nil {
		return "", err
	}
	group, _ := owner.Group()
	yes := shared.ConfirmedDigest(confirm, tasksyntax.ListRef(owner, to.Name))
	move := tl.wk.Tasks.SetListPlaceOp
	if ok && l.Private() {
		move = tl.wk.Tasks.ShareListOp
	}
	guides := func(pages []string) error { return tl.checkGuides(args, pages, user) }
	moved, err := move(ph, user, ref, group, yes, suffix, guides)
	if err != nil {
		return "", moveHint(err)
	}
	return fmt.Sprintf("Moved the list %s to %s, with its tasks.\n", tasksyntax.CleanList(ref), moved.Ref) + base + tasksyntax.ListHref(moved.Ref) +
		unversionedOf(tl.wk.Tasks.GitIgnoredList(user, moved.Ref)).note() + guideLeftNote(moved.GuideLeft), nil
}

// createTaskListTool: a new task list in the space space names (main,
// private: the user's own, private/<name> one of their private spaces, a
// made space's name; without, the main space
// where the user writes lists there through this connection).
func (tl *Tools) createTaskListTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	name, err := strArg(args, "name", true)
	if err != nil {
		return "", err
	}
	owner, err := tl.newListSpace(args, user)
	if err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	private, group := tasksyntax.NewListPlace(owner)
	ref, err := tl.wk.Tasks.CreateListOp(ph, user, name, private, true, group, suffix)
	if err != nil {
		return "", err
	}
	seen := ""
	if by := tl.wk.Access.ListSeenBy(owner, user); by != "" {
		seen = ", seen with its tasks by " + by
	}
	// The embed names it with its space, so it shows this list on a page of any space.
	embed := tasksyntax.ListRefOnAnyPage(owner, tasksyntax.ParseListAddress(ref).Name)
	shows := " shows it on a page."
	if private {
		// private/<name> names each reader's own list.
		shows = " shows it on a page to the user alone; another reader of the page sees their own list " + embed + " there, not this one."
	}
	return "Created the list " + ref + seen + ". create_task's and update_task's list puts a task in it; " +
		"[[tasks: list=" + embed + "]]" + shows + "\n" + base + tasksyntax.ListHref(ref) + unversionedOf(tl.wk.Tasks.GitIgnoredList(user, ref)).note(), nil
}

// newListSpace: whose create_task_list's list is, by its space: a space
// the user's lists are seen in through this connection (ListSpaceOwner);
// without space the main space, where they write lists there. Any other
// is refused naming the spaces reached, alike for a space there is none
// of, one they aren't in and one the connection wasn't given.
func (tl *Tools) newListSpace(args jsonobj.Obj, user asker.Asker) (owner access.Owner, err error) {
	space, err := strArg(args, "space", false)
	if err != nil {
		return owner, err
	}
	word := strings.ToLower(strings.TrimSpace(space))
	if word == "" {
		owner, ok := tl.wk.Tasks.ListSpaceOwner(user, "main")
		if !ok || tl.wk.Access.MayPutAt(user, owner) != nil {
			return owner, ToolErr("Give space: the main space isn't one the user writes lists in here; " + tl.spacesReached(user))
		}
		return owner, nil
	}
	owner, ok := tl.wk.Tasks.ListSpaceOwner(user, word)
	if !ok {
		return owner, ToolErr(strconv.Quote(strings.TrimSpace(space)) + " is no space reached here; " + tl.spacesReached(user))
	}
	return owner, nil
}
