// Ending a space and restoring it (docs/spec/users.md, Making and managing
// a space): EndSpaceOp, planned (planSpaceEnd) and asked first (endAsk),
// its pages deleted or moved and its lists closed with it, and
// RestoreSpaceOp, which brings an ended space back. Moved out of
// spaceops.go, whose comment says what holds for every space operation.

package spaces

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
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
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// The answers to what becomes of an ended space's pages.
const (
	SpacePagesDelete = "delete"
	SpacePagesMove   = "move"
)

// spaceEnd: an end of a space as it was asked for: what becomes of its
// pages (paths, the files of its pages), and where they go when they move
// (folder, in the place to, called toTitle).
type spaceEnd struct {
	name, from string
	paths      []string
	holds      bool
	others     []string // what else its folder holds (FolderHolds)
	pages      string
	to         place.Place
	toTitle    string
	folder     string
	// plain: the links the move writes as their words, by the page's slug
	// (MoveAskPlain): what its question lists.
	plain map[string][]string
	space people.Space
	place place.Place
	// alone: the asker is the one person in it, and makePrivate: Make
	// private is offered to them (endAlone, not in sharing mode): what the
	// question adds says so.
	alone, makePrivate bool
	// held: what its task folder holds, its lists closing with it; named
	// to who is in it, counted to an admin who isn't (namesLists).
	held       access.OwnerHeld
	namesLists bool
	// files: its uploads stay closed with it (UploadsKept), which its
	// question says.
	files bool
}

// EndSpaceOp ends the space name for user, who manages it (not the main
// space): its pages are deleted (pages "delete": they stay in git) or moved
// to the folder folderText (which must be said) of the space to, one
// user writes in (pages "move"; the main space is main), with the links
// on that space's pages re-pointed and the files they show (on the pages
// of every other space a link to them keeps the old name), in a commit
// that says nothing of the space they came from nor of the folder; a
// space with nothing in it needs neither. An admin who isn't in it ends it
// only by deleting its pages. Its task lists and its tasks in no list
// close with it: their files stay in its folder's _tasks/, which no
// delete or move takes, nobody
// sees them while it is ended (SeesTasksAt), and Restore brings them back
// as they were; a task folder that can't be read refuses the end, naming
// the file. Asked first (AskError), an end of a space with nothing in
// it too, unless confirmed is the yes to that question (endAsked: of the
// space, the pages, the lists and the people it named too). Then its name leaves every connection's limit, and
// its file is kept with ended = yes: the name stays taken, and the space
// is closed, read by its members as its list stands. Returns the folder its pages are in now ("" when none moved).
// sharing: the browser is in sharing mode, where the question to one alone
// in the space names no Make private, which isn't offered there.
// The space's file is locked from the plan,
// whose lists and tasks are counted under the task lock, to ended
// written, so the yes is checked against what closes as counted; the
// task lock isn't held on to ended (spaceTasks).
func (sps *Spaces) EndSpaceOp(ph shared.PagesHeld, user access.Asker, name, pages, to, folderText, confirmed string, sharing bool) (string, error) {
	if err := sps.CheckHeld(ph, "EndSpaceOp"); err != nil {
		return "", err
	}
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return "", err // no lock taken for a space that isn't there to manage
	}
	path, unlock, err := sps.LockSpaceFile(name)
	if err != nil {
		return "", err
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	defer unlock()
	end, err := sps.planSpaceEnd(user, name, pages, to, folderText)
	if err != nil {
		return "", err
	}
	end.makePrivate = end.makePrivate && !sharing // sharing mode offers none
	if asked := sps.endAsked(end, to); confirmed != asked.Digest() {
		return "", asked
	}
	return sps.endSpace(ph, user, end, func(edit people.SpaceEdit) error { return sps.EditHeldSpaceFile(path, user.Name, name, edit) })
}

// endSpace makes the end of the space end.name said yes to (EndSpaceOp):
// its pages deleted or moved, its name out of every connection's limit,
// then ended written to its file by markEnded (from edit).
func (sps *Spaces) endSpace(ph shared.PagesHeld, user access.Asker, end spaceEnd, markEnded func(edit people.SpaceEdit) error) (string, error) {
	name := end.name
	var err, uncommitted error
	switch end.pages {
	case SpacePagesDelete:
		uncommitted, err = sps.deletePlaceFolder(ph, user, end.from, end.paths, commitwords.SpacePagesDeleted.Say(sps.spaceSaid(name)), true)
	case SpacePagesMove:
		uncommitted, err = sps.moveFolderInto(ph, user, end.from, end.folder, end.paths, end.plain, commitwords.SpacePagesMovedIn.Say(),
			commitwords.SpacePagesMovedOut.Say(sps.spaceSaid(name)), commitwords.SpaceLeftRemoved.Say(sps.spaceSaid(name)), "removing the space "+name)
	}
	if err != nil {
		return "", err
	}
	// Its name leaves every connection's limit before the space is ended:
	// a connection given only this space then reaches no space, never all.
	if err := sps.RegroupGrants([]string{name}, ""); err != nil {
		return end.folder, pagefiles.WriteFailed("The space isn't ended: the connections given only some spaces can't be changed", err)
	}
	if err := markEnded(func(f *settingsfile.File, _ people.Space, line *people.SpaceLogLine) {
		f.Set("", "ended", "yes")
		line.Ended = true
	}); err != nil {
		return end.folder, err
	}
	if end.pages != SpacePagesMove {
		return "", uncommitted
	}
	return end.folder, uncommitted
}

// EndSpaceChoice: what a yes to an end is a yes to, as its form sends it
// back (confirmed): what becomes of the pages, where they go, and for a
// space with nothing in it (pages "") that it holds nothing: a yes to one
// is none to another, and never the empty text a form without a yes sends.
func EndSpaceChoice(pages, to, folder string) string {
	switch pages {
	case "":
		return "empty"
	case SpacePagesMove:
		return pages + " " + to + " " + folder
	}
	return pages
}

// endAsked: the end's question (endAsk), with what its yes is to besides
// its words: as its facts the space's name, the choice (EndSpaceChoice), the pages it
// deletes or moves, the people its question is of (who loses them, or
// who sees them where they go) and the links the move writes as their
// words, as its Digest: a yes to it is none to another space of the same
// title, and holds no longer once another page or such a link is there or
// another person would read them.
func (sps *Spaces) endAsked(end spaceEnd, to string) *shared.AskError {
	who := end.place
	if end.pages == SpacePagesMove {
		who = end.to
	}
	return &shared.AskError{Said: sps.endAsk(end), Facts: fmt.Sprintf("end %q\nchoice %q\npaths %q\nseers %q\n",
		end.name, EndSpaceChoice(end.pages, to, end.folder), end.paths, sps.PlaceSeers(who)) + sps.PlainLinksFacts(end.plain)}
}

// planSpaceEnd: the end of the space name as user asked for it, checked:
// they manage it, it is no main space, nothing no store keeps lies at its
// folder (PlaceLeftRefused), which FolderHolds sees as nothing, what its
// task folder holds is known (spaceTasks), and its pages go where they may; pages to delete
// are all listed (folderListed), else none is: the question would count
// what the listing could read and the delete go past the rest, an edit
// not yet committed among them; and pages deleted or moved leave nothing
// else in the folder that the history doesn't keep (endUnkeptRefused), which
// either loses with the folder.
func (sps *Spaces) planSpaceEnd(user access.Asker, name, pages, to, folderText string) (spaceEnd, error) {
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
	if err := sps.PlaceLeftRefused(from); err != nil {
		return spaceEnd{}, err
	}
	held, err := sps.spaceTasks(sp, sps.Sees(p, user))
	if err != nil {
		return spaceEnd{}, err
	}
	end := spaceEnd{name: name, from: from, space: sp, place: p, held: held, namesLists: sps.Sees(p, user)}
	end.alone, end.makePrivate = sps.endAlone(user, name, p)
	end.paths, end.holds, end.others = sps.FolderHolds(end.from)
	end.files = sps.UploadsKept(end.from)
	switch {
	case !end.holds:
		end.pages = ""
	case pages == SpacePagesDelete:
		end.pages = pages
		if !sps.folderListed(end.from, func(string) {}) {
			return spaceEnd{}, refusal.Refuse(pagespkg.MsgFolderDeleteUnread, end.from)
		}
		if err := sps.endUnkeptRefused(user, end.from, end.others); err != nil {
			return spaceEnd{}, err
		}
	case pages == SpacePagesMove:
		end.pages = pages
		if err := sps.endUnkeptRefused(user, end.from, end.others); err != nil {
			return spaceEnd{}, err
		}
		return end, sps.endTarget(user, &end, to, folderText)
	default:
		return spaceEnd{}, refusal.Refuse(msgSpaceEndHow)
	}
	return end, nil
}

// endUnkeptRefused: the refusal of an end of a space, or Make private,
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
// its lists and its tasks in no list, which close with it and come back
// with Restore as its lists do, read strictly under the task lock: a task
// file that can't be read refuses, naming the file to who names the
// space's lists (sees: in it), to anyone else (an admin outside it) only
// its task folder. The lock is let go after the count (an end's move of
// pages takes it again), so a task or list written before ended closes
// with the space uncounted, and Restore's question counts it (EndSpaceOp).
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

// endTarget: where the pages of the ended space go, into end: the folder
// folderText of the space to, which user sees and writes in and which is
// another than the one ending; refused for an admin who isn't in the space
// ending, for a space user doesn't write in, said as for one that isn't
// there, and without a folder: none is made up from the space's name,
// which the people of the space they go to, who may never have been in
// it, would read; and where the uploads its pages show can't go along or
// a page can't be read for the links the move writes as their words
// (spacePlain, into end.plain), before the end's question lists them.
func (sps *Spaces) endTarget(user access.Asker, end *spaceEnd, to, folderText string) error {
	if !sps.Sees(end.place, user) {
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndOutside)
	}
	tp, ok := managedPlace(to)
	tsp, there := sps.spaceOf(to)
	if !ok || !there || tsp.Ended || to == end.name || !sps.Sees(tp, user) || !sps.Writes(tp, user) {
		return refusal.Refuse(msgSpaceEndNoTarget, to)
	}
	folder := strings.TrimSpace(strings.Trim(strings.ToLower(strings.TrimSpace(folderText)), "/"))
	if folder == "" {
		return refusal.Refuse(msgSpaceEndNoFolder)
	}
	base, kept := sps.Layout().Folder(tp)
	if !kept {
		return refusal.Refuse(msgSpaceEndNoTarget, to)
	}
	folder = path.Join(base, folder)
	if sps.PlaceOf(folder+"/page") != tp {
		return refusal.Refuse(msgSpaceEndNoTarget, to)
	}
	if err := sps.FolderMoveRefused(user, end.from, folder); err != nil {
		return err
	}
	if err := sps.HistoryAcrossRefused(end.from, folder); err != nil {
		return err // asked before the question, as a folder's move asks it
	}
	moved, err := sps.folderMoves(end.from, folder)
	if err != nil {
		return err
	}
	_, plain, err := sps.spacePlain(user, moved)
	if err != nil {
		return err
	}
	end.to, end.toTitle, end.folder, end.plain = tp, tsp.Title, folder, plain
	return nil
}

// spacePlain: MoveAskPlain of moved, a space's pages leaving its folder,
// for Share…, Make private and End. A page that can't be read, the one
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

// endAsk: what an end asks first: what becomes of the pages, and who
// loses them (endQuestion); to one alone in the space, that its pages'
// past stays, and its files where it keeps some (endAlone).
func (sps *Spaces) endAsk(end spaceEnd) said {
	ask := sps.endQuestion(end)
	switch {
	case end.pages == "" && !end.files:
		return ask
	case end.makePrivate && end.files:
		return msgSpaceEndAloneFilesMakePrivate.With(ask)
	case end.alone && end.files:
		return msgSpaceEndAloneFiles.With(ask)
	case end.makePrivate:
		return msgSpaceEndAloneMakePrivate.With(ask)
	case end.alone:
		return msgSpaceEndAlone.With(ask)
	}
	return ask
}

// endQuestion: End's question without what endAsk adds for one alone in
// the space, which follows from the people it names.
func (sps *Spaces) endQuestion(end spaceEnd) said {
	var ask said
	switch {
	case end.pages == SpacePagesDelete:
		ask = msgSpaceEndDeleteAsk.With(end.space.Title, pagesSaid(len(end.paths)), peopleSaid(sps.PlaceSeers(end.place)))
	case end.pages == SpacePagesMove:
		ask = msgSpaceEndMoveAsk.With(end.space.Title, pagesSaid(len(end.paths)), end.folder, end.toTitle, sps.WhoSees(end.to))
		ask = sps.PlainLinksSaid(ask, tasksyntax.NameList(end.toTitle), len(end.paths), end.plain)
	case end.files:
		ask = msgSpaceEndFilesAsk.With(end.space.Title)
	case end.held.Any():
		ask = msgSpaceEndNoPagesAsk.With(end.space.Title)
	default:
		return msgSpaceEndEmptyAsk.With(end.space.Title)
	}
	if end.files && end.pages != "" {
		ask = msgSpaceEndFilesStay.With(ask)
	}
	if !end.held.Any() {
		return ask
	}
	if end.held.OneLoose() {
		return msgSpaceEndTaskCloses.With(ask, listsSaid(end.held, end.namesLists))
	}
	return msgSpaceEndListsClose.With(ask, listsSaid(end.held, end.namesLists))
}

// listsSaid: the task lists held, named (names) or counted, and the
// tasks in no list counted, with their open tasks counted, as End's,
// Restore's and a private space's Remove's questions say them.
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

// endAlone: what End's question adds where user is the one person in the
// space name (at p): the space is kept, and an admin may restore it with
// members added, who would read its pages' past; Make private, named where
// it would ask (MakePrivateYes; not in sharing mode, EndSpaceOp),
// takes them along for good: whether
// user is alone in it, and whether Make private is offered to them.
func (sps *Spaces) endAlone(user access.Asker, name string, p place.Place) (alone, makePrivate bool) {
	if seers := sps.PlaceSeers(p); len(seers) != 1 || seers[0] != user.Name {
		return false, false
	}
	return true, sps.MakePrivateYes(user, name) != ""
}

// RestoresSpace: user brings back the ended space name: an owner of it as
// its list stands (RestoredBy: a group's people as they are now), or an
// admin, who manages every space without being in it; never who changes
// nothing (a viewer who owns it, a connection that only reads), and no one
// a space Make private ended (EndedPrivate).
func (sps *Spaces) RestoresSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	return ok && there && sp.Ended && !sp.EndedPrivate && sps.MayRestore(user, p)
}

// madePrivateRefused: the refusal of restoring or changing the space sp
// where Make private ended it (EndedPrivate), nil where it didn't.
func madePrivateRefused(sp people.Space) error {
	if !sp.EndedPrivate {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedPrivate, sp.Title)
}

// RestoreSpaceOp brings back the ended space name for user, who restores
// it (RestoresSpace): ended goes from its file, which takes it up at once,
// and its members, as its list stood, see it listed and write in it again.
// It shows the space to people again, so it is asked first (AskError):
// who will see it, and that it brings back no page (its Deleted Pages
// restore them) and no connection's limit its end took its name out of;
// confirmed is the yes to that question (its Digest), checked under
// the file's lock. To who isn't in it and isn't an admin whose connection
// reaches it (AdminAt) there is no such space; a member who doesn't restore it is told why.
func (sps *Spaces) RestoreSpaceOp(user access.Asker, name, confirmed string) error {
	if !sps.RestoresSpace(user, name) {
		p, _ := managedPlace(name)
		sp, there := sps.spaceOf(name)
		switch {
		case there && sp.EndedPrivate && sps.Settings().Users[user.Name] != nil && (sps.Sees(p, user) || sps.AdminAt(user, p)):
			return madePrivateRefused(sp)
		case !there || !sp.Ended || sps.Settings().Users[user.Name] == nil || !sps.Sees(p, user):
			return refusal.ErrNotFound
		case sps.RestoredBy(p, user):
			return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
		}
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceRestoreOwners, sp.Title)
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

// restoreRefused: why the restore of the space as its file has it (was),
// said yes to with confirmed, is refused or asked first (restoreAsk); nil
// where it goes ahead, or where it isn't ended (restored meanwhile:
// nothing to do).
func (sps *Spaces) restoreRefused(user access.Asker, was people.Space, confirmed string) error {
	if was.EndedPrivate {
		return madePrivateRefused(was)
	}
	if !was.Ended {
		return nil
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

// restoreAsk: what restoring the ended space sp asks first, of user: whom
// it shows the space to again (its list's people, more than eight by
// their number) and its lists coming back as they were (spaceTasks: one
// that can't be read refuses, naming it), named to who is in it, counted
// to an admin who isn't, and its files where it keeps some (UploadsKept),
// with the space's name and the list as its facts: its Digest is the yes
// to it, so a yes is none to another space of the same title and holds
// no longer once the list, its people, its lists or its files are other.
// One that was archived comes back archived, and its
// question says so.
func (sps *Spaces) restoreAsk(user access.Asker, sp people.Space) (*shared.AskError, error) {
	ask := msgSpaceRestoreAsk.With(sp.Title, peopleSaid(sps.ListPeople(sp.Name, sp.Entries).In()))
	if sp.Archived {
		ask = msgSpaceRestoreArchivedAsk.With(sp.Title, peopleSaid(sps.ListPeople(sp.Name, sp.Entries).In()))
	}
	p, _ := managedPlace(sp.Name)
	folder, ok := sps.Layout().Folder(p)
	if !ok { // no folder of the space's: no files of the wiki's top said as its
		return nil, refusal.Refuse(msgSpaceNoFolder, sp.Name)
	}
	held, err := sps.spaceTasks(sp, sps.Sees(p, user))
	if err != nil {
		return nil, err
	}
	switch {
	case held.OneLoose():
		ask = msgSpaceRestoreTask.With(ask, listsSaid(held, sps.Sees(p, user)))
	case held.Any():
		ask = msgSpaceRestoreLists.With(ask, listsSaid(held, sps.Sees(p, user)))
	}
	if sps.UploadsKept(folder) {
		ask = msgSpaceRestoreFiles.With(ask)
	}
	return &shared.AskError{Said: ask, Facts: fmt.Sprintf("restore %q\nentries %q", sp.Name, SpaceEntriesText(sp.Entries))}, nil
}
