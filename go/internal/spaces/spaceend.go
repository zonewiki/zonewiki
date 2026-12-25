// Closing a space and reopening it, a made one or a private one
// (docs/spec/spaces.md, A space closed): EndSpaceOp and RestoreSpaceOp,
// each planned and asked first. Close writes ended = yes into the space's
// file and touches nothing else, Reopen takes it out again. Which space,
// and what differs by its kind, is a closing's (spaceclosing.go). What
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
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasksyntax"
)

// spaceEnd: a Close of a space, checked (planClose).
type spaceEnd struct {
	closing
	space people.Space
	// held: what its task folder holds, which nobody sees while it is
	// closed; named to who is in it, counted to an admin who isn't
	// (namesLists).
	held       access.OwnerHeld
	namesLists bool
}

// EndSpaceOp closes the space file names (closingOf: a made one, garden,
// or a private one, ~alice/journal) for user, who manages it, a private
// one for its user alone (Close…; not the main space): its file is kept
// with ended = yes and nothing else is touched, its pages, files, history,
// lists, tasks, watches, title and member list staying as they are. Nobody
// opens it from then on, its members neither (MembershipIn), nor a private
// one's user (PrivateSpace); its name stays taken, and RestoreSpaceOp
// brings it back as it lay. A made one's name leaves every connection's
// limit first, which a reopening doesn't undo: a connection given only this
// space then reaches no space, never all. Refused while a change that
// touches it is left unfinished (unfinishedRefused), and where what its
// task folder holds can't be told (spaceTasks). Asked first (AskError)
// unless confirmed is the yes to that question (endAsked). The space's file
// is locked from the plan, whose lists and tasks are counted under the task
// lock, to ended written, so the yes is checked against what closes as
// counted; the task lock isn't held on to ended (spaceTasks).
func (sps *Spaces) EndSpaceOp(ph shared.PagesHeld, user access.Asker, file, confirmed string) error {
	if err := sps.CheckHeld(ph, "EndSpaceOp"); err != nil {
		return err
	}
	c, ok := sps.closingOf(file)
	if !ok {
		return refusal.ErrNotFound
	}
	if _, err := sps.spaceToClose(user, c); err != nil {
		return err // no lock taken for a space that isn't there to manage
	}
	return sps.changeClosing(user, c, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if c.user == "" {
			if err := sps.spaceToEdit(user, was); err != nil {
				return err
			}
		}
		end, err := sps.planClose(user, c)
		if err == nil {
			err = sps.unfinishedRefused(c, end.space.Title)
		}
		if err != nil {
			return err
		}
		if asked := sps.endAsked(end); confirmed != asked.Digest() {
			return asked
		}
		// Its name leaves the limits first, so a stop between leaves a
		// connection reaching less, never more. No limit names a private one.
		if c.user == "" {
			if err := sps.RegroupGrants([]string{c.name}, ""); err != nil {
				return pagefiles.WriteFailed("The space isn't closed: the connections given only some spaces can't be changed", err)
			}
		}
		f.Set("", "ended", "yes")
		line.Ended = true
		return nil
	})
}

// endAsked: Close's question (endAsk) with what its yes is to besides its
// words: the space's file and who loses sight of it, by name, so a yes is
// none to another space of the same title and holds no longer once its
// people are other.
func (sps *Spaces) endAsked(end spaceEnd) *shared.AskError {
	return &shared.AskError{Said: sps.endAsk(end), Facts: fmt.Sprintf("end %q\nseers %q\n", end.file(), sps.PlaceSeers(sps.closingPlace(end.closing)))}
}

// planClose: the Close of the space c as user asked for it, checked
// (spaceToClose), nothing no store keeps lying at its folder
// (PlaceLeftRefused, said without its words, which are a deletion's), whose
// lists the question would leave out; and what its task folder holds, which
// is known or refuses (spaceTasks), named to user where they are in it.
func (sps *Spaces) planClose(user access.Asker, c closing) (spaceEnd, error) {
	sp, err := sps.spaceToClose(user, c)
	if err != nil {
		return spaceEnd{}, err
	}
	from, ok := sps.closingPlace(c).Folder()
	if !ok { // no folder of the space's: never the wiki's top read as one
		return spaceEnd{}, refusal.Refuse(msgSpaceNoFolder, c.name)
	}
	if sps.PlaceLeftRefused(from) != nil {
		return spaceEnd{}, refusal.Refuse(msgSpaceCloseUnread, from)
	}
	end := spaceEnd{closing: c, space: sp, namesLists: sps.Sees(sps.closingPlace(c), user)}
	if end.held, err = sps.spaceTasks(c, sp.Title, end.namesLists); err != nil {
		return spaceEnd{}, err
	}
	return end, nil
}

// unfinishedRefused: the refusal of closing, reopening or deleting the space c,
// called title, while a sequence left open (OpenSequences) names it: its
// deletion for good, at any stage, which is certain and said so, as its
// first answer was (msgSpaceDeleteWaits); a change across spaces of any
// kind with a part in its store. Only what the next start goes on with is said so:
// one with a part left or in a state no start knows (Stuck) waits for an
// admin; one that can't be read, an older version's move of a space too,
// may name any space, so it refuses as every write is refused then
// (pagefiles.SequenceUnread). Asked under the file's lock, which no
// deletion writes its intent beside (LockSpaceFile), or a deletion's own.
func (sps *Spaces) unfinishedRefused(c closing, title string) error {
	open, err := sps.OpenSequences()
	if err != nil {
		oplog.Logf("whether a change of the space %s is left unfinished can't be told: %v", c.file(), err)
		return pagefiles.SequenceUnread(storage.ErrSequenceUnread)
	}
	key := c.key()
	if erasing(open, key) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceDeleteWaits, title)
	}
	unread := false
	open = slices.DeleteFunc(open, func(o store.OpenSequence) bool {
		if o.Unreadable {
			unread = true
			oplog.Logf("the open sequence %s can't be read, so whether it is of the space %s can't be told", o.ID, c.file())
		}
		return !slices.ContainsFunc(o.Parts, func(p store.OpenPart) bool { return p.Store == key })
	})
	switch {
	case slices.ContainsFunc(open, store.OpenSequence.Stuck):
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceMoveLeft, title)
	case unread:
		return pagefiles.SequenceUnread(storage.ErrSequenceUnread)
	case len(open) > 0:
		return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceUnfinished, title)
	}
	return nil
}

// erasing: among the open sequences open is the deletion for good of the
// space at key.
func erasing(open []store.OpenSequence, key string) bool {
	return slices.ContainsFunc(open, func(o store.OpenSequence) bool { return o.Erase == key })
}

// spaceTasks: what the task folder of the space c, called title, holds
// (OwnerHolds), its lists and its tasks in no list, which nobody sees while
// it is closed and Reopen shows again, read strictly under the task lock: a
// task file that can't be read refuses, naming the file to who names the
// space's lists (sees: in it), to anyone else (an admin outside it) only
// its task folder. The lock is let go after the count, so a task or list
// written before ended closes with the space uncounted, and Reopen's
// question counts it (EndSpaceOp).
func (sps *Spaces) spaceTasks(c closing, title string, sees bool) (access.OwnerHeld, error) {
	owner := c.owner()
	sps.TaskFiles.Lock()
	held, err := sps.OwnerHolds(owner)
	sps.TaskFiles.Unlock()
	var unread access.UnreadableTasks
	folder := path.Join(filepath.ToSlash(sps.TaskFiles.Folder(owner)), taskfiles.DirName) + "/"
	switch {
	case errors.As(err, &unread) && !sees && strings.HasPrefix(string(unread), folder):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, folder)
	case errors.As(err, &unread):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, string(unread))
	case err != nil:
		return held, err
	}
	return held, nil
}

// endAsk: what Close asks first: that everything is kept and nobody opens
// it, who loses sight of a made one, Archive… as the way to keep it readable
// (not of one archived already), what an admin sees of a private one, and
// its lists, which nobody sees until then.
func (sps *Spaces) endAsk(end spaceEnd) said {
	who := peopleSaid(sps.PlaceSeers(sps.closingPlace(end.closing)))
	ask := msgSpaceEndAsk.With(end.space.Title, who)
	switch {
	case end.user != "":
		ask = msgPrivateSpaceEndAsk.With(end.space.Title)
	case end.space.Archived:
		ask = msgSpaceEndArchivedAsk.With(end.space.Title, who)
	}
	if end.held.Any() {
		ask = msgSpaceEndLists.With(ask, listsSaid(end.held, end.namesLists))
	}
	return ask
}

// listsSaid: the task lists held, named (names) or counted, and the
// tasks in no list counted, with their open tasks counted, as Close's and
// Reopen's questions say them.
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

// RestoreSpaceOp reopens the closed space file names (closingOf) for user,
// who may (reopens): ended goes from its file, which takes it up at once,
// and everything is there again as it lay, a made one's members in it as
// its list stands, a private one its user's alone, whoever reopens it. It
// shows the space to people again, so it is asked first (AskError);
// confirmed is the yes to that question (its Digest), checked under the
// file's lock. One whose file is gone or emptied meanwhile isn't there to
// reopen. To anyone else there is no such space, a member of it too;
// only one closed for good says so, or that its deletion waits, to its
// owner and to an admin whose connection reaches it (toldForGood). What an admin reopens for another
// user is in the server's log, by its name and owner alone. Under the page
// lock, as it takes the task lock (spaceTasks) under the settings lock
// (spaceerase.go says why).
func (sps *Spaces) RestoreSpaceOp(ph shared.PagesHeld, user access.Asker, file, confirmed string) error {
	if err := sps.CheckHeld(ph, "RestoreSpaceOp"); err != nil {
		return err
	}
	c, ok := sps.closingOf(file)
	if !ok {
		return refusal.ErrNotFound
	}
	if !sps.reopens(user, c) {
		if sp, there := sps.spaceOf(c.name); c.user == "" && there && sps.Settings().Users[user.Name] != nil && sps.toldForGood(user, sp) {
			if open, err := sps.OpenSequences(); err == nil && erasing(open, c.key()) {
				return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceDeleteWaits, sp.Title)
			}
			return closedForGoodRefused(sp)
		}
		return refusal.ErrNotFound
	}
	reopened := false
	err := sps.changeClosing(user, c, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if err := sps.restoreRefused(user, c, f, was, confirmed); err != nil || !was.Ended {
			return err
		}
		f.Unset("", "ended")
		line.Restored, reopened = true, true
		return nil
	})
	if err == nil && reopened && c.theirs(user) {
		oplog.Logf("%s reopened the private space %s of %s", user.Name, c.name, c.user)
	}
	return err
}

// restoreRefused: why reopening the space c as its file f has it (was), said
// yes to with confirmed, is refused (one deleted or closed for good
// meanwhile, or whose file is gone or empty by now, user no longer one who reopens it, a change of it left
// unfinished) or asked first (restoreAsk);
// nil where it goes ahead, or where it isn't closed (reopened meanwhile:
// nothing to do).
func (sps *Spaces) restoreRefused(user access.Asker, c closing, f *settingsfile.File, was people.Space, confirmed string) error {
	switch {
	case was.Erased, strings.TrimSpace(f.Text()) == "":
		return refusal.ErrNotFound
	case was.EndedPrivate:
		return closedForGoodRefused(was)
	case !was.Ended:
		return nil
	case !sps.reopens(user, c), !sps.endedTheirs(user, c, was): // a right lost while the locks were waited for
		return refusal.ErrNotFound
	}
	if err := sps.unfinishedRefused(c, c.called(user, was)); err != nil {
		return err
	}
	ask, err := sps.restoreAsk(user, c, was)
	switch {
	case err != nil:
		return err
	case confirmed != ask.Digest():
		return ask
	}
	return nil
}

// endedTheirs: user has a right to the closed space c by its file as read
// too (was), which may hold a change of its list not in effect yet: an owner
// there, or an admin; a private one is asked of no list.
func (sps *Spaces) endedTheirs(user access.Asker, c closing, was people.Space) bool {
	return c.user != "" || sps.AdminAt(user, sps.closingPlace(c)) || sps.inAsRead(user, was).Owns()
}

// restoreAsk: what reopening the closed space c, sp as its file says it,
// asks first, of user: whom it shows the space to again (its list's people,
// more than eight by their number; a private one's user alone), archived
// where it was, and its lists coming back (spaceTasks: one that can't be
// read refuses, naming it), named to an owner, counted to an admin who is
// none. A made one that holds no page may have been ended by a version that
// deleted them, so its question says where they are; where its pages can't
// all be listed (folderListed, or PlaceLeftRefused: no store keeps its
// folder) it says that instead. Another user's private space is asked by
// its name and theirs alone, and nothing in it is looked at. The space's
// file, its list and the people it takes in, by name, are its facts: its
// Digest is the yes to it, so a yes is none to another space of the same
// title and holds no longer once the list, its people or its lists are
// other.
func (sps *Spaces) restoreAsk(user access.Asker, c closing, sp people.Space) (*shared.AskError, error) {
	facts := fmt.Sprintf("restore %q\n", c.file())
	if c.theirs(user) {
		return &shared.AskError{Said: msgPrivateSpaceRestoreForAsk.With(c.name, c.user, c.user), Facts: facts}, nil
	}
	ask, in, names := msgPrivateSpaceRestoreAsk.With(sp.Title), []string{c.user}, true
	if c.user == "" {
		in = sps.ListPeople(sp.Name, sp.Entries).In()
		who := peopleSaid(in)
		if ask = msgSpaceRestoreAsk.With(sp.Title, who); sp.Archived {
			ask = msgSpaceRestoreArchivedAsk.With(sp.Title, who)
		}
		names = sps.RestoredBy(sps.closingPlace(c), user)
	}
	folder, ok := sps.closingPlace(c).Folder()
	if !ok { // no folder of the space's: nothing of the wiki's top said as its
		return nil, refusal.Refuse(msgSpaceNoFolder, sp.Name)
	}
	held, err := sps.spaceTasks(c, sp.Title, names)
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
	case pages == 0 && c.user == "": // no version deleted a private one's on closing it
		ask = msgSpaceRestoreNoPages.With(ask)
	}
	return &shared.AskError{Said: ask, Facts: facts + fmt.Sprintf("entries %q\nseers %q\n", SpaceEntriesText(sp.Entries), in)}, nil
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
