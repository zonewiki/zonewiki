// Which of the files tasks and lists are kept in git ignores (.gitignore):
// what is written there is in no version, which a door's answer to the
// write says (Every write is a version in docs/spec/mcp.md).

package tasks

import (
	"path/filepath"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/tasksyntax"
)

// GitIgnoredTasks: the files ts are kept in that git ignores, from the
// wiki's folder; an error where git can't say (Shared.GitIgnored).
func (tk *Tasks) GitIgnoredTasks(ts ...*access.Task) ([]string, error) {
	var paths []string
	for _, t := range ts {
		file := "tasks.json"
		if !t.IsOpen() {
			file = "closed.json"
		}
		paths = append(paths, tk.TaskFiles.PathIn(t.Owner, t.List, file))
	}
	return tk.gitIgnored(paths...)
}

// GitIgnoredList: as GitIgnoredTasks, the files of the list user knows as
// ref: its registry and its tasks'; none for a ref that names no list.
func (tk *Tasks) GitIgnoredList(user access.Asker, ref string) ([]string, error) {
	l, ok := tasksyntax.ResolveList(tasksyntax.CleanList(ref), tk.TaskLists(user))
	if !ok {
		return nil, nil
	}
	return tk.gitIgnored(tk.TaskFiles.ListsPath(l.Owner),
		tk.TaskFiles.PathIn(l.Owner, l.Name, "tasks.json"), tk.TaskFiles.PathIn(l.Owner, l.Name, "closed.json"))
}

// GitIgnoredOrder: as GitIgnoredTasks, the file of user's own order of My
// tasks (ReorderMine).
func (tk *Tasks) GitIgnoredOrder(user access.Asker) ([]string, error) {
	return tk.gitIgnored(tk.TaskFiles.ListsPath(tk.InboxOwner(user)))
}

// gitIgnored: Shared.GitIgnored of the files at paths, each asked once.
func (tk *Tasks) gitIgnored(paths ...string) ([]string, error) {
	var rels []string
	for _, path := range paths {
		if rel, ok := tk.WikiRel(path); ok && !slices.Contains(rels, filepath.ToSlash(rel)) {
			rels = append(rels, filepath.ToSlash(rel))
		}
	}
	return tk.GitIgnored(rels...)
}
