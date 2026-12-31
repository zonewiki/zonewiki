// The spaces that are open to no one but whose tasks are kept,
// for the task store alone: which ids are taken (taskfiles'
// IDsLocked and TakenLocked).

package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// closedTaskSpaces: the owners of the private spaces' folders that hold
// something, of every user the settings have, and that every (EveryOwner's
// answer) leaves out: closed, or their file unreadable (the task store's
// ClosedSpaces); and those of the made spaces it leaves out though the
// settings list them now, as it may have been asked before a change of
// them. No reader's: their ids alone are taken from their tasks. An error
// where a user's folders can't all be listed, or a closed store that Folders
// leaves out may hold something (HistoriesIn of the whole wiki passes over
// one never ours alone, whose folder is looked into: leftOutTasks), never fewer; and where a made
// space's file is there but no file that can be looked at (a link, a
// folder), or none of them can be told (MadeUnread), or a space's folder is
// there and its file isn't (UnlistedSpaces), or the folder of a space
// Zonewiki made a repository for is away (ReposAway): the space is no
// store then, and its tasks would read as none.
func (ac *Access) closedTaskSpaces(every []Owner) ([]Owner, error) {
	s := ac.Settings()
	out, err := ac.madeTaskSpacesLeft(s, every)
	if err != nil {
		return nil, err
	}
	for _, u := range tasksyntax.SortedKeys(s.Users) {
		top, named := place.PrivateStoresFolder(u)
		if !named {
			continue
		}
		folders, err := ac.wikiPages().Folders(context.Background(), top)
		if err != nil {
			return nil, fmt.Errorf("the folders of %s can't all be listed: %w", top, err)
		}
		for _, f := range folders {
			if o, ok := place.FolderOwner(f); ok && !slices.Contains(every, o) {
				out = append(out, o)
			}
		}
	}
	if err := ac.HistoriesIn(storage.LogAsk{In: storage.Whole()}, func(storage.History) error { return nil }); err != nil {
		return nil, fmt.Errorf("a space that may hold tasks can't be told: %w", err)
	}
	return ac.leftOutTasks(every, out)
}

// leftOutTasks: closed, closedTaskSpaces' so far, with each other space
// every hasn't either whose store answers by now. An error where one
// doesn't and its folder holds something of tasks, or can't be looked into:
// by the list of the repositories it was never the wiki's, but the list may
// be older than the space. One without any (made by hand) is no matter, nor
// one whose folder isn't there any more, moved away since the stores were read
// (one Zonewiki made a repository for is ReposAway's).
func (ac *Access) leftOutTasks(every, closed []Owner) ([]Owner, error) {
	if ac.KeptWhole() {
		return closed, nil // Folders told them all
	}
	parts, err := ac.EveryPart()
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		o, ok := place.FolderOwner(part)
		if !ok || slices.Contains(every, o) || slices.Contains(closed, o) {
			continue
		}
		if _, err := ac.HistoryIn(storage.StoreKey(part)); err == nil {
			closed = append(closed, o)
			continue
		}
		files, holds, err := ac.unlistedFiles(o) // holds: main's, never looked into so
		if errors.Is(err, storage.ErrNotExist) { // the folder's own: never of one that can't be looked at
			continue
		}
		if err == nil && !holds {
			err = files.Entries(context.Background(), storage.Under(taskfiles.DirName), func(storage.Entry) bool {
				holds = true
				return false
			})
		}
		if err != nil || holds {
			return nil, fmt.Errorf("%s may hold tasks, and its store can't be read (%v)", part, err)
		}
	}
	return closed, nil
}

// unlistedFiles: the files of owner's space, whose folder no store of the
// wiki is, by the disk (store.UnlistedFiles); main true for the main
// space, whose store is always listed. The task store asked of an unlisted
// one says "not there", which is no answer.
func (ac *Access) unlistedFiles(owner Owner) (files storage.Files, main bool, err error) {
	if owner.Shared() {
		return nil, true, nil
	}
	key := storage.StoreKey(place.OwnerFolder(owner))
	files, err = ac.UnlistedFiles(key, ac.SpaceStoreRules(string(key)))
	return files, false, err
}

// madeTaskSpacesLeft: closedTaskSpaces' part of the made spaces the
// settings s list, and its checks that each space is a store. Where the
// spaces changed since s was read, everything is asked again under the
// settings now: a space made since, its store in the table already or its
// folder there alone, holds ids too.
func (ac *Access) madeTaskSpacesLeft(s *people.Settings, every []Owner) ([]Owner, error) {
	unread, all := s.Spaces().MadeUnread()
	if all {
		return nil, errors.New("the spaces' files can't be told")
	}
	for _, name := range unread {
		if s.Spaces().Space(name) == nil { // one read, a line of it not (Broken), is among every
			return nil, fmt.Errorf("%s is no file that can be read", people.SpaceFileName(name))
		}
	}
	away, err := ac.ReposAway(s)
	if err != nil {
		return nil, err
	}
	if len(away) > 0 {
		return nil, fmt.Errorf("the folders of the spaces %s aren't there", strings.Join(away, ", "))
	}
	unlisted, err := ac.UnlistedSpaces()
	if err != nil {
		return nil, err
	}
	if now := ac.Settings(); now.Spaces() != s.Spaces() {
		return ac.madeTaskSpacesLeft(now, every)
	}
	for _, name := range unlisted {
		if s.Spaces().Space(name) == nil { // one the settings list is among every, or below
			return nil, fmt.Errorf("the folder %s is there, but %s isn't", name, people.SpaceFileName(name))
		}
	}
	var out []Owner
	for _, sp := range s.Spaces().ByName() {
		if o := taskmodel.SpaceOwner(sp.Name); !sp.Erased && !slices.Contains(every, o) {
			out = append(out, o)
		}
	}
	return out, nil
}
