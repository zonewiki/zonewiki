// My tasks' seed: a user who has My tasks is given its tabs, Open and
// Today, opening on Today, once (A new user's Today in docs/spec/tasks.md).

package tasks

import (
	"errors"
	"fmt"
	"maps"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// mineSeedTabs: the tabs My tasks is given (SeedMineTabs); mineSeedView:
// the one it opens on.
var mineSeedTabs = []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}}

const mineSeedView = "Today"

// SeedMineTabs gives My tasks its tabs: each user of the settings in
// effect when it takes the lock (so a reload that raced it isn't undone
// by older ones) who has My tasks (HasMyTasks: a user of the settings, so
// one with a private folder, never Zonewiki itself or the visitor) and
// can sign in (no disabled or pending user), and whose registry has no
// mine_tabs key, gets
// mineSeedTabs and mine's view mineSeedView, their registry alone in a
// quiet commit by Zonewiki. The key is the mark, not the file: a set
// saved (Open alone too, SetTabs) stays as it is. A registry that can't
// be read is left as it is, logged, and asked again at the next reload, home
// made (HomesMade) or start; one written and not committed is logged as such (its key is
// there: the next commit of the file takes it). Under the task files'
// lock alone, never the pages': whose change of the settings brings it here
// may hold that (removing a user).
func (tk *Tasks) SeedMineTabs() {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	s := tk.Settings()
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		switch err := tk.seedMineTabsLocked(s, name); {
		case errors.Is(err, storage.ErrNotCommitted) && !errors.Is(err, storage.ErrPutBack):
			oplog.Logf("My tasks of %s is given its tabs, not committed yet: %v", name, err)
		case err != nil:
			oplog.Logf("My tasks of %s isn't given its tabs yet: %v", name, err)
		}
	}
}

// seedMineTabsLocked: SeedMineTabs for the user name, under the task
// files' lock its caller holds.
func (tk *Tasks) seedMineTabsLocked(s *people.Settings, name string) error {
	if !tk.HasMyTasks(s, name) || s.Users[name].Disabled {
		return nil
	}
	owner := taskmodel.UserOwner(name)
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return fmt.Errorf("%s: %w", tk.TaskFiles.ListsPath(owner), err)
	}
	if reg.Raw(tasksyntax.MineTabs.Key()) != nil {
		return nil
	}
	reg.SetRaw(tasksyntax.MineTabs.Key(), tasksyntax.EncodeTabs(mineSeedTabs, 4))
	reg.Mine = maps.Clone(reg.Mine)
	if reg.Mine == nil {
		reg.Mine = map[string]string{}
	}
	reg.Mine["view"] = mineSeedView
	paths, err := tk.TaskFiles.WriteListsOf(owner, reg)
	if err != nil {
		return err
	}
	return listsLanded(tk.TaskFiles.CommitFilesLocked(access.Asker{}, commitwords.MineTabsGiven.Say(), true, paths...))
}
