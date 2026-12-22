// The names of the spaces' lists, for what a commit message names only to
// who sees that space's tasks (NamesListUnseen, access.go): read from the
// registries of every space that is or was a made one, and kept while
// those spaces are the same and their files look the same.

package access

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listNamesTries: how often spaceListNames reads where the settings, the
// wiki's stores or a registry changed while it read.
const listNamesTries = 2

// stepListNamesRead: the names are read and not yet judged current
// (spaceListNames): a test's change of the settings meanwhile.
const stepListNamesRead store.Step = "list-names-read"

// stepListRegistryRead: one registry of those the names are read from is
// read (readSpaceLists): a test's move of a list between two of them.
const stepListRegistryRead store.Step = "list-registry-read"

// spaceListNames: the names of the lists of every space that is or was a
// made one, and whose (listNameOwners; each owner in the task store that
// has a list of that name, as a name is one list's in its space only):
// what a commit message names only to who sees that space's tasks
// (HideNames). A space keeps its lists' names hidden when its file is
// gone, and when Make private ended it.
//
// Kept as read (SpaceLists) for as long as the owners are the same and
// their registries look the same (spaceListsLook): the folders are
// listed on every call, but no registry read again while nothing
// changed.
//
// Never without a list on its way from one of the owners to another (a
// Make private's or Share…'s carry, any list's move): a move writes the
// registry it goes to before the one it leaves (MoveListTo), and where
// one changed while they were read all are read again (errListsChanged),
// so the names are those of one moment.
//
// ok false where the names aren't known: a folder, a space's file or a
// registry that can't be read ("not there" alone means no lists), a
// space on its way between a made one and a private one (spaceMoving), or
// settings or a registry that changed during each try. Nothing is kept then. A space's
// move that no start can finish, and a folder, file or registry that
// can't be read, so hide every message that may name a list (mayNameList)
// until the host mends them; the log names the one to mend
// (listNamesSaid).
func (ac *Access) spaceListNames() (names map[string][]Owner, ok bool) {
	for range listNamesTries {
		s, keys := ac.Settings(), ac.HistoryKeys()
		b, keep, err := ac.readSpaceLists(s, keys)
		if errors.Is(err, errListsChanged) {
			continue
		}
		if err != nil {
			if !ac.spaceMoving() { // a space on its way is where neither key says for a moment
				ac.listNamesSaid(err)
			}
			return nil, false
		}
		if ac.Steps != nil {
			_ = ac.Steps(stepListNamesRead, store.Landing{}) // a test's change meanwhile; no stop
		}
		// The moves before the settings: a move swaps the settings and then
		// goes on to the next stage, so one that began before the look at
		// the moves is seen by one of the two, never by neither.
		if ac.spaceMoving() {
			return nil, false
		}
		if ac.Settings().Spaces() != s.Spaces() || !slices.Equal(ac.HistoryKeys(), keys) {
			continue
		}
		if keep {
			ac.SpaceLists.Store(b)
		}
		ac.listNamesSaid(nil)
		return b.Names, true
	}
	return nil, false
}

// listNamesSaid: err, why the names of the spaces' lists can't be told,
// logged where it isn't the one logged last (once per cause, not per
// message read); nil, once they can, forgets it, so the same cause after
// a fix is logged anew.
func (ac *Access) listNamesSaid(err error) {
	why := ""
	if err != nil {
		why = err.Error()
	}
	said := &ac.listNamesLog
	said.Lock()
	defer said.Unlock()
	if said.last != why && why != "" {
		oplog.Logf("which lists the spaces have can't be told, so every commit message or source that may name one is hidden "+
			"from everyone until this is mended: %s", why)
	}
	said.last = why
}

// spaceMoving: a space is on its way between a made one and a private one
// (Share…, Make private: an open intent before its settings are swapped),
// so that its registry may lie under neither owner; so too where the open
// moves can't be told.
func (ac *Access) spaceMoving() bool {
	open, err := ac.OpenSpaceIntents()
	return err != nil || slices.ContainsFunc(open, func(si store.SpaceIntent) bool {
		return si.Stage == store.SpaceStageStart || si.Stage == store.SpaceStageFiles
	})
}

// errListsChanged: a registry changed while they were read, so a list may
// have been carried from one not read yet into one read before.
var errListsChanged = errors.New("a space's lists changed while they were read")

// readSpaceLists: the lists' names under the settings s and the wiki's
// stores keys: the book kept where the owners and the look are its own,
// else read anew, errListsChanged where their look is another one after
// it. keep false where what was read isn't to be kept (spaceListsLook's
// sure).
func (ac *Access) readSpaceLists(s *people.Settings, keys []storage.StoreKey) (b *tasksyntax.SpaceListBook, keep bool, err error) {
	owners, err := ac.listNameOwners(s)
	if err != nil {
		return nil, false, err
	}
	look, sure := ac.spaceListsLook(owners, keys)
	if b := ac.SpaceLists.Load(); sure && b != nil && slices.Equal(b.Owners, owners) && b.Look == look {
		return b, true, nil
	}
	b = &tasksyntax.SpaceListBook{Owners: owners, Look: look, Names: map[string][]Owner{}}
	for _, owner := range owners {
		r, err := ac.spaceRegistry(owner, keys)
		if err != nil {
			return nil, false, fmt.Errorf("the lists of the space in %s (%s): %w", ac.Layout().OwnerFolder(owner), unlistedRegistry, err)
		}
		for _, l := range r.Lists {
			b.Names[l.Name] = append(b.Names[l.Name], owner)
		}
		if ac.Steps != nil {
			_ = ac.Steps(stepListRegistryRead, store.Landing{}) // a test's change meanwhile; no stop
		}
	}
	if after, _ := ac.spaceListsLook(owners, keys); after != look {
		return nil, false, errListsChanged
	}
	return b, sure, nil
}

// listNameOwners: whose lists' names are hidden from who doesn't see
// them, under the settings s: the main space's (SharedOwner); every made
// space's with a folder, those of the wiki's stores (madeSpaces) and
// those no store lists, their file gone (UnlistedSpaces); those of the
// private spaces a made one's lists may have been carried into
// (besideMadeOwners); and those of each private space Make private made
// of a made one (endedPrivateOwners). Never those of another space that
// was always private: whoever writes a name in a message learns whether
// it is a hidden list's, and so could test for them.
//
// An error where a folder can't be listed, where no space's file can be
// told, and where one that can't be read may be of a space Make private
// ended: some user has a private space's folder of its name (whether or
// not a folder of the name lies at the top, which may be a stray one).
func (ac *Access) listNameOwners(s *people.Settings) ([]Owner, error) {
	spaces, err := ac.madeSpaces()
	if err != nil {
		return nil, err
	}
	unlisted, err := ac.UnlistedSpaces()
	if err != nil {
		return nil, err
	}
	for _, name := range unlisted {
		if !slices.Contains(spaces, name) {
			spaces = append(spaces, name)
		}
	}
	unread, all := s.Spaces().MadeUnread()
	if all {
		return nil, errors.New("the spaces' files can't be told")
	}
	for _, name := range unread {
		holders, err := ac.privateHolders(name)
		if err != nil {
			return nil, err
		}
		if len(holders) > 0 {
			return nil, fmt.Errorf("%s can't be read, and Make private may have ended it, as %s has a private space's folder of the name",
				people.SpaceFileName(name), strings.Join(holders, ", "))
		}
	}
	beside, err := ac.besideMadeOwners(s, spaces)
	if err != nil {
		return nil, err
	}
	owners := append(tasksyntax.SpaceListOwners(spaces), beside...)
	for _, sp := range s.Spaces().ByName() {
		if !sp.EndedPrivate {
			continue
		}
		ended, err := ac.endedPrivateOwners(sp.Space)
		if err != nil {
			return nil, err
		}
		owners = append(owners, ended...)
	}
	return owners, nil
}

// besideMadeOwners: the private spaces that share the name of a made
// space that isn't ended (made: those with a folder, a file or not; and
// every one with a file) and are of a user its file names as owning it;
// of every user where there is no file, or it names no user owning or a
// member that can't be read. Make private carries the lists one by one
// before the made space's file says ended (moveIntoPrivate), so one that
// is running or stopped has some there. A space beside a made one that
// was always private counts too: nothing tells the two apart. A file that
// can't be read is listNameOwners' to refuse.
func (ac *Access) besideMadeOwners(s *people.Settings, made []string) ([]Owner, error) {
	names := slices.Concat(made, s.Spaces().Names())
	slices.Sort(names)
	var out []Owner
	for _, name := range slices.Compact(names) {
		var users []string
		told := false
		if sp := s.Spaces().Space(name); sp != nil {
			if sp.Ended || sp.Broken != "" {
				continue
			}
			users = usersOwning(sp.Space)
			told = len(users) > 0 && len(sp.Unread) == 0
		}
		var err error
		if told {
			users, err = ac.holdersAmong(s, users, name)
		} else {
			users, err = ac.privateHolders(name)
		}
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			out = append(out, taskmodel.PrivateSpaceOwner(u, name))
		}
	}
	return out, nil
}

// usersOwning: the users sp's list names as owning it, each once.
func usersOwning(sp people.Space) []string {
	var out []string
	for _, e := range sp.Entries {
		if e.Role == people.SpaceOwns && isUserEntry(e.Who) && !slices.Contains(out, e.Who) {
			out = append(out, e.Who)
		}
	}
	return out
}

// isUserEntry: who, a space's entry, is a user's name.
func isUserEntry(who string) bool {
	return place.UserNameRE.MatchString(who) && who != place.EveryoneEntry && who != place.AdminsEntry
}

// holdersAmong: those of users with a private space called name: by the
// settings, as its folder may come only with the first list carried into
// it, or by its folder (holdsPrivate). No other user's is looked at.
func (ac *Access) holdersAmong(s *people.Settings, users []string, name string) ([]string, error) {
	var out []string
	for _, u := range users {
		there, blocked, err := ac.holdsPrivate(u, name)
		if err != nil {
			return nil, err
		}
		if there || !blocked && s.Spaces().PrivateSpace(u, name) {
			out = append(out, u)
		}
	}
	return out, nil
}

// holdsPrivate: user has a folder for a private space called name, as
// privateHolders finds them; blocked: a link or a file is in its way
// (store.HoldsPrivate), so there is none.
func (ac *Access) holdsPrivate(user, name string) (there, blocked bool, err error) {
	l := ac.Layout()
	if l == place.SpaceStores && store.OpenerInUse() == nil {
		return ac.HoldsPrivate(user, name)
	}
	top, ok := l.UsersFolder()
	if !ok {
		return false, false, errNoLayout
	}
	inner, err := ac.wikiPages().Folders(context.Background(), path.Join(top, user))
	return slices.Contains(inner, path.Join(top, user, name)), false, err
}

// endedPrivateOwners: whose private space the made space sp, which Make
// private ended, became. Its file names its one owner, but loses the name
// when that user is removed, so, in this order: the private spaces of its
// name whose repository is the file's (Repo, told by .zone/repos, which
// keeps a removed user's); the one owner its file names; every private
// space of its name, its user in the settings or not. The last two leave
// out a space that .zone/repos says is another repository. None is no
// lists.
//
// So where the file names neither (an import's, or on SQLite, which has
// no repositories, any whose user was removed) or two owners, a space of
// the name that was always private has its lists' names hidden too:
// nothing tells which it is. An error where .zone/repos or the users'
// folders can't be read; and, where the repository doesn't tell, where
// its members can't all be read or its one entry is no user owning: a
// hand's change, of which whose the space is can't be told.
func (ac *Access) endedPrivateOwners(sp people.Space) ([]Owner, error) {
	l := ac.Layout()
	var first map[storage.StoreKey]string
	if sp.Repo != "" {
		var err error
		if first, err = ac.RepoFirstCommits(); err != nil {
			return nil, err
		}
	}
	if same := sameRepoOwners(l, first, sp); len(same) > 0 {
		return same, nil
	}
	var users []string
	switch one := len(sp.Entries) == 1; {
	case len(sp.Unread) > 0 || one && !endedOwnerAlone(sp):
		return nil, fmt.Errorf("%s says that Make private ended the space, but its members don't name its one owner", people.SpaceFileName(sp.Name))
	case one:
		users = []string{sp.Entries[0].Who}
	default:
		var err error
		if users, err = ac.privateHolders(sp.Name); err != nil {
			return nil, err
		}
	}
	var out []Owner
	for _, u := range users {
		owner := taskmodel.PrivateSpaceOwner(u, sp.Name)
		folder := l.OwnerFolder(owner)
		if folder == place.NoOwnersFolder || first[storage.StoreKey(folder)] != "" { // no private space's name, or another repository
			continue
		}
		out = append(out, owner)
	}
	return out, nil
}

// sameRepoOwners: the private spaces of sp's name whose repository, by
// first (each store's first commit), is the one sp's file names, by folder.
func sameRepoOwners(l place.StoreLayout, first map[storage.StoreKey]string, sp people.Space) []Owner {
	var same []Owner
	for key, sha := range first {
		owner, ok := l.FolderOwner(string(key))
		if name, private := owner.Space(); ok && private && name == sp.Name && sha == sp.Repo {
			same = append(same, owner)
		}
	}
	slices.SortFunc(same, func(a, b Owner) int { return strings.Compare(l.OwnerFolder(a), l.OwnerFolder(b)) })
	return same
}

// endedOwnerAlone: the one entry of sp, a space Make private ended, is a
// user owning it.
func endedOwnerAlone(sp people.Space) bool {
	who := sp.Entries[0].Who
	return sp.EndedPrivateOf(who) && isUserEntry(who)
}

// privateHolders: the users with a folder for a private space called
// name, in the settings or not, A–Z: on disk (store.PrivateHolders), or,
// where the wiki is kept whole in one store, those it holds something for.
func (ac *Access) privateHolders(name string) ([]string, error) {
	l := ac.Layout()
	if l == place.SpaceStores && store.OpenerInUse() == nil {
		return ac.PrivateHolders(name)
	}
	top, ok := l.UsersFolder()
	if !ok {
		return nil, errNoLayout
	}
	folders, err := ac.wikiPages().Folders(context.Background(), top)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, f := range folders {
		inner, err := ac.wikiPages().Folders(context.Background(), f)
		if err != nil {
			return nil, err
		}
		if place.UserNameRE.MatchString(path.Base(f)) && slices.Contains(inner, path.Join(f, name)) {
			out = append(out, path.Base(f))
		}
	}
	slices.Sort(out)
	return out, nil
}

// unlistedFiles: the files of owner's space where none of the wiki's
// stores keys is its folder, by the disk (store.UnlistedFiles);
// listed true where one is (or the wiki is one store), whose registry the
// task store reads. The task store asked of an unlisted one says "not
// there", which is no answer.
func (ac *Access) unlistedFiles(owner Owner, keys []storage.StoreKey) (files storage.Files, listed bool, err error) {
	key := storage.StoreKey(ac.Layout().OwnerFolder(owner))
	if owner.Shared() || slices.Contains(keys, "") || slices.Contains(keys, key) {
		return nil, true, nil
	}
	files, err = ac.UnlistedFiles(key, ac.SpaceStoreRules(string(key)))
	return files, false, err
}

// unlistedRegistry: a registry's rel in its space's own store.
const unlistedRegistry = taskfiles.DirName + "/" + taskfiles.ListsName

// spaceRegistry: owner's registry, wherever its space is kept
// (unlistedFiles); an empty one where there is none, an error where it
// can't be read or is none.
func (ac *Access) spaceRegistry(owner Owner, keys []storage.StoreKey) (*taskfiles.Registry, error) {
	files, listed, err := ac.unlistedFiles(owner, keys)
	if listed {
		return ac.TaskFiles.ReadListsStrict(owner)
	}
	var file storage.File
	if err == nil {
		file, err = files.Open(context.Background(), unlistedRegistry)
	}
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return &taskfiles.Registry{}, nil
	case err != nil:
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	r, ok := taskfiles.ParseRegistry(raw)
	if !ok {
		return nil, taskfiles.ErrCorrupt
	}
	return r, nil
}

// spaceRegistryStamp: the stamp of owner's registry, wherever its space
// is kept (unlistedFiles); "" where there is none, an error where it
// can't be looked at.
func (ac *Access) spaceRegistryStamp(owner Owner, keys []storage.StoreKey) (string, error) {
	files, listed, err := ac.unlistedFiles(owner, keys)
	if listed {
		return ac.TaskFiles.RegistryStamp(owner)
	}
	var info storage.FileInfo
	if err == nil {
		info, err = files.Stat(context.Background(), unlistedRegistry)
	}
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	}
	return info.At.String(), nil
}

// spaceListsLook: a word that is another one when the lists of owners may
// have changed: each one's registry by its stamp (spaceRegistryStamp: the
// store's look at the file, a change by hand too, a file put in its
// place), and the task store's count of its own writes to them (Word). A
// look at each file, not a read; for a space no store lists, its folder
// and the way to it are looked at and opened too. sure false where a
// registry couldn't be looked at (an error but "not there"): the word then
// says nothing, and what is read by it is not kept, so the next look reads
// again rather than keeping names a blank stood for; so where a registry
// is pending (a write's, not landed: RegistryPending).
func (ac *Access) spaceListsLook(owners []Owner, keys []storage.StoreKey) (word string, sure bool) {
	var b strings.Builder
	sure = true
	var places []taskfiles.Place
	for _, owner := range owners {
		stamp, err := ac.spaceRegistryStamp(owner, keys)
		if err != nil || ac.TaskFiles.RegistryPending(owner) {
			sure = false // a pending registry's lists are never kept: its write may not land
		}
		b.WriteString(stamp + " ")
		places = append(places, taskfiles.Place{Owner: owner})
	}
	return b.String() + ac.TaskFiles.Word(taskfiles.Everyone, places), sure
}
