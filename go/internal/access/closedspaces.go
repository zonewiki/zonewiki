// The spaces that are open to no one but whose tasks are kept,
// for the task store alone: which ids are taken (taskfiles'
// IDsLocked and TakenLocked).

package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"zonewiki/internal/people"
	"zonewiki/internal/tasksyntax"
)

// closedTaskSpaces: the owners of the private spaces' folders that hold
// something, of every user the settings have, and that every (EveryOwner's
// answer) leaves out: closed, or their file unreadable (the task store's
// ClosedSpaces). No reader's: their ids alone are taken from their tasks.
// An error where a user's folders can't all be listed, never fewer; and
// where a made space's file is there but no file that can be looked at (a
// link, a folder), or none of them can be told (MadeUnread): the space is
// no store then, and its tasks would read as none.
func (ac *Access) closedTaskSpaces(every []Owner) ([]Owner, error) {
	var out []Owner
	s, l := ac.Settings(), ac.Layout()
	unread, all := s.Spaces().MadeUnread()
	if all {
		return nil, errors.New("the spaces' files can't be told")
	}
	for _, name := range unread {
		if s.Spaces().Space(name) == nil { // one read, a line of it not (Broken), is among every
			return nil, fmt.Errorf("%s is no file that can be read", people.SpaceFileName(name))
		}
	}
	for _, u := range tasksyntax.SortedKeys(s.Users) {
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
