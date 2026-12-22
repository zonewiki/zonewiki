// Closing a shared space and reopening it (docs/spec/spaces.md, A space
// closed): EndSpaceOp and RestoreSpaceOp, each planned and asked first.
// Close writes ended = yes into the space's file and touches nothing else,
// Reopen takes it out again. What
// holds for every space operation is said in spaceops.go.

package spaces

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	pagespkg "zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// spaceEnd: a Close of a space, checked (planClose).
type spaceEnd struct {
	name, from string
	space      people.Space
	place      place.Place
	// held: what its task folder holds, which nobody sees while it is
	// closed; named to who is in it, counted to an admin who isn't
	// (namesLists).
	held       access.OwnerHeld
	namesLists bool
}

// EndSpaceOp closes the space name for user, who manages it (Close…; not
// the main space): its file is kept with ended = yes and nothing else is
// touched, its pages, files, history, lists, tasks, watches, title and
// member list staying as they are. Nobody opens it from then on, its
// members neither (MembershipIn), its name stays taken, and RestoreSpaceOp
// brings it back as it lay. Its name leaves every connection's limit first,
// which a reopening doesn't undo: a connection given only this space then
// reaches no space, never all. Refused while a move into or out of it is
// left unfinished (unfinishedRefused), and where what its task folder holds
// can't be told (spaceTasks). Asked first (AskError) unless confirmed is
// the yes to that question (endAsked). The space's file is locked from the
// plan, whose lists and tasks are counted under the task lock, to ended
// written, so the yes is checked against what closes as counted; the task
// lock isn't held on to ended (spaceTasks).
func (sps *Spaces) EndSpaceOp(ph shared.PagesHeld, user access.Asker, name, confirmed string) error {
	if err := sps.CheckHeld(ph, "EndSpaceOp"); err != nil {
		return err
	}
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err // no lock taken for a space that isn't there to manage
	}
	path, unlock, err := sps.LockSpaceFile(name)
	if err != nil {
		return err
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	defer unlock()
	end, err := sps.planClose(user, name)
	if err == nil {
		err = sps.unfinishedRefused(end.space)
	}
	if err != nil {
		return err
	}
	if asked := sps.endAsked(end); confirmed != asked.Digest() {
		return asked
	}
	// Its name leaves the limits first, so a stop between leaves a
	// connection reaching less, never more.
	if err := sps.RegroupGrants([]string{name}, ""); err != nil {
		return pagefiles.WriteFailed("The space isn't closed: the connections given only some spaces can't be changed", err)
	}
	return sps.EditHeldSpaceFile(path, user.Name, name, func(f *settingsfile.File, _ people.Space, line *people.SpaceLogLine) {
		f.Set("", "ended", "yes")
		line.Ended = true
	})
}

// endAsked: Close's question (endAsk) with what its yes is to besides its
// words: the space's name and who loses sight of it, by name, so a yes is
// none to another space of the same title and holds no longer once its
// people are other.
func (sps *Spaces) endAsked(end spaceEnd) *shared.AskError {
	return &shared.AskError{Said: sps.endAsk(end), Facts: fmt.Sprintf("end %q\nseers %q\n", end.name, sps.PlaceSeers(end.place))}
}

// planClose: the Close of the space name as user asked for it, checked
// (endOf), nothing no store keeps lying at its folder (PlaceLeftRefused,
// said without its words, which are a deletion's), whose lists the
// question would leave out; and what its task folder holds (endHolding).
func (sps *Spaces) planClose(user access.Asker, name string) (spaceEnd, error) {
	end, err := sps.endOf(user, name)
	if err != nil {
		return spaceEnd{}, err
	}
	if sps.PlaceLeftRefused(end.from) != nil {
		return spaceEnd{}, refusal.Refuse(msgSpaceCloseUnread, end.from)
	}
	return sps.endHolding(user, end)
}

// endOf: the end of the space name, which user manages and which is no
// main space, with its folder.
func (sps *Spaces) endOf(user access.Asker, name string) (spaceEnd, error) {
	sp, p, err := sps.spaceToManage(user, name)
	if err != nil {
		return spaceEnd{}, err
	}
	if name == place.MainSpaceFile {
		return spaceEnd{}, refusal.Refuse(msgSpaceMainEnds)
	}
	from, ok := sps.Layout().Folder(p)
	if !ok { // no folder of the space's: never the wiki's top read as one
		return spaceEnd{}, refusal.Refuse(msgSpaceNoFolder, name)
	}
	return spaceEnd{name: name, from: from, space: sp, place: p}, nil
}

// endHolding: end with what its space's task folder holds, which is known
// or refuses (spaceTasks), named to user where they are in it.
func (sps *Spaces) endHolding(user access.Asker, end spaceEnd) (_ spaceEnd, err error) {
	end.namesLists = sps.Sees(end.place, user)
	if end.held, err = sps.spaceTasks(end.space, end.namesLists); err != nil {
		return spaceEnd{}, err
	}
	return end, nil
}

// unfinishedRefused: the refusal of closing or reopening the space sp
// while a sequence left open (OpenSequences) names it: a space's
// move before its stage "renamed", which may still write the space's
// file; its deletion for good, at any stage; a move of pages with a part in
// its store. From "renamed" on a move writes no space's file any more, and
// one may stay open for every later start (finishSpaceMove: links left), so
// it holds nothing back here. A sequence that can't be read may name any
// space, so it refuses too. One with a part left (Left), which no start
// lands, is said to wait for an admin, not for the next start. Asked under
// the file's lock, which no move writes its intent beside (LockSpaceFile).
func (sps *Spaces) unfinishedRefused(sp people.Space) error {
	open, err := sps.OpenSequences()
	if err != nil {
		oplog.Logf("whether a move of the space %s is left unfinished can't be told: %v", sp.Name, err)
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceUnfinished, sp.Title)
	}
	names := func(o store.OpenSequence) bool {
		early := o.Stage == store.SpaceStageStart || o.Stage == store.SpaceStageFiles
		return o.Unreadable || o.Erase == sp.Name || early && slices.Contains(o.Rename, sp.Name) ||
			slices.ContainsFunc(o.Parts, func(p store.OpenPart) bool { return p.Store == sp.Name })
	}
	switch open = slices.DeleteFunc(open, func(o store.OpenSequence) bool { return !names(o) }); {
	case slices.ContainsFunc(open, store.OpenSequence.Left):
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceMoveLeft, sp.Title)
	case len(open) > 0:
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceUnfinished, sp.Title)
	}
	return nil
}

// spaceTasks: what the task folder of the space sp holds (OwnerHolds),
// its lists and its tasks in no list, which nobody sees while it is closed
// and Reopen shows again, read strictly under the task lock: a task
// file that can't be read refuses, naming the file to who names the
// space's lists (sees: in it), to anyone else (an admin outside it) only
// its task folder. The lock is let go after the count, so a task or list
// written before ended closes with the space uncounted, and Reopen's
// question counts it (EndSpaceOp).
func (sps *Spaces) spaceTasks(sp people.Space, sees bool) (access.OwnerHeld, error) {
	owner := taskmodel.SpaceOwner(sp.Name)
	sps.TaskFiles.Lock()
	held, err := sps.OwnerHolds(owner)
	sps.TaskFiles.Unlock()
	var unread access.UnreadableTasks
	folder := path.Join(filepath.ToSlash(sps.TaskFiles.Folder(owner)), taskfiles.DirName) + "/"
	switch {
	case errors.As(err, &unread) && !sees && strings.HasPrefix(string(unread), folder):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, folder)
	case errors.As(err, &unread):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, string(unread))
	case err != nil:
		return held, err
	}
	return held, nil
}

// endAsk: what Close asks first: that everything is kept and nobody opens
// it, who loses sight of it, Archive… as the way to keep it readable (not of
// one archived already), and its lists, which nobody sees until then.
func (sps *Spaces) endAsk(end spaceEnd) said {
	who := peopleSaid(sps.PlaceSeers(end.place))
	ask := msgSpaceEndAsk.With(end.space.Title, who)
	if end.space.Archived {
		ask = msgSpaceEndArchivedAsk.With(end.space.Title, who)
	}
	if end.held.Any() {
		ask = msgSpaceEndLists.With(ask, listsSaid(end.held, end.namesLists))
	}
	return ask
}

// listsSaid: the task lists held, named (names) or counted, and the
// tasks in no list counted, with their open tasks counted, as Close's,
// Reopen's and a private space's Remove's questions say them.
func listsSaid(held access.OwnerHeld, names bool) said {
	open := history.Counted(held.Open, "open task", "open tasks")
	loose := msgTasksInNoList.With(history.Counted(held.Loose, "task", "tasks"))
	switch {
	case len(held.Lists) == 0:
		return msgTasksInNoListOpen.With(loose, open)
	case held.Loose > 0 && !names:
		return msgTaskListsAndLooseCounted.With(history.Counted(len(held.Lists), "task list", "task lists"), loose, open)
	case held.Loose > 0:
		return msgTaskListsAndLooseNamed.With(hashNames(held.Lists), loose, open)
	case !names:
		return msgTaskListsCounted.With(history.Counted(len(held.Lists), "task list", "task lists"), open)
	}
	return msgTaskListsNamed.With(hashNames(held.Lists), open)
}

// RestoresSpace: user reopens the closed space name: an owner of it as
// its list stands (RestoredBy: a group's people as they are now), or an
// admin, who manages every space without being in it; never who changes
// nothing (a viewer who owns it, a connection that only reads), and no one
// a space closed for good (EndedPrivate).
func (sps *Spaces) RestoresSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	return ok && there && sp.Ended && !sp.EndedPrivate && sps.MayRestore(user, p)
}

// toldForGood: the space sp is closed for good (EndedPrivate) and user is
// told so (ClosedTo: its owner, an admin whose connection reaches it).
func (sps *Spaces) toldForGood(user access.Asker, sp people.Space) bool {
	return sp.EndedPrivate && sps.UnderBoth(user, func(u access.Asker) bool { return sps.ClosedTo(access.SpacePlace(sp.Name), u) })
}

// closedForGoodRefused: the refusal of reopening or changing the space sp
// where it is closed for good (EndedPrivate), nil where it isn't.
func closedForGoodRefused(sp people.Space) error {
	if !sp.EndedPrivate {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedPrivate, sp.Title)
}

// RestoreSpaceOp reopens the closed space name for user, who may
// (RestoresSpace): ended goes from its file, which takes it up at once, and
// everything is there again as it lay, its members in it as its list
// stands. It shows the space to people again, so it is asked first
// (AskError); confirmed is the yes to that question (its Digest), checked
// under the file's lock. To anyone else there is no such space, a member of
// it too; only one closed for good says so, to its owner and to an admin
// whose connection reaches it (toldForGood).
func (sps *Spaces) RestoreSpaceOp(user access.Asker, name, confirmed string) error {
	if !sps.RestoresSpace(user, name) {
		if sp, there := sps.spaceOf(name); there && sps.Settings().Users[user.Name] != nil && sps.toldForGood(user, sp) {
			return closedForGoodRefused(sp)
		}
		return refusal.ErrNotFound
	}
	var refused error
	err := sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if refused = sps.restoreRefused(user, was, confirmed); refused == nil && was.Ended {
			f.Unset("", "ended")
			line.Restored = true
		}
	})
	return pagespkg.ErrOrElse(refused, err)
}

// restoreRefused: why reopening the space as its file has it (was), said
// yes to with confirmed, is refused (one deleted or closed for good
// meanwhile, a move left unfinished) or asked first (restoreAsk); nil where
// it goes ahead, or where it isn't closed (reopened meanwhile: nothing to
// do).
func (sps *Spaces) restoreRefused(user access.Asker, was people.Space, confirmed string) error {
	switch {
	case was.Erased:
		return refusal.ErrNotFound
	case was.EndedPrivate:
		return closedForGoodRefused(was)
	case !was.Ended:
		return nil
	}
	if err := sps.unfinishedRefused(was); err != nil {
		return err
	}
	ask, err := sps.restoreAsk(user, was)
	switch {
	case err != nil:
		return err
	case confirmed != ask.Digest():
		return ask
	}
	return nil
}

// restoreAsk: what reopening the closed space sp asks first, of user: whom
// it shows the space to again (its list's people, more than eight by their
// number), archived where it was, and its lists coming back (spaceTasks:
// one that can't be read refuses, naming it), named to an owner, counted to
// an admin who is none. One that holds no page may have been ended by a
// version that deleted them, so its question says where they are; where
// its pages can't all be listed (folderListed, or PlaceLeftRefused: no
// store keeps its folder) it says that instead. The space's name, its list
// and the people it takes in, by name, are its facts: its Digest is the yes
// to it, so a yes is none to another space of the same title and holds no
// longer once the list, its people or its lists are other.
func (sps *Spaces) restoreAsk(user access.Asker, sp people.Space) (*shared.AskError, error) {
	in := sps.ListPeople(sp.Name, sp.Entries).In()
	who := peopleSaid(in)
	ask := msgSpaceRestoreAsk.With(sp.Title, who)
	if sp.Archived {
		ask = msgSpaceRestoreArchivedAsk.With(sp.Title, who)
	}
	p, _ := managedPlace(sp.Name)
	folder, ok := sps.Layout().Folder(p)
	if !ok { // no folder of the space's: nothing of the wiki's top said as its
		return nil, refusal.Refuse(msgSpaceNoFolder, sp.Name)
	}
	names := sps.RestoredBy(p, user)
	held, err := sps.spaceTasks(sp, names)
	if err != nil {
		return nil, err
	}
	switch {
	case held.OneLoose():
		ask = msgSpaceRestoreTask.With(ask, listsSaid(held, names))
	case held.Any():
		ask = msgSpaceRestoreLists.With(ask, listsSaid(held, names))
	}
	pages := 0
	switch listed := sps.folderListed(folder, func(string) { pages++ }); {
	case !listed || sps.PlaceLeftRefused(folder) != nil:
		ask = msgSpaceRestoreUnlisted.With(ask)
	case pages == 0:
		ask = msgSpaceRestoreNoPages.With(ask)
	}
	return &shared.AskError{Said: ask, Facts: fmt.Sprintf("restore %q\nentries %q\nseers %q\n", sp.Name, SpaceEntriesText(sp.Entries), in)}, nil
}

// folderListed hands each page in folder and below to each, by the
// store's listing of folder, and says whether it was whole; one that
// isn't is logged with its entries, which the caller's
// refusal doesn't name.
func (sps *Spaces) folderListed(folder string, each func(slug string)) (whole bool) {
	err := sps.PageStore().Names(context.Background(), storage.Under(folder), func(slug string) bool {
		each(slug)
		return true
	})
	if err != nil {
		oplog.Logf("listing the pages of %s/: %v", folder, err)
	}
	return err == nil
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
