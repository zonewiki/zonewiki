// A made space made private (Make private, docs/spec/spaces.md):
// MakePrivateOp, planned (planMakePrivate), resumed when it stopped
// (makePrivateAgain), its pages moved into its owner's Private
// (moveIntoPrivate) and its lists after. Moved out of spaceops.go, whose
// comment says what holds for every space operation.

package spaces

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// makePrivate: a made space's making private as it was asked for
// (planMakePrivate): the space, its folder from, the folder in its
// owner's Private it goes to, the files of its pages and what a yes to it
// is a yes to.
type makePrivate struct {
	space    people.Space
	from, to string
	paths    []string
	tasks    carriedTasks
	ask      said
	asked    *shared.AskError // ask, with what its yes is to besides its words
	// again: it finishes a Make private that stopped (makePrivateAgain);
	// there: the private space's file is there, so it isn't written.
	again, there bool
	// moves: the space's pages, each to its name in Private, as the plan
	// listed them (folderMoves), whole: what its question's yes is to.
	moves map[string]string
	// plain: the links the move of moves writes as their words, by the
	// page's slug (MoveAskPlain): what its question lists.
	plain map[string][]string
	// logs: a refusal for files the history doesn't keep names them in the log
	// (makePrivateUnkept); not where only the offer is asked.
	logs bool
}

// OffersMakePrivate: Manage… of the made space name offers user Make
// private: to an owner of it (through a group too) who may make a private
// space, for any made space but the main one, one named index, which
// never can be one, or home, which can only finish one that stopped
// (MakeablePrivateSpaceName, makePrivateFinishes). It is offered where
// MakePrivateOp refuses it too (one more in the space, a private space of
// the name), so its refusal says what is in the way; MakePrivateYes tells
// whether it would ask.
func (sps *Spaces) OffersMakePrivate(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	return ok && name != place.MainSpaceFile && place.PrivateSpaceName(name) && sps.ManagesSpace(user, name) &&
		sps.OwnedBy(p, user) && sps.MayMakePrivateSpace(user) &&
		(place.MakeablePrivateSpaceName(name) || sps.makePrivateFinishes(user, name))
}

// makePrivateFinishes: Make private of the made space name by user would
// finish one that stopped (makePrivateAgain); false where it can't be
// told.
func (sps *Spaces) makePrivateFinishes(user access.Asker, name string) bool {
	sp, p, err := sps.spaceToManage(user, name)
	if err != nil {
		return false
	}
	again, _, _, err := sps.makePrivateAgain(user, sp, p)
	return err == nil && again
}

// MakePrivateOp makes the made space name a private space of user's:
// offered while its member list is one entry, user by name, owning (a
// group, everyone or admins, even one that takes in only user, refuse it;
// so does the main space, an archived one, what would stop its task
// lists' move (makePrivateTasks), a file in its folder that is no page
// and the history doesn't keep as it is, which its end would delete
// (endUnkeptRefused), and a private space of the name or anything where
// its folder would land). Asked first (AskError) unless
// confirmed is the yes to that question (MakePrivateYes), which names its
// lists and stands for their tasks. Then, under the space's file's lock
// and from its list as stored, which must still be that one entry (an
// owner who added someone meanwhile refuses it, nothing moved), its pages
// move to spaces/~/<user>/<name> by the folder move (MoveFolderOp); the
// private space's file is written with its title; its lists move there,
// their tasks no one's to do or follow (movePrivateLists); then, once
// its task folder holds nothing, the space ends as one with nothing in it
// does (endMadePrivate). A stop after any step leaves everything where
// user alone sees it, as before, and never ends a space with lists in it;
// Make private again then takes the steps not yet taken (makePrivateAgain:
// what is on disk tells which), asked anew.
func (sps *Spaces) MakePrivateOp(ph shared.PagesHeld, user access.Asker, name, confirmed string) error {
	if err := sps.CheckHeld(ph, "MakePrivateOp"); err != nil {
		return err
	}
	mk, err := sps.planMakePrivate(user, name, true)
	if err != nil {
		return err
	}
	if confirmed != mk.asked.Digest() {
		return mk.asked
	}
	if sps.makePrivateRenamesWhole(mk) {
		return sps.makePrivateStore(ph, user, mk)
	}
	return sps.moveIntoPrivate(ph, user, mk)
}

// makePrivateStore: Make private under SpaceStores, asked and checked by
// MakePrivateOp: the made space's folder (its store) renamed with its
// repository into user's private space of its name by the space's move
// (moveSpaceStore), its history, uploads and task files along, the made
// space's file kept ended = private. Under the settings lock, before the
// intent: its list as stored still user alone, owning (an owner who
// added someone since refuses it, nothing written).
func (sps *Spaces) makePrivateStore(ph shared.PagesHeld, user access.Asker, mk makePrivate) error {
	f := spaceMoveFile{Name: mk.space.Name, Title: mk.space.Title}
	si := store.SpaceIntent{Old: storage.StoreKey(mk.from), New: storage.StoreKey(mk.to), Direction: store.SpacePrivate}
	return sps.moveSpaceStore(ph, user, si, f, func(h *store.SettingsLock) error {
		path, err := sps.HeldSpaceFile(h, mk.space.Name)
		if err != nil {
			return err
		}
		if !soleOwner(people.ReadSpace(path, mk.space.Name), user.Name) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateNotAlone, mk.space.Title, user.Name)
		}
		return nil
	})
}

// makePrivateRenamesWhole: mk renames the made space's folder whole
// with its repository (makePrivateStore): under SpaceStores, unless it
// finishes a Make private that stopped before (makePrivateAgain), which
// goes on as it began.
func (sps *Spaces) makePrivateRenamesWhole(mk makePrivate) bool {
	return sps.Layout() == place.SpaceStores && !mk.again
}

// MakePrivateYes: what a yes to making the made space name private is
// for user (MakePrivateOp); "" where it is refused.
func (sps *Spaces) MakePrivateYes(user access.Asker, name string) string {
	mk, err := sps.planMakePrivate(user, name, false) // a question's offer: no refusal to log
	if err != nil {
		return ""
	}
	return mk.asked.Digest()
}

// planMakePrivate: the making private of the space name as user asks for
// it, checked by the settings in effect (MakePrivateOp says what refuses
// it), with its question and yes: the question's Digest with the space's
// name, the pages, the member list and the lists and their tasks' ids as
// its facts, so a yes is none to another space of the same title and
// holds no longer once another page, entry or task is there. One that finishes a
// Make private that stopped (makePrivateAgain) asks its own question,
// saying what is there already, so the first one's yes doesn't answer it.
// logs: a refusal for unkept files names them in the log (not for
// MakePrivateYes, which End's question asks each time).
func (sps *Spaces) planMakePrivate(user access.Asker, name string, logs bool) (makePrivate, error) {
	sp, p, err := sps.spaceToManage(user, name)
	from, to, foldersErr := sps.makePrivateFolders(user, name, p)
	mk := makePrivate{space: sp, from: from, to: to, logs: logs}
	switch {
	case err == nil && !sps.Sees(p, user):
		err = refusal.ErrNotFound // an admin who isn't in it: no space of theirs
	case err == nil:
		mk.again, mk.there, mk.moves, err = sps.makePrivateAgain(user, sp, p)
		if err == nil {
			err = sps.makePrivateRefused(user, sp, p, mk.again)
		}
		err = cmp.Or(err, foldersErr) // the main space's own refusal says more than its folders'
	}
	if err != nil {
		return makePrivate{}, err
	}
	mk.tasks, err = sps.makePrivateTasks(user, sp, mk.there)
	if err == nil {
		err = sps.makePrivateResumeHers(user, mk)
	}
	if err != nil {
		return makePrivate{}, err
	}
	var others []string
	mk.paths, _, others = sps.FolderHolds(mk.from)
	if err := sps.makePrivateUnkept(user, mk, others, false); err != nil {
		return makePrivate{}, err // its end would refuse it, after the pages moved
	}
	if err := sps.makePrivateMoveChecked(user, &mk); err != nil {
		return makePrivate{}, err
	}
	mk.ask = msgMakePrivateAsk.With(sp.Title, pagesSaid(len(mk.paths)), mk.to, sps.makePrivateNameSaid(p))
	if mk.again {
		mk.ask = sps.makePrivateAgainAsk(user, mk)
	} else if len(mk.tasks.lists) > 0 {
		mk.ask = msgMakePrivateListsGo.With(mk.ask, hashNames(mk.tasks.lists), history.Counted(len(mk.tasks.ids), "task", "tasks"))
	}
	mk.ask, mk.asked = sps.makePrivateAsked(mk)
	return mk, nil
}

// makePrivateMoveChecked: the folder move of mk's pages (mk.moves, a
// listing that isn't whole refused in makePrivateAgain, pages or none)
// as Move folder… checks it (CheckFolderPages), with the yes to its own
// question (MoveAskPlain), and the links it writes as their words put
// in mk.plain, for mk's question to list. err: a refusal of the move, or
// those links can't be worked out, which refuses it too. Nothing to check
// where the folder is renamed whole, which writes no link plain.
func (sps *Spaces) makePrivateMoveChecked(user access.Asker, mk *makePrivate) error {
	if sps.makePrivateRenamesWhole(*mk) {
		return nil
	}
	yes := ""
	if len(mk.moves) > 0 {
		ask, plain, err := sps.MoveAskPlain(user, mk.moves)
		if err != nil {
			return err
		}
		if mk.plain = plain; ask != nil {
			yes = ask.Digest()
		}
	}
	if len(mk.paths) == 0 {
		return nil
	}
	_, err := sps.CheckFolderPages(user, mk.from, mk.to, yes)
	return err
}

// makePrivateAsked: the question of mk (its words so far, mk.ask) with the
// links its move writes as their words (mk.plain: PlainLinksSaid), and
// what its yes is to: the space's name, the pages, the member list, the
// lists and their tasks' ids, and those links.
func (sps *Spaces) makePrivateAsked(mk makePrivate) (said, *shared.AskError) {
	sp := mk.space
	ask := sps.PlainLinksSaid(mk.ask, tasksyntax.NameList(sp.Title), len(mk.paths), mk.plain)
	return ask, &shared.AskError{Said: ask, Facts: fmt.Sprintf("make private %q\npaths %q\nentries %q\nlists %q\ntasks %q\n",
		sp.Name, mk.paths, SpaceEntriesText(sp.Entries), mk.tasks.lists, mk.tasks.ids) + sps.PlainLinksFacts(mk.plain)}
}

// makePrivateFolders: the folder of the space name (at p) that Make
// private moves from and the folder of user's private space it moves to,
// under the layout; refused where the space has none (never the wiki's
// top read as its folder) or no private space's folder is there for its
// name (home under SpaceStores: privateFolderRefused).
func (sps *Spaces) makePrivateFolders(user access.Asker, name string, p place.Place) (from, to string, err error) {
	l := sps.Layout()
	from, ok := l.Folder(p)
	if !ok {
		return "", "", refusal.Refuse(msgSpaceNoFolder, name)
	}
	if to, ok = l.PrivateSpaceFolder(user.Name, name); !ok {
		return "", "", privateFolderRefused(name)
	}
	return from, to, nil
}

// privateFolderRefused: the refusal where the layout gives no folder to
// the private space name of a user (PrivateSpaceFolder's ok): its name's
// (privateSpaceNameRefused: home under SpaceStores), else none found;
// never nil, so no folder is never read as one.
func privateFolderRefused(name string) error {
	if err := privateSpaceNameRefused(name); err != nil {
		return err
	}
	return refusal.ErrNotFound
}

// makePrivateRefused: why user can't make the space sp (at p), which they
// manage, private, nil when they can: not the main space, one they don't
// write in (an archived one), one whose list is other than user alone by
// name, owning, one named index or home (privateSpaceNameRefused), home
// unless it finishes a Make private that stopped; not
// without a Private to
// make it in, nor where a private space of
// the name, its file (one that can't be read too) or its folder (a link
// or anything that can't be looked at too) is there, unless it finishes a
// Make private that stopped (again: makePrivateAgain).
func (sps *Spaces) makePrivateRefused(user access.Asker, sp people.Space, p place.Place, again bool) error {
	switch {
	case !sps.MayMakePrivateSpace(user):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	case sp.Name == place.MainSpaceFile:
		return refusal.Refuse(msgMakePrivateMain)
	case !sps.Writes(p, user):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, p))
	case !soleOwner(sp, user.Name):
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateNotAlone, sp.Title, user.Name)
	case again: // of a private space's name alone (makePrivateAgain), home too
		return nil
	case !place.MakeablePrivateSpaceName(sp.Name):
		return privateSpaceNameRefused(sp.Name)
	}
	if there, _ := sps.SpaceFileThere(privateSpaceFile(user.Name, sp.Name)); there { // or can't be looked at
		return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateSpaceThere, sp.Name, sp.Title)
	}
	return sps.folderInTheWay(user, sp, p)
}

// folderInTheWay: the refusal of making the space sp (at p) private where
// a folder of its name holding anything is in user's Private, or a link, a
// file or a folder that can't be looked at to the end; nil where none is,
// or, under OneStore, the folder holds no page: the uploads Share… left
// there, which become the private space's own again (a page or upload of
// the same name as one moved is refused or numbered by the move, never
// written over). Under SpaceStores the space's folder moves whole, only to
// where nothing is (spaceMoveFolderFree), so uploads alone refuse it here,
// before the question.
// A folder holding pages where the space holds none is Make private
// again's (makePrivateAgain), asked before this.
func (sps *Spaces) folderInTheWay(user access.Asker, sp people.Space, p place.Place) error {
	to, ok := sps.Layout().PrivateSpaceFolder(user.Name, sp.Name)
	if !ok {
		return privateFolderRefused(sp.Name)
	}
	held, notFolder, err := sps.FolderUse(to)
	switch {
	case err != nil:
		oplog.Logf("%s couldn't all be looked at, so no space is made private into it: %v", to, err)
	case !held:
		return nil
	case !notFolder && sps.Layout() == place.OneStore:
		if pages, err := sps.folderMoves(to, to); err != nil || len(pages) == 0 {
			return err
		}
	}
	return sps.privateFolderThere(to, err == nil)
}

// privateFolderThere: the refusal of making a space private where to, the
// folder it would take in its user's Private, holds something (looked) or
// couldn't be looked at to the end: theirs to rename or move, but where no
// space keeps it, under SpaceStores, the host's to move on the disk
// (PlaceOnDisk), or, held by a wiki kept whole, theirs to make a private
// space of first.
func (sps *Spaces) privateFolderThere(to string, looked bool) error {
	there, _, err := sps.PlaceOnDisk(to)
	switch {
	case there || err != nil:
		return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivatePlaceNoSpaces, to)
	case looked && sps.Layout() == place.SpaceStores:
		return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateFolderNoSpaces, to)
	}
	return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateFolderThere, to)
}

// makePrivateAgain: Make private of the space sp (at p) finishes one that
// stopped (again: the steps not yet taken, by what is there): sp holds no
// pages, and user's Private holds the private space of its name, its file
// there and read (there: its lists, those moved already, are its own), or
// under OneStore, a folder of its name holding pages and no file at all
// (the pages moved, the file not yet written; under SpaceStores the folder
// is renamed whole and a start finishes it, so no stop leaves one: it is
// no one's, in the way as folderInTheWay says); refused where the store
// can't see all of that folder (FolderUse); for home (no new private
// space's name) the folder only with the lists of one she removed
// (privateSpaceBack).
// Nothing tells a stop from a private space of
// hers of the name beside an empty made space: the question says the lists
// go into the private space there (makePrivateAgainAsk). Never where that
// folder is a link, a file or a folder that can't be looked at to the end,
// nor where the file is there but isn't read: refused as before. The
// pages are counted by the store's listing of each folder, and only for a
// space user alone owns; a listing that isn't whole (folderMoves) is the
// error, as no count tells there whether pages were left. moves: the
// space's pages, each to its name in Private (folderMoves: the one
// listing of them the plan makes), nil where it isn't user's alone. Its
// move by a store's folder left open is no such stop (makePrivateMoving).
func (sps *Spaces) makePrivateAgain(user access.Asker, sp people.Space, p place.Place) (again, there bool, moves map[string]string, err error) {
	if !sps.MayMakePrivateSpace(user) || !soleOwner(sp, user.Name) || !place.PrivateSpaceName(sp.Name) {
		return false, false, nil, nil // no more said (makePrivateRefused)
	}
	if err := sps.makePrivateMoving(user, sp.Name, p); err != nil {
		return false, false, nil, err
	}
	l := sps.Layout()
	from, ok := l.Folder(p)
	if !ok {
		return false, false, nil, refusal.Refuse(msgSpaceNoFolder, sp.Name)
	}
	to, ok := l.PrivateSpaceFolder(user.Name, sp.Name)
	if !ok {
		return false, false, nil, nil // no stop to finish where the space has no folder (makePrivateRefused)
	}
	inFrom, err := sps.folderMoves(from, to)
	if err != nil || len(inFrom) > 0 {
		return false, false, inFrom, err
	}
	if _, notFolder, err := sps.FolderUse(to); err != nil {
		oplog.Logf("%s couldn't all be looked at, so no space is made private into it: %v", to, err)
		return false, false, nil, sps.privateFolderThere(to, false)
	} else if notFolder {
		return false, false, inFrom, nil // refused as before (folderInTheWay)
	}
	if sps.ownPrivateSpace(user, sp.Name) {
		return true, true, inFrom, nil
	}
	if l != place.OneStore {
		return false, false, inFrom, nil // no stop's: in the way as folderInTheWay says
	}
	again, err = sps.makePrivateLeftFolder(user, sp, to)
	if err != nil {
		return false, false, nil, err
	}
	return again, false, inFrom, nil
}

// makePrivateLeftFolder: under OneStore, the folder to of user's Private
// holds what a Make private of sp left there that stopped before it wrote
// the private space's file: pages, and no file (makePrivateAgain).
func (sps *Spaces) makePrivateLeftFolder(user access.Asker, sp people.Space, to string) (bool, error) {
	pages, err := sps.folderMoves(to, to)
	if err != nil {
		return false, err
	}
	fileThere, _ := sps.SpaceFileThere(privateSpaceFile(user.Name, sp.Name)) // one that can't be looked at is there
	// home, no new private space's name, only where a space of hers was
	// (privateSpaceBack): pages alone tell no stop from a folder of hers.
	back := place.MakeablePrivateSpaceName(sp.Name) || sps.privateSpaceBack(user.Name, sp.Name)
	return len(pages) > 0 && !fileThere && back, nil
}

// makePrivateMoving: the refusal of Make private of user's made space name
// (at p) where a space's move left open names its place or the one it
// would take (spaceMoveNaming: being shared or made private): the next
// start finishes that one, or it can't be told. Nil where none does, and
// where spaces are no stores of their own, which no such move names.
func (sps *Spaces) makePrivateMoving(user access.Asker, name string, p place.Place) error {
	if sps.Layout() != place.SpaceStores {
		return nil
	}
	from, to, err := sps.makePrivateFolders(user, name, p)
	if err != nil {
		return nil // no folder to move: refused by the caller's own checks
	}
	return sps.spaceMoveNaming(storage.StoreKey(from), storage.StoreKey(to))
}

// makePrivateResumeHers: the refusal of Make private again into user's
// folder of the space's name that has no file (mk.again, not mk.there),
// nil for any other, where a plain list name on its pages names a personal
// list of user's and no list carried in (keepPlainListsFind). The folder
// may be the pages of a Make private that stopped, where such a name meant
// a list of the made space, or a folder of hers, where it means her own:
// nothing on disk tells, so it is left to her, nothing written. A page
// that can't be read refuses, naming it.
func (sps *Spaces) makePrivateResumeHers(user access.Asker, mk makePrivate) error {
	if !mk.again || mk.there {
		return nil
	}
	var hers []string
	sps.TaskFiles.Lock()
	_, err := sps.keepPlainListsFind(user, mk.space.Name, func(l string) {
		if !slices.Contains(mk.tasks.lists, l) && !slices.Contains(hers, l) {
			hers = append(hers, l)
		}
	})
	sps.TaskFiles.Unlock()
	if err != nil || len(hers) == 0 {
		return err
	}
	slices.Sort(hers)
	return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateResumeHers, mk.to, hashNames(hers), hers[0], mk.to)
}

// makePrivateAgainAsk: the question of Make private again (mk.again): the
// space holds no pages, its folder or the private space of its name is in
// Private already (the folder becoming the private space where its file
// isn't there), the lists still to go into it, and the end.
func (sps *Spaces) makePrivateAgainAsk(user access.Asker, mk makePrivate) said {
	ask := msgMakePrivateAgainFolder.With(mk.space.Title, mk.to, mk.space.Title)
	if mk.there {
		ask = msgMakePrivateAgainSpace.With(mk.space.Title, sps.PrivateSpaceTitle(user, mk.space.Name))
	}
	if len(mk.tasks.lists) > 0 {
		ask = msgMakePrivateAgainLists.With(ask, hashNames(mk.tasks.lists), history.Counted(len(mk.tasks.ids), "task", "tasks"))
	}
	return msgMakePrivateAgainEnd.With(ask, msgMakePrivateNameGone.With()) // no repo in its ended file
}

// makePrivateNameSaid: who can take the name of the made space at p once
// it is private: its user, where its repository goes along whole
// (storeOfItsOwn), which Share… of it is told by (shareTakesBack); else,
// or where that can't be told, no one.
func (sps *Spaces) makePrivateNameSaid(p place.Place) said {
	if own, err := sps.storeOfItsOwn(p); err != nil || !own {
		return msgMakePrivateNameGone.With()
	}
	return msgMakePrivateNameHers.With()
}

// soleOwner: the space sp's list, as read, is one entry, the user name by
// name, owning, and it is no ended space nor one whose file can't be read.
func soleOwner(sp people.Space, name string) bool {
	return sp.Broken == "" && !sp.Ended && len(sp.Unread) == 0 && len(sp.Entries) == 1 &&
		sp.Entries[0] == people.SpaceEntry{Who: name, Role: people.SpaceOwns}
}

// folderMoveYes: the yes to the folder move's own question
// (CheckFolderPages) of the pages of from moved to to as they are listed
// now (movePlainYes), which the question of making the space private or of
// ending it stands for: who gains or loses them it says itself, and the
// links the move writes as their words are those it listed (plain). A
// listing that isn't whole is the error.
func (sps *Spaces) folderMoveYes(user access.Asker, from, to string, plain map[string][]string) (string, error) {
	moved, err := sps.folderMoves(from, to)
	if err != nil {
		return "", err
	}
	return sps.movePlainYes(user, moved, plain)
}

// movePlainYes: the yes to the folder move's own question of the pages
// moved (MoveAskPlain, under user's settings), "" where it asks none,
// which the question of Share…, Make private or End stands for: refused
// where the move would write as their words other links than asked,
// the ones that question listed, so none goes plain unasked; and where
// they can't be worked out (MoveAskPlain's err).
func (sps *Spaces) movePlainYes(user access.Asker, moved map[string]string, asked map[string][]string) (string, error) {
	ask, plain, err := sps.MoveAskPlain(user, moved)
	if err != nil {
		return "", err
	}
	if !maps.EqualFunc(plain, asked, slices.Equal[[]string]) {
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgMoveLinksPlainChanged)
	}
	if ask == nil {
		return "", nil
	}
	return ask.Digest(), nil
}

// moveIntoPrivate moves mk's pages into their owner's Private
// (MoveFolderPages), writes the private space's file (setPrivateTitle),
// moves the space's lists there (movePrivateLists) and ends the space
// once it holds nothing (endMadePrivate), under the lock of the space's
// file, which every change of its list takes, held from the check that
// its list as stored is still user alone, owning, to its end: refused
// otherwise, nothing moved; nobody added in between. Moved but not all
// committed goes on (it shows in Uncommitted). A file that can't be
// written moves no list: the space ends where it holds none, as before.
func (sps *Spaces) moveIntoPrivate(ph shared.PagesHeld, user access.Asker, mk makePrivate) error {
	path, unlock, err := sps.LockSpaceFile(mk.space.Name)
	if err != nil {
		return err
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	defer unlock()
	if !soleOwner(people.ReadSpace(path, mk.space.Name), user.Name) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateNotAlone, mk.space.Title, user.Name)
	}
	yes, err := sps.folderMoveYes(user, mk.from, mk.to, mk.plain)
	if err != nil {
		return err
	}
	if len(mk.paths) > 0 {
		// The steps under Move folder…, which itself refuses a space's own folder.
		paths, err := sps.CheckFolderPages(user, mk.from, mk.to, yes)
		if err != nil {
			return err
		}
		_, _, _, err = sps.MoveFolderPages(ph, user, mk.from, mk.to, "", yes, paths)
		if _, linksOnly := err.(*pages.LinksLeft); err != nil && !linksOnly && !pagefiles.WrittenAnyway(err) {
			return err
		}
	}
	var noFile error // there already for Make private again (mk.there)
	if !mk.there {
		// Its lock inside the space's, then its TakeSpacesNow without the task lock (R5).
		noFile = sps.setPrivateTitle(user.Name, mk.space.Name, mk.space.Title, func(f *settingsfile.File) bool { return strings.TrimSpace(f.Text()) == "" })
	}
	stop := noFile
	if noFile == nil {
		user.Under = sps.LatestSettings() // its private space among user's owners (R3)
		stop = sps.movePrivateLists(ph, user, mk)
	}
	return sps.endMadePrivate(ph, user, mk, path, stop, noFile != nil)
}

// makePrivateTasks: what the task folder of the space sp holds, for Make
// private to carry into user's private space of its name, as
// carriedTasksLocked reads it, under the task lock. That private space's
// task folder is read strictly too (OwnerHolds), what can't be read
// refusing it, naming it. Where its file isn't there (not there), it must
// hold nothing: a removed private space's lists and tasks stay there,
// which a list's move would fail on or merge with after the pages moved.
// Where it is (there: Make private again), its lists are its own, those
// moved already too, and a list of a name sp has too refuses it: a list's
// move never merges two.
func (sps *Spaces) makePrivateTasks(user access.Asker, sp people.Space, there bool) (carriedTasks, error) {
	to := taskmodel.PrivateSpaceOwner(user.Name, sp.Name)
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	held, err := sps.OwnerHolds(to)
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, string(unread))
	case err != nil:
		return carriedTasks{}, err
	case !there && held.Any():
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateListsKept, sp.Name, sp.Name)
	}
	reg, err := sps.TaskFiles.ReadListsStrict(to) // read by OwnerHolds already: names a folder from a list
	if err != nil {
		return carriedTasks{}, err
	}
	refuse := func(l string, named bool) error {
		title := sps.PrivateSpaceTitle(user, sp.Name)
		switch {
		case !named:
			return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateListFolder, sp.Title, l)
		case slices.Contains(held.Lists, l) && reg.Find(l) == nil:
			return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateListFolderThere, title, l)
		case slices.Contains(held.Lists, l):
			return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateListOnBoth, title, commitwords.ListMark+l)
		}
		return nil
	}
	return sps.carriedTasksLocked(user, taskmodel.SpaceOwner(sp.Name), to, sp.Title, refuse)
}

// movePrivateLists: each of mk's lists moved from the made space into
// user's private space of its name (carryLists), user asked under the
// settings with the private space in (R3, set by the caller): no one is
// assigned to their tasks or follows them there (moveListTasks), and a
// list of a private space has no owners.
func (sps *Spaces) movePrivateLists(ph shared.PagesHeld, user access.Asker, mk makePrivate) error {
	return sps.carryLists(ph, user, taskmodel.SpaceOwner(mk.space.Name), taskmodel.PrivateSpaceOwner(user.Name, mk.space.Name), mk.tasks)
}

// endMadePrivate: mk's made space ended as one with nothing in it
// (endEmptyMadePrivate), under its file's lock (path) held by the caller,
// once its task folder holds nothing, read strictly under the task lock
// (OwnerHolds). A list or task left, or one that can't be read, keeps it,
// said with the lists left and with why the lists' moves stopped (stop)
// where that is a refusal; every stop is in the log too. noFile: the
// private space's file wasn't written (stop says why).
func (sps *Spaces) endMadePrivate(ph shared.PagesHeld, user access.Asker, mk makePrivate, path string, stop error, noFile bool) error {
	if stop != nil {
		oplog.Logf("Make private of %s stopped after its pages moved: %v", mk.space.Title, stop)
	}
	sps.TaskFiles.Lock()
	held, err := sps.OwnerHolds(taskmodel.SpaceOwner(mk.space.Name))
	sps.TaskFiles.Unlock()
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateTasksUnreadable, mk.to, string(unread), mk.space.Title)
	case err != nil:
		return err
	case held.Any():
		return madePrivateLeft(mk, held, stop)
	}
	left, err := sps.endEmptyMadePrivate(ph, user, mk, path, stop)
	re, refused := refusal.RefusalOf(err)
	switch {
	case left != nil:
		return left
	case refused && !pagefiles.WrittenAnyway(err):
		// The pages moved: said with that, and as a conflict, a Not Found too.
		said := msgMakePrivateEmptyNotEnded.With(mk.to, mk.space.Title)
		if noFile {
			said = msgMakePrivateNotEnded.With(mk.to)
		}
		return refusal.RefuseSaid(refusal.RefusedConflict, msgStoppedWhy.With(said, re.Text()))
	case err != nil && !pagefiles.WrittenAnyway(err) && noFile:
		return pagefiles.WriteFailed(msgMakePrivateNotEnded.With(mk.to).String(), err)
	case err != nil && !pagefiles.WrittenAnyway(err):
		return pagefiles.WriteFailed(msgMakePrivateEmptyNotEnded.With(mk.to, mk.space.Title).String(), err)
	case noFile:
		return pagefiles.WriteFailed(msgMakePrivateNoFile.With(mk.to, mk.space.Name).String(), stop)
	}
	return stop // what didn't commit after the last list moved
}

// endEmptyMadePrivate: mk's made space, found empty of tasks (endMadePrivate),
// ended (endSpace) once its checks pass (planSpaceEnd): what no page took
// along is deleted with it, its uploads too (kept in git), which nothing
// restores, its _tasks/ kept; its name stays taken, its file saying
// ended = private, so it is never restored (EndedPrivate). left: nothing
// is written or deleted, since the end's own count finds a list or task
// after all (one written in since the task lock was let go), which it
// would close for good (madePrivateLeft), or its folder holds a file, an
// upload too, that the wiki's history doesn't keep as it is (makePrivateUnkept); err:
// the end's refusal or failure. The checks and that count come before
// the sweep: a refusal deletes nothing.
func (sps *Spaces) endEmptyMadePrivate(ph shared.PagesHeld, user access.Asker, mk makePrivate, path string, stop error) (left, err error) {
	_, _, others := sps.FolderHolds(mk.from)
	if unkept := sps.makePrivateUnkept(user, mk, others, true); unkept != nil {
		return unkeptStopped(unkept, stop), nil
	}
	end, err := sps.planSpaceEnd(user, mk.space.Name, SpacePagesDelete, "", "")
	if err != nil {
		return nil, err
	}
	if end.held.Any() {
		return madePrivateLeft(mk, end.held, stop), nil
	}
	swept, err := sps.deletePlaceFolder(ph, user, mk.from, end.paths, commitwords.SpacePagesDeleted.Say(sps.spaceSaid(mk.space.Name)), false)
	if err != nil {
		return nil, err
	}
	end.pages = "" // deleted above
	_, err = sps.endSpace(ph, user, end, func(edit people.SpaceEdit) error {
		return sps.EditHeldSpaceFile(path, user.Name, mk.space.Name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
			edit(f, was, line)
			f.Set("", "ended", people.EndedPrivate) // never restored: its past stays user's (EndedPrivate)
		})
	})
	return nil, pages.ErrOrElse(err, swept)
}

// unkeptStopped: the refusal unkept of ending mk's made space after its
// pages moved (makePrivateUnkept), with why the lists' moves stopped
// (stop) as the other answers then say it: a refusal's words with it,
// else what failed (a list's move not committed, the private space's
// file not written) after it.
func unkeptStopped(unkept, stop error) error {
	re, _ := refusal.RefusalOf(unkept)
	if why, ok := refusal.RefusalOf(stop); ok {
		return refusal.RefuseSaid(refusal.RefusedConflict, msgStoppedWhy.With(re.Said, why.Text()))
	}
	if stop != nil {
		return pagefiles.WriteFailed(re.Text(), stop)
	}
	return unkept
}

// madePrivateLeft: the refusal of ending mk's made space while its task
// folder holds lists or tasks (held), naming the lists (else counting the
// tasks), with why the lists' moves stopped (stop) where that is a refusal.
func madePrivateLeft(mk makePrivate, held access.OwnerHeld, stop error) error {
	what := history.Counted(held.Tasks, "task", "tasks")
	if len(held.Lists) > 0 {
		what = hashNames(slices.Sorted(slices.Values(held.Lists))).String()
	}
	left := msgMakePrivateListsLeft.With(mk.to, mk.space.Title, what)
	if re, ok := refusal.RefusalOf(stop); ok {
		left = msgStoppedWhy.With(left, re.Text())
	}
	return refusal.RefuseSaid(refusal.RefusedConflict, left)
}

// hashNames: list names in a row, each with its mark ("#a, #b"), as
// questions and stops name the lists a space holds or carries.
func hashNames(names []string) tasksyntax.NameList {
	var refs []string
	for _, n := range names {
		refs = append(refs, commitwords.ListMark+n)
	}
	return tasksyntax.NameList(strings.Join(refs, ", "))
}
