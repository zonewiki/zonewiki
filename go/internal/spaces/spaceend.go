// Closing a shared space and reopening it (docs/spec/spaces.md, A space
// closed): EndSpaceOp and RestoreSpaceOp, each planned and asked first.
// Close writes ended = yes into the space's file and touches nothing else,
// Reopen takes it out again. Also what Make private asks and does of the
// made space it leaves empty (planSpaceEnd, endSpace). Moved out of
// spaceops.go, whose comment says what holds for every space operation.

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
)

// spaceEnd: an end of a space, checked: a Close (planClose) or the end of
// the half Make private leaves (planSpaceEnd).
type spaceEnd struct {
	name, from string
	space      people.Space
	place      place.Place
	// paths: the files of its pages, for Make private's half alone, which
	// deletes them.
	paths []string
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
	return sps.endSpace(name, func(edit people.SpaceEdit) error { return sps.EditHeldSpaceFile(path, user.Name, name, edit) })
}

// endSpace ends the space name: its name out of every connection's limit,
// then ended written to its file by markEnded (from edit). In that order,
// so a stop between leaves a connection reaching less, never more.
func (sps *Spaces) endSpace(name string, markEnded func(edit people.SpaceEdit) error) error {
	if err := sps.RegroupGrants([]string{name}, ""); err != nil {
		return pagefiles.WriteFailed("The space isn't closed: the connections given only some spaces can't be changed", err)
	}
	return markEnded(func(f *settingsfile.File, _ people.Space, line *people.SpaceLogLine) {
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

// planSpaceEnd: the end of the half Make private leaves, checked as a
// Close is (planClose), but refused in a deletion's words, as its pages
// are deleted with it: all listed (folderListed), else none is, as the
// delete would go past the rest, an edit not yet committed among them; and
// nothing else is in the folder that the history doesn't keep
// (endUnkeptRefused), which would be lost with it.
func (sps *Spaces) planSpaceEnd(user access.Asker, name string) (spaceEnd, error) {
	end, err := sps.endOf(user, name)
	if err == nil {
		err = sps.PlaceLeftRefused(end.from)
	}
	if err != nil {
		return spaceEnd{}, err
	}
	if end, err = sps.endHolding(user, end); err != nil {
		return spaceEnd{}, err
	}
	paths, holds, others := sps.FolderHolds(end.from)
	if !holds {
		return end, nil
	}
	if !sps.folderListed(end.from, func(string) {}) {
		return spaceEnd{}, refusal.Refuse(pagespkg.MsgFolderDeleteUnread, end.from)
	}
	end.paths = paths
	// Asked again though makePrivateUnkept just did: others is this newer
	// listing's, and the removal takes a file put there since as it lists
	// it, kept by the history or not.
	return end, sps.endUnkeptRefused(user, end.from, others)
}

// unfinishedRefused: the refusal of closing or reopening the space sp
// while a sequence left open (OpenSequences) names it: a Share… or Make
// private before its stage "renamed", which may still write the space's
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

// endUnkeptRefused: the refusal of Make private
// whose delete or move of its pages would lose what else its folder holds
// (others: FolderHolds), which their questions don't count, the folder
// being removed after them (RemovePlaceFolder): nil where git keeps each
// as it is (unkeptFiles). Asked before anything moves; the files go to
// the log only, and who is told to move them is user if an admin, else an
// admin (the words only: no one gets to do more).
func (sps *Spaces) endUnkeptRefused(user access.Asker, folder string, others []string) error {
	switch {
	case !sps.unkeptLogged(folder, sps.unkeptFiles(folder, others), true):
		return nil
	case sps.AdminWrites(user):
		return refusal.Refuse(msgSpaceEndUnkeptAdmin, folder)
	}
	return refusal.Refuse(msgSpaceEndUnkept, folder)
}

// makePrivateUnkept: endUnkeptRefused for Make private of mk, whose end
// deletes the space's uploads too (UploadFiles), unasked, so git must
// keep them as well; moved: its pages are in Private already (the end's
// recheck), said as a conflict that Make private again finishes, never
// that nothing was changed. The files are logged where mk.logs.
func (sps *Spaces) makePrivateUnkept(user access.Asker, mk makePrivate, others []string, moved bool) error {
	files := sps.unkeptFiles(mk.from, append(others, sps.UploadFiles(mk.from)...))
	admin := sps.AdminWrites(user)
	switch {
	case !sps.unkeptLogged(mk.from, files, mk.logs):
		return nil
	case !moved && admin:
		return refusal.Refuse(msgSpaceEndUnkeptAdmin, mk.from)
	case !moved:
		return refusal.Refuse(msgSpaceEndUnkept, mk.from)
	case admin:
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateUnkeptAdmin, mk.to, mk.from)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateUnkept, mk.to, mk.from)
}

// unkeptLogged: files of folder aren't kept by git (unkeptFiles), named
// in the log where logs (once a refusal).
func (sps *Spaces) unkeptLogged(folder string, files []string, logs bool) bool {
	if len(files) > 0 && logs {
		oplog.Logf("ending: %s/ holds what isn't its pages and the wiki's history doesn't keep as it is: %q", folder, files)
	}
	return len(files) > 0
}

// unkeptFiles: those of the files others (by paths in the wiki) of the
// folder that the store's history doesn't keep as they are
// (storage.Unkept: in its newest version, unchanged); all of them where
// it keeps none (Caps.History off) or can't say, why logged (never told:
// the answer names no path but the folder).
func (sps *Spaces) unkeptFiles(folder string, others []string) []string {
	if len(others) == 0 {
		return nil
	}
	if !sps.Cfg.Caps.History {
		return others
	}
	files, err := sps.unkeptIn(folder, others)
	if err != nil {
		oplog.Logf("ending: the history can't say which files of %s/ it keeps: %v", folder, err)
		return others
	}
	return files
}

// unkeptIn: unkeptFiles' question, asked of the store of each of others
// (storage.Unkept, its own files of the folder): one whose file is in no
// store doesn't keep it.
func (sps *Spaces) unkeptIn(folder string, others []string) ([]string, error) {
	groups, nowhere, err := sps.HistoryRels(others)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, g := range groups {
		unkept, err := storage.Unkept(context.Background(), g.History, storage.Under(folder), g.Rels)
		if err != nil {
			return nil, err
		}
		files = append(files, unkept...)
	}
	return append(files, nowhere...), nil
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

// spacePlain: MoveAskPlain of moved, a space's pages leaving its folder,
// for Share… and Make private. A page that can't be read, the one
// error of it that is no refusal, is logged and refused as a listing that
// isn't whole (folderMoves), without its name.
func (sps *Spaces) spacePlain(user access.Asker, moved map[string]string) (*shared.AskError, map[string][]string, error) {
	ask, plain, err := sps.MoveAskPlain(user, moved)
	if _, refused := refusal.RefusalOf(err); err == nil || refused {
		return ask, plain, err
	}
	var folder string
	for slug := range moved {
		folder = sps.Layout().LinkedFolder(sps.PlaceOf(slug)) // any: they are one space's
		break
	}
	oplog.Logf("reading the pages of %s/ to move them: %v", folder, err)
	return nil, nil, refusal.Refuse(pagespkg.MsgFolderMoveUnread, folder)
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
// a space Make private ended (EndedPrivate).
func (sps *Spaces) RestoresSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	return ok && there && sp.Ended && !sp.EndedPrivate && sps.MayRestore(user, p)
}

// madePrivateRefused: the refusal of reopening or changing the space sp
// where Make private ended it (EndedPrivate), nil where it didn't.
func madePrivateRefused(sp people.Space) error {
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
// it too; only one Make private ended says so, to its owner and to an admin
// whose connection reaches it (AdminAt).
func (sps *Spaces) RestoreSpaceOp(user access.Asker, name, confirmed string) error {
	if !sps.RestoresSpace(user, name) {
		p, _ := managedPlace(name)
		if sp, there := sps.spaceOf(name); there && sp.EndedPrivate && sps.Settings().Users[user.Name] != nil && (sps.Sees(p, user) || sps.AdminAt(user, p)) {
			return madePrivateRefused(sp)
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
// yes to with confirmed, is refused (one deleted for good or made private
// meanwhile, a move left unfinished) or asked first (restoreAsk); nil where
// it goes ahead, or where it isn't closed (reopened meanwhile: nothing to
// do).
func (sps *Spaces) restoreRefused(user access.Asker, was people.Space, confirmed string) error {
	switch {
	case was.Erased:
		return refusal.ErrNotFound
	case was.EndedPrivate:
		return madePrivateRefused(was)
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
