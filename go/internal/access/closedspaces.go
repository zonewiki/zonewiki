// The private spaces that are open to no one but whose tasks are kept,
// for the task store alone: which ids are taken (taskfiles'
// IDsLocked and TakenLocked).

package access

import (
	"context"
	"fmt"
	"slices"
	"zonewiki/internal/tasksyntax"
)

// closedTaskSpaces: the owners of the private spaces' folders that hold
// something, of every user the settings have, and that EveryPrivateSpace
// leaves out: closed, or their file unreadable (the task store's
// ClosedSpaces). No reader's: their ids alone are taken from their tasks.
// An error where a user's folders can't all be listed, never fewer.
func (ac *Access) closedTaskSpaces() ([]Owner, error) {
	var out []Owner
	every, l := ac.TaskFiles.EveryOwner(), ac.Layout()
	for _, u := range tasksyntax.SortedKeys(ac.Settings().Users) {
		top, named := l.PrivateStoresFolder(u)
		if !named {
			continue
		}
		folders, err := ac.wikiPages().Folders(context.Background(), top)
		if err != nil {
			return nil, fmt.Errorf("the folders of %s can't all be listed: %w", top, err)
		}
		for _, f := range folders {
			if o, ok := l.FolderOwner(f); ok && !slices.Contains(every, o) {
				out = append(out, o)
			}
		}
	}
	return out, nil
}
