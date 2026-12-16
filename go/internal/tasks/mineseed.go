// My tasks' seed: a user who has My tasks is given its tabs, Open and
// Today, opening on Today, once (A new user's Today in docs/spec/tasks.md).

package tasks

import (
	"fmt"
	"maps"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// mineSeedTabs: the tabs My tasks is given (SeedMineTabs); mineSeedView:
// the one it opens on.
var mineSeedTabs = []tasksyntax.TaskTab{{Name: "Open", Open: true}, {Name: "Today", Filter: "by:today"}}

const mineSeedView = "Today"

// SeedMineTabs gives My tasks its tabs: each user of s who has My tasks
// (HasMyTasks), can sign in (no disabled or pending user) and has a
// private folder, and whose registry has no mine_tabs key, gets
// mineSeedTabs and mine's view mineSeedView, their registry alone in a
// quiet commit by Zonewiki. The key is the mark, not the file: a set
// saved (Open alone too, SetTabs) stays as it is. A registry that can't
// be read is left as it is, logged, and asked again at the next reload or
// start. Under the task files' lock alone, never the pages' (settingsTaken
// runs under ReloadMu).
func (tk *Tasks) SeedMineTabs(s *people.Settings) {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		if err := tk.seedMineTabsLocked(s, name); err != nil {
			oplog.Logf("My tasks of %s isn't given its tabs yet: %v", name, err)
		}
	}
}

// seedMineTabsLocked: SeedMineTabs for the user name, under the task
// files' lock its caller holds.
func (tk *Tasks) seedMineTabsLocked(s *people.Settings, name string) error {
	user := access.AsUser(name)
	if !tk.HasMyTasks(s, name) || s.Users[name].Disabled || tk.PrivateFolder(user) == "" {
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
