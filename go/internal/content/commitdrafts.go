// The drafts committed before Zonewiki exits idle: a page's in its
// author's name, a task file a task write placed and didn't commit as a
// task write's catch-up commits it (catchUpTasks), so who wrote each,
// known only in memory, isn't lost with the exit.

package content

import (
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/tasksyntax"
)

// CommitDrafts commits every draft in its author's name (CommitMessage: "Save <slug>"),
// before Zonewiki exits idle: who wrote an uncommitted text is only in memory,
// and the next Zonewiki would commit it in the name of whoever writes next. A
// commit that fails is said and stops nothing: the text is in its file.
// A task file (a task write placed and not committed) is committed as a
// task write's catch-up commits it (catchUpTasks: its writer's name, the
// tasks it changed named), under the task files' lock, taken after
// PagesMu as every write takes it; a task's upload or a registry is
// committed as any other draft.
func (cn *Content) CommitDrafts() {
	cn.PagesMu.Lock()
	defer cn.PagesMu.Unlock()
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	authors := cn.Drafts()
	var taskPaths []string
	for _, rel := range tasksyntax.SortedKeys(authors) {
		if _, ok := cn.TaskFiles.FileOwner(rel); ok {
			taskPaths = append(taskPaths, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
			continue
		}
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if held, err := cn.IsUncommitted(path); err != nil {
			// Nothing written or thrown away: the text stays in its file.
			oplog.Logf("%s's draft of %s: %v", authors[rel], rel, err)
			continue
		} else if !held {
			continue
		}
		if err := cn.commitThere(authors[rel], history.CommitMessage(rel), path); err != nil {
			oplog.Logf("%s's draft of %s couldn't be committed before the exit: %v", authors[rel], rel, err)
		}
	}
	cn.catchUpTasks(taskPaths)
}
