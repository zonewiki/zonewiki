// The drafts committed before Zonewiki exits idle: a page's in its
// author's name, a task file a task write placed and didn't commit as a
// task write's catch-up commits it (CatchUpTasks), so who wrote each,
// known only in memory, isn't lost with the exit.

package content

import (
	"errors"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// CommitDrafts commits every draft in its author's name (CommitMessage: "Save <slug>"),
// before Zonewiki exits idle: who wrote an uncommitted text is only in memory,
// and the next Zonewiki would commit it in the name of whoever writes next.
// Each is committed as typed (as CommitOthersDraft's), so an editor still
// open goes on from the file it holds. A commit that fails is logged and stops nothing: the text is in its file;
// the errors are returned joined.
// A task file (a task write placed and not committed) is committed as a
// task write's catch-up commits it (LandTaskDrafts: its writer's name,
// Zonewiki's for its own, the tasks it changed named), under the task
// files' lock, taken after the page lock as every write takes it; a task's
// upload or a registry is committed as any other draft.
func (cn *Content) CommitDrafts(ph shared.PagesHeld) error {
	if err := cn.CheckHeld(ph, "CommitDrafts"); err != nil {
		return err
	}
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	authors, err := cn.Writers()
	if err != nil {
		// None committed: the texts stay in their files, their writers in
		// the store; none is committed in another's name.
		oplog.Logf("the drafts aren't committed before the exit: %v", err)
		return err
	}
	taskDrafts := map[string][]string{}
	var errs []error
	for _, rel := range tasksyntax.SortedKeys(authors) {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if _, ok := cn.TaskFiles.FileOwner(rel); ok {
			taskDrafts[authors[rel]] = append(taskDrafts[authors[rel]], path)
			continue
		}
		if err := cn.commitDraft(ph, authors[rel], rel); err != nil {
			oplog.Logf("%s's draft of %s couldn't be committed before the exit: %v", authors[rel], rel, err)
			errs = append(errs, err)
		}
	}
	return errors.Join(append(errs, cn.LandTaskDrafts(taskDrafts, false))...)
}

// commitDraft commits writer's draft of rel as typed, in their name
// ("Save <slug>"), as the exit's CommitDrafts and the idle save's
// CommitIdleDraft do: the file as it is, so an editor still open goes
// on from the text and stamp it holds. A rel whose text is its version's
// again (git's draft typed back) commits nothing and its note is
// forgotten. An error where what isn't versioned can't be read or the
// commit fails: nothing written or thrown away, the text and its writer
// stay.
func (cn *Content) commitDraft(ph shared.PagesHeld, writer, rel string) error {
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	held, err := cn.IsUncommitted(path)
	if err != nil {
		return err
	}
	if !held {
		cn.ForgetDrafts(rel)
		return nil
	}
	return cn.CommitThere(ph, writer, history.CommitMessage(rel), false, path)
}
