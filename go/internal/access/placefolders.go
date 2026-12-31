// What is asked of a place's folder (docs/spec/users.md, A space closed):
// what it holds, whether its pages may move, and whether it has a
// history. A place's folder is one folder with a name and a history,
// whoever is in the place: the functions here take the folder as place.go
// gives it, and the words that say what is done from the caller, which
// knows what the place is. Who is in a group, who owns it, who may rename
// or end it and which names are taken are groups.go's; this file uses
// nothing groups.go declares (TestAPlacesFolderNeedsNoGroupsPage).

package access

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// FolderHasHistory: the history has a version that touched something in
// one of the folders (a place's: SpaceFolder, UserFolder, a user's
// PrivateStoresFolder), in any case,
// as HistoryPlaceOf reads a path ("Spaces/Dev/x" is dev's), whatever is
// there now (HistoryHas).
func (ac *Access) FolderHasHistory(folders ...string) bool {
	return ac.HistoryHas(storage.LogAsk{In: historyFolders(folders), Fold: len(folders) > 0})
}

// HistoryHas: the history has a version ask picks (with an Author, one that
// is theirs: writtenBy), or it couldn't say: a log the history couldn't give (a timeout, a
// broken object, a repository gone from under the running server, a
// store whose pages couldn't be opened: each an error), or an ask that reads nothing (the zero In and no Rel) is no
// proof of no past. false where the store keeps no history (git not on
// the PATH), and where its history has no version at all (a repository
// just made; on the git store also none there and none set up, whose Log
// answers none: a folder before its first start). Any store's history
// is asked alike (the SQLite store's too).
func (ac *Access) HistoryHas(ask storage.LogAsk) bool {
	if !ac.Cfg.Caps.History {
		return false
	}
	if ask.Rel == "" && ask.In.Empty() {
		return true
	}
	if ask.Author == "" {
		ask.Max = 1
	}
	found := false
	seen := func(c storage.Change) bool {
		found = ask.Author == "" || writtenBy(c, ask.Author)
		return !found
	}
	if ask.Rel != "" {
		_, h, err := ac.HistoryOfRel(ask.Rel)
		if errors.Is(err, storage.ErrNotExist) {
			return false // a file in no store: no version has it
		} else if err != nil {
			return true
		}
		return h.Log(context.Background(), ask, seen) != nil || found
	}
	err := ac.HistoriesIn(ask, func(h storage.History) error {
		if found {
			return nil
		}
		return h.Log(context.Background(), ask, seen)
	})
	return found || err != nil
}

// writtenBy: the user name wrote c, or co-wrote it as the history shows its
// co-writers (history.CommitMarkOfMessage; the name in any case): of what a
// store picks by LogAsk.Author, not the versions whose message only quotes
// the name. An author by the name alone is one too (the SQLite store picks
// it so).
func writtenBy(c storage.Change, name string) bool {
	by := c.Author + " <" + c.Email + ">"
	return c.Author == name || strings.Contains(by, "<"+name+"@zone>") || strings.Contains(by, "<"+name+"@leaf>") ||
		slices.ContainsFunc(history.CommitMarkOfMessage(c.Message).With, func(with string) bool { return strings.EqualFold(with, name) })
}

// historyFolders: the folders (relative to the wiki) as a scope of the
// history: each with what lies below it; none, or one that is the top
// (""), the whole wiki, never the zero Scope (which reads nothing).
func historyFolders(folders []string) storage.Scope {
	if len(folders) == 0 || slices.Contains(folders, "") {
		return storage.Whole()
	}
	return storage.Under(folders...)
}

// FolderLies: one of the folders (as place.go gives them: SpaceFolder,
// UserFolder, a user's PrivateStoresFolder) lies in the wiki, in any case (the store's Taken: EqualFold,
// wider than git's ASCII: on disk more names are taken, never fewer),
// whatever is in it: for whether a name is taken. Where the store can't
// tell (a folder on the way it can't list, a name it holds none by), the
// name is taken, and the log says which and why: it is asked where a name
// is given out (a new space, a sign-up) and where a task's files
// move, no page's view. A store's folder that no store keeps is asked of
// the disk (PlaceOnDisk).
func (ac *Access) FolderLies(folders ...string) bool {
	for _, f := range folders {
		there, _, err := ac.PlaceOnDisk(f)
		if err == nil && !there {
			there, err = ac.wikiPages().Taken(context.Background(), f)
		}
		if err != nil {
			oplog.Logf("%s counts as taken, as what lies there can't be told: %v", f, err)
		}
		if there || err != nil {
			return true
		}
	}
	return false
}

// PlaceOnDisk: what lies on the disk at folder where it is a whole
// store's folder (place.IsStoreKey) or the one all of a user's stores lie
// in (~/alice: PrivateStoresFolder) and none of the wiki's stores is kept
// there or below it (HistoryKeys), so that no store can say: a repository
// Zonewiki didn't make, the folder of a private space whose file is
// gone, what a user taken out of the settings by hand left, any stray
// entry (the store's StorePlaceOnDisk: there, notFolder, or an error where it can't
// be told). Nothing for any other folder, whose store answers, and for a
// wiki kept whole (the one store "": SQLite), no folder on the
// disk being a space's there. A git wiki whose pages can't be opened
// names "" too: the store, asked, tells it by its error.
func (ac *Access) PlaceOnDisk(folder string) (there, notFolder bool, err error) {
	if ask, err := ac.noStoreKeeps(folder); err != nil || !ask {
		return false, false, err
	}
	return ac.StorePlaceOnDisk(folder)
}

// noStoreKeeps: PlaceOnDisk's condition: folder is a store's or a user's
// place that none of the wiki's stores is kept at or below, so the disk is
// asked what lies there; the store's error where the pages can't be opened.
func (ac *Access) noStoreKeeps(folder string) (bool, error) {
	ofUser, ok := place.PrivateStoresFolder(path.Base(folder))
	if !place.IsStoreKey(folder) && (!ok || ofUser != folder) {
		return false, nil
	}
	keys := ac.HistoryKeys()
	if slices.Contains(keys, "") {
		_, err := ac.wikiPages().Taken(context.Background(), folder)
		return false, err
	}
	return !slices.ContainsFunc(keys, func(k storage.StoreKey) bool { return strings.HasPrefix(string(k)+"/", folder+"/") }), nil
}

// PlaceLeftRefused: the refusal of removing the place's folder, or ending
// its space, where something no store keeps lies at exactly that folder
// (the store's StorePlaceAt: a stray Barn/ is nothing of barn's), or what
// lies there can't be told; nil where nothing does or a store answers.
func (ac *Access) PlaceLeftRefused(folder string) error {
	ask, err := ac.noStoreKeeps(folder)
	if err == nil && ask {
		var at string
		if at, err = ac.StorePlaceAt(folder); at != "" {
			err = fmt.Errorf("%s lies there, which no store keeps", at)
		}
	}
	return placeUnreadRefused(folder, err)
}

// placeUnreadRefused: the refusal of a removal of folder, which err kept
// from being read whole, err in the log alone; nil for no error.
func placeUnreadRefused(folder string, err error) error {
	if err == nil {
		return nil
	}
	oplog.Logf("what is in %s couldn't all be read: %v", folder, err)
	return refusal.Refuse(msgPlaceFolderUnread, folder)
}

// FolderUse: what the store holds at the folder rel (a clean rel, not
// the top) and below it, as its Entries list them: held, something lies
// there (a page, a file, a link, at its name or in it); notFolder, what
// lies at its name is no folder (a file, a link). An error where the
// store couldn't see all of it (a link on the way, a folder it can't
// list): never "nothing there". A folder holding nothing (an
// empty one a disk keeps) is none: nothing in it can clash. A store's
// folder that no store keeps is asked of the disk (PlaceOnDisk): a file or
// a link there is told as such, a folder, an empty one too, is held with
// an error, since no store can say what is in it.
func (ac *Access) FolderUse(rel string) (held, notFolder bool, err error) {
	switch there, notFolder, err := ac.PlaceOnDisk(rel); {
	case err != nil:
		return true, false, err
	case there && notFolder:
		return true, true, nil
	case there:
		return true, false, fmt.Errorf("the folder %s is no space's, so no store tells what it holds", rel)
	}
	parent := path.Dir(rel)
	if parent == "." {
		parent = ""
	}
	err = ac.FileStore().Entries(context.Background(), storage.Under(rel).And(storage.In(parent)), func(e storage.Entry) bool {
		switch {
		case e.Rel == rel:
			held, notFolder = true, true
		case strings.HasPrefix(e.Rel, rel+"/"):
			held = true
		}
		return true
	})
	return held, notFolder, err
}
