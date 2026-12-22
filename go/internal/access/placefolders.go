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
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
)

// FolderHasHistory: the history has a version that touched something in
// one of the folders (a place's: SpaceFolder, UserFolder, a user's
// PrivateStoresFolder), in any case,
// as HistoryPlaceOf reads a path ("Spaces/Dev/x" is dev's), whatever is
// there now (HistoryHas).
func (ac *Access) FolderHasHistory(folders ...string) bool {
	return ac.HistoryHas(storage.LogAsk{In: historyFolders(folders), Fold: len(folders) > 0})
}

// HistoryHas: the history has a version ask picks (one is asked for: Max
// 1), or it couldn't say: a log the history couldn't give (a timeout, a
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
	ask.Max = 1
	found := false
	seen := func(storage.Change) bool {
		found = true
		return false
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
// is given out (a new space, Share…, a sign-up) and where a task's files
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
// Zonewiki didn't make, a removed private space's folder, what a user
// taken out of the settings by hand left, any stray entry (the
// store's StorePlaceOnDisk: there, notFolder, or an error where it can't
// be told). Nothing for any other folder, whose store answers, and for a
// wiki kept whole (the one store "": OneStore, SQLite), no folder on the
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
	l := ac.Layout()
	ofUser, ok := l.PrivateStoresFolder(path.Base(folder))
	if l != place.SpaceStores || !place.IsStoreKey(folder) && (!ok || ofUser != folder) {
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

// FolderMoveRefused: why the pages in the folder from can't move to to
// (where they would be the same path below it) for user, who moves a
// place's folder whole: one would land at a name no page may have
// (PageNamed: a link on the way), or would become a guide there that
// wasn't one where it was (a page a guide pulls in: only who writes the guide writes those,
// GuideRefused, as the assistants that read the guide follow them). A place's folder
// moves with its pages whoever wrote them (a group renamed or ended, by
// who manages it), so where they come from isn't asked, but where they
// land is, as a move asks it (CheckTarget). Pages the store can't list
// all of (folderPages) can't be asked: the move is refused.
func (ac *Access) FolderMoveRefused(user Asker, from, to string) error {
	pages, err := ac.folderPages(from)
	if err != nil {
		oplog.Logf("the pages of %s couldn't be listed: %v", from, err)
		return refusal.Refuse(msgPlaceFolderUnlisted, from)
	}
	for _, p := range pages {
		rest, _ := strings.CutPrefix(p.Slug, from+"/")
		n := to + "/" + rest
		switch {
		case !ac.PageNamed(n):
			return refusal.Refuse(msgPlaceFolderCantBePage, n)
		case ac.GuideRefused(user, n) && !ac.GuideRefused(user, p.Slug):
			return refusal.RefuseAs(refusal.RefusedReadOnly, msgPlaceFolderWouldBeGuide, n)
		}
	}
	return nil
}

// FolderHolds: the files of the pages in the folder from (and below it),
// A–Z by slug, and whether it holds anything at all but its task folder
// (_tasks/) and its uploads (_assets/), which stay with the place
// (RemovePlaceFolder): pages, other files; a part of it the store couldn't
// read all of (its Entries' error: a folder it can't list, a link on the
// way, an inner repository's .git) holds something, so it is never taken
// for empty, as does an _assets or _tasks that is no real folder (a file,
// a link), and a page the index holds; a file the place's store keeps
// for itself (place.StoreKeeps: its .gitignore) is none of it. Pages the
// store can't list all of (folderPages) are none in paths, and the
// folder holds something.
// others: what else the folder holds that RemovePlaceFolder takes, by
// paths in the wiki, A–Z: every file that is no page listed in paths (in
// a folder the listing never enters, _x or .x, too), and a part that
// can't be read (placeUnseen), but a link (removed alone, what it leads
// to kept).
func (ac *Access) FolderHolds(from string) (paths []string, holds bool, others []string) {
	pages, err := ac.folderPages(from)
	if err != nil {
		oplog.Logf("the pages of %s couldn't be listed: %v", from, err)
	}
	holds = len(pages) > 0 || err != nil
	listed := map[string]bool{}
	for _, p := range pages {
		paths = append(paths, p.Path)
		listed[p.Path] = true
	}
	kept := []string{from + "/" + taskfiles.DirName, from + "/_assets"}
	// What lies directly in from too (In), so an _assets or _tasks that is
	// a file or a link is seen.
	in := storage.Under(from).But(kept...).And(storage.In(from))
	err = ac.FileStore().Entries(context.Background(), in, func(e storage.Entry) bool {
		if place.StoreKeeps(ac.Layout(), e.Rel) {
			return true // the store's own, no content of the place's
		}
		holds = true
		if !listed[filepath.Join(ac.Cfg.Data, filepath.FromSlash(e.Rel))] && !slices.Contains(kept, e.Rel) && e.Kind != storage.KindLink {
			others = append(others, e.Rel)
		}
		return true
	})
	if err != nil {
		holds = true
		others = append(others, placeUnseen(from, err)...)
	}
	slices.Sort(others)
	return paths, holds, others
}

// placeUnseen: what a listing of the folder under that failed with err
// didn't see, by paths in the wiki: the folders its Skipped names, or
// under itself where it names none (an entry it couldn't look at, or
// another error).
func placeUnseen(under string, err error) []string {
	if sk, ok := storage.SkippedOf(err); ok && len(sk.Folders) > 0 {
		return slices.Clone(sk.Folders)
	}
	oplog.Logf("what is in %s couldn't all be read: %v", under, err)
	return []string{under}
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
