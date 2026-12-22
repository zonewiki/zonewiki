// A private space made shared (Make shared…, docs/spec/spaces.md):
// SharePrivateOp makes the space, moves the folder (shareMove) and carries
// its task lists (carryLists), asked first (shareAsk). Moved out of
// spaceops.go, whose comment says what holds for every space operation.

package spaces

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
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
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
)

// SharePrivateOp moves user's private space space out into the made space
// nameText (Share…), for its user alone and only if they may make a made
// space (another user's, or one they may not share, is a space that isn't
// there or refused as Make a space refuses). The made space is asked as
// MakeSpaceOp asks it (its name not taken, the entries a list, title the
// private space's where empty), what can't move is refused (shareRefused),
// and the move is asked as a move to other people, from the list as typed
// (shareAsk), yes the digest of that question. Then, in that order and in
// this one request: the made space's file, user owning it; the folder
// moved as Move folder… moves one (shareMove: links following, uploads
// shown copied); its task lists, each as Make shared… moves one
// (shareLists); the private space's file taken away once it holds no list
// or task (shareEnd). What its task folder holds is read strictly before
// the question (shareTasks), which names the lists and counts their tasks,
// its yes standing for those lists and tasks. The made space is
// taken up only once the request ends (BetweenRequests), so no one sees
// it before its pages and lists are in; the move asks it under the
// settings with it in (shareMove, shareLists). A
// move that wrote nothing takes the made space's file away again
// (UnmakeSpace); a stop after it leaves the private space its lists, and
// the file, with its user alone (Make shared… of each list, then Remove).
// Returns the made space's name.
func (sps *Spaces) SharePrivateOp(ph shared.PagesHeld, user access.Asker, space, nameText, title string, entries []people.SpaceEntry, yes string) (string, error) {
	if err := sps.CheckHeld(ph, "SharePrivateOp"); err != nil {
		return "", err
	}
	stores := sps.Layout() == place.SpaceStores
	if stores {
		nameText = space // the folder renamed keeps its name (design M8)
	}
	sp, err := sps.shareSpace(user, space, nameText, title, entries)
	if err != nil {
		return "", err
	}
	home := sps.PrivateSpaceHome(user, space)
	folder, to := path.Dir(home), sps.Layout().SpaceFolder(sp.Name)
	if err := sps.shareNameFree(user, stores, folder, sp.Name); err != nil {
		return "", err
	}
	moves, err := sps.folderMoves(folder, to)
	if err != nil {
		return "", err
	}
	if err := sps.shareRefused(user, folder, to, moves); err != nil {
		return "", err
	}
	held, err := sps.shareTasks(user, space, sp.Name)
	if err != nil {
		return "", err
	}
	ask, plain, err := sps.shareQuestion(user, sps.PlaceOf(folder+"/x"), sp, moves, held, stores)
	if err != nil {
		return "", err
	}
	if yes != ask.Digest() {
		return "", ask
	}
	if stores {
		return sp.Name, sps.shareSpaceStore(ph, user, space, folder, to, sp, held, func() error {
			return sps.shareAskedStill(user, space, sps.PlaceOf(folder+"/x"), sp, moves, yes)
		})
	}
	was := access.PrivateSpaceHomeText(sps.PrivateSpaceTitle(user, space))
	if err := sps.writeNewSpace(user.Name, sp.Name, sp.Title, sp.Entries); err != nil {
		return "", err
	}
	if err := sps.shareMove(ph, user, folder, to, moves, plain); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			err = errors.Join(err, sps.UnmakeSpace(user.Name, sp.Name))
		}
		return "", err
	}
	sps.shareHome(ph, user, sps.PageStore(), moves[home], was, sp.Title)
	defer sps.TakeSpacesNow() // after shareEnd's task lock (R5: ReloadMu without it)
	stop := sps.shareLists(ph, user, space, sp.Name, held)
	return sp.Name, sps.shareEnd(user, space, sp, stop)
}

// shareSpaceStore: Share… under SpaceStores, asked and checked by
// SharePrivateOp: the private space's folder (its store, from) renamed
// with its repository to the made space's (to) by the space's move
// (moveSpaceStore), its history, uploads and task files along; held's
// lists noted in its intent, the ones its tasks are shared in. Under the
// move's locks, before the intent: the private space's file still
// there and no made space's file of the name, then what the yes was to
// still so (still: shareAskedStill).
func (sps *Spaces) shareSpaceStore(ph shared.PagesHeld, user access.Asker, space, from, to string, sp people.Space, held carriedTasks, still func() error) error {
	f := spaceMoveFile{Name: sp.Name, Title: sp.Title, Entries: sp.Entries, PrivateTitle: sps.PrivateSpaceTitle(user, space), Lists: held.lists}
	si := store.SpaceIntent{Old: storage.StoreKey(from), New: storage.StoreKey(to), Direction: store.SpaceShare}
	return sps.moveSpaceStore(ph, user, si, f, func(h *store.SettingsLock) error {
		private, err := sps.HeldSpaceFile(h, privateSpaceFile(user.Name, space))
		if err == nil {
			_, err = os.Stat(private)
		}
		if err != nil {
			return refusal.ErrNotFound // the private space went meanwhile
		}
		made, err := sps.HeldSpaceFile(h, sp.Name)
		if err == nil {
			if _, err = os.Lstat(made); errors.Is(err, os.ErrNotExist) {
				return still()
			} else if err == nil {
				if err = sps.shareTakesBack(user, from, sp.Name); err != nil {
					return err
				}
				return still()
			}
		}
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, sp.Name)
	})
}

// shareAskedStill: nil where yes, checked before the move's locks, is
// still the yes to Share…'s question asked now, under them (the task
// lock among them): the lists and tasks that go along and the
// connections let in may have changed meanwhile; the pages (moves) are
// held by the page lock. Else that question anew, so nobody
// sees a task it didn't count; what can't be read refuses.
func (sps *Spaces) shareAskedStill(user access.Asker, space string, from place.Place, sp people.Space, moves map[string]string, yes string) error {
	held, err := sps.shareTasksLocked(user, space, sp.Name)
	if err != nil {
		return err
	}
	ask, err := sps.shareAsk(user, from, sp, moves, held, nil) // renamed whole: no link written plain
	if err != nil {
		return err
	}
	if yes != ask.Digest() {
		return ask
	}
	return nil
}

// shareNameFree: nil where Share… of user's private space, its store
// key private, may make the made space name: it is taken by nothing
// (SpaceNameTaken) and a new space may have it (newSpaceNameOf), or,
// under SpaceStores, it is taken by its file alone, which
// Share… takes back (shareTakesBack); else refused as taken. A move of the
// private space itself left open is said as that (spaceMoveNaming: being
// shared or made private, nothing written): the next start finishes it,
// and no other name helps.
func (sps *Spaces) shareNameFree(user access.Asker, stores bool, private, name string) error {
	if stores {
		if err := sps.spaceMoveNaming(storage.StoreKey(private)); err != nil {
			return err
		}
	}
	if !sps.SpaceNameTaken(name) {
		_, err := newSpaceNameOf(name)
		return err
	}
	if !stores || sps.spaceNameTakenElse(name) {
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return sps.shareTakesBack(user, private, name)
}

// shareTakesBack: nil where Share… of user's private space, its store
// key private, may take back the made space name that Make private
// ended (the one exception to people.Space.EndedPrivate's rule): the
// made file, read now, is ended = private with user its sole owner
// (EndedPrivateOf), and the first commit it keeps (repo) is the one
// .zone/repos names for private: the same repository, in place there
// (RepoInPlace: a line outlives a folder moved away by hand). Anything else refuses as taken,
// a file, a list or a folder that can't be read too, never read as
// allowed. The caller judges what else takes the name
// (spaceNameTakenElse), and asks again under the settings lock
// (shareSpaceStore's recheck) before its intent.
func (sps *Spaces) shareTakesBack(user access.Asker, private, name string) error {
	taken := refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	text, there, err := sps.ReadSpaceFile(name)
	if err != nil || !there {
		return taken
	}
	if sp := people.ParseSpace(name, text); !sp.EndedPrivateOf(user.Name) || sp.Repo == "" {
		return taken
	} else if sha, err := sps.RepoInPlace(storage.StoreKey(private)); err != nil || sha != sp.Repo {
		return taken
	}
	return nil
}

// shareTasks: what the task folder of user's private space space holds,
// for Share… to carry into the made space name (SharePrivateOp), as
// carriedTasksLocked reads it, under the task lock.
func (sps *Spaces) shareTasks(user access.Asker, space, name string) (carriedTasks, error) {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	return sps.shareTasksLocked(user, space, name)
}

// shareTasksLocked: shareTasks where the caller holds the task lock.
func (sps *Spaces) shareTasksLocked(user access.Asker, space, name string) (carriedTasks, error) {
	title := sps.PrivateSpaceTitle(user, space)
	refuse := func(l string, named bool) error {
		if !named {
			return refusal.RefuseAs(refusal.RefusedConflict, msgShareListFolder, title, l)
		}
		return nil
	}
	return sps.carriedTasksLocked(user, taskmodel.PrivateSpaceOwner(user.Name, space), taskmodel.SpaceOwner(name), title, refuse)
}

// carriedTasksLocked: what the task folder of from (said as title) holds,
// for a space's move to carry into to (Share…, Make private): its lists
// A–Z, the ids of their tasks, open and closed, A–Z, read strictly
// (OwnerHolds), never "none" for what can't be read; the caller holds the
// task lock. Refused before anything is written: a task file that can't
// be read (naming it), one of user's that a list's move reads
// (listMovesRead, where there are lists), tasks in no list its registry
// names, a list refuse refuses (in the operation's words), which must
// refuse a list folder the registry doesn't name (named false: no list
// would carry it; msgListsChanged where it doesn't), and a task whose
// files can't go with it.
func (sps *Spaces) carriedTasksLocked(user access.Asker, from, to access.Owner, title string, refuse func(list string, named bool) error) (carriedTasks, error) {
	held, err := sps.OwnerHolds(from)
	var unread access.UnreadableTasks
	if errors.As(err, &unread) {
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, string(unread))
	}
	reg, rerr := sps.TaskFiles.ReadListsStrict(from)
	open, closed, terr := sps.TaskFiles.OwnerTasksStrict(from)
	if err = errors.Join(err, rerr, terr, sps.listMovesRead(user, title, held.Lists)); err != nil {
		return carriedTasks{}, err
	}
	ct := carriedTasks{byList: map[string][]string{}}
	for _, l := range held.Lists {
		named := reg.Find(l) != nil
		if err := refuse(l, named); err != nil || !named {
			return carriedTasks{}, cmp.Or(err, refusal.RefuseAs(refusal.RefusedConflict, tasks.MsgListsChanged))
		}
		ct.lists = append(ct.lists, l)
	}
	for _, t := range slices.Concat(open, closed) {
		if err := sps.MayCarryTaskFiles(t, to, t.List); err != nil {
			return carriedTasks{}, err
		}
		ct.ids = append(ct.ids, t.ID)
		ct.byList[t.List] = append(ct.byList[t.List], t.ID)
	}
	if held.Loose > 0 { // every list held is named here, so loose is what no list of reg carries
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceHasTasks, title, history.Counted(held.Loose, "task", "tasks"))
	}
	slices.Sort(ct.lists)
	slices.Sort(ct.ids)
	return ct, nil
}

// listMovesRead: nil where there are no lists, or where what each list's
// move reads (MoveListTo: every task file user sees, ReadForWriteLocked)
// can be read; else the refusal naming the first task folder of user's
// that can't be (title: the private space's), or the read's own error.
func (sps *Spaces) listMovesRead(user access.Asker, title string, lists []string) error {
	if len(lists) == 0 {
		return nil
	}
	_, _, err := sps.TaskFiles.ReadForWriteLocked(user)
	if err == nil {
		return nil
	}
	for _, o := range sps.TaskFiles.Owners(user) {
		if _, _, oerr := sps.TaskFiles.OwnerTasksStrict(o); oerr != nil {
			return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, path.Join(filepath.ToSlash(sps.TaskFiles.Folder(o)), taskfiles.DirName)+"/")
		}
	}
	return err
}

// carriedTasks: the task lists a space's move carries (Share…, Make
// private) and their tasks' ids, all and by list (carriedTasksLocked).
type carriedTasks struct {
	lists, ids []string
	byList     map[string][]string
}

// shareLists: each of the lists of user's private space space moved into
// the made space name as Make shared… moves one (carryLists: each task
// with its comments and history and shared by user), user its owner, and
// asked under the settings with the made space in (R3), so it is among
// their owners. The first that stops stops the rest, the private space's
// file kept (shareEnd isn't reached).
func (sps *Spaces) shareLists(ph shared.PagesHeld, user access.Asker, space, name string, held carriedTasks) error {
	user.Under = sps.LatestSettings()
	return sps.carryLists(ph, user, taskmodel.PrivateSpaceOwner(user.Name, space), taskmodel.SpaceOwner(name), held)
}

// carryLists: each of held's lists of from moved to to (carryList), in
// order; the first that stops stops the rest: each list is wholly on one
// side.
func (sps *Spaces) carryLists(ph shared.PagesHeld, user access.Asker, from, to access.Owner, held carriedTasks) error {
	for _, n := range held.lists {
		if err := sps.carryList(ph, user, from, to, n, held.byList[n]); err != nil {
			return err
		}
	}
	return nil
}

// listCarrying: nil, but for a test's change before a list's move
// (carryList), under the task lock.
var listCarrying func(list string)

// carryList: the one list n of from moved to to under the task lock, as
// a list's move goes (MoveListTo: what names it follows, its tasks with
// their comments and history, their files along): into a made space as
// Make shared… moves one, user its owner, in Make shared…'s commit, which
// the history tells the space's members (saysListCameTo); into a private
// space with no owners, as a list's move to another place. One no longer there (read leniently: an
// unreadable registry drops it) refuses, as MoveListTo refuses one its
// strict read doesn't find, and so does one whose tasks aren't asked,
// those whose ids the yes stood for (a task added or gone since: the lock
// is let go between lists). A list called general goes as any other, its
// name not asked (generalNameRefused): the sharer owns the space Share…
// makes, and Make private carries into user's own.
func (sps *Spaces) carryList(ph shared.PagesHeld, user access.Asker, from, to access.Owner, n string, asked []string) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	if listCarrying != nil {
		listCarrying(n)
	}
	l, ok := sps.TaskLists(user)[tasksyntax.ListRef(from, n)]
	if !ok {
		return refusal.RefuseAs(refusal.RefusedConflict, tasks.MsgListsChanged)
	}
	open, closed, err := sps.TaskFiles.OwnerTasksStrict(from)
	if err != nil {
		return err
	}
	var ids []string
	for _, t := range slices.Concat(open, closed) {
		if t.List == n {
			ids = append(ids, t.ID)
		}
	}
	slices.Sort(ids)
	if !slices.Equal(ids, slices.Sorted(slices.Values(asked))) { // asked in file order
		return refusal.RefuseAs(refusal.RefusedConflict, msgListChangedSinceYes, n)
	}
	if g, made := to.Group(); made {
		return sps.MoveListTo(ph, user, l, to, commitwords.ListSharedWith.Say(n, g), "", func(e *taskfiles.List) { e.SetOwners([]string{user.Name}) }, nil)
	}
	return sps.MoveListTo(ph, user, l, to, commitwords.ListMovedTo.Say(n, tasksyntax.PlaceWords(to).String()), "", func(e *taskfiles.List) { e.SetOwners(nil) }, nil)
}

// shareEnd: the file of user's private space space taken away (its lock
// inside the task lock, R5) once its task folder holds nothing, read
// strictly under the task lock (OwnerHolds); a list or task left, or one
// that can't be read, keeps the file, said with what to do (sp: the made
// space the pages went to), and with why the lists' moves stopped (stop)
// where that is a refusal, whose words are of user's own request; every
// stop is in the log too. The private space is said once where its title
// is the made space's (msgSharePrivateSame). Nothing left after a stop (a commit that
// failed after the last list's move): the file goes, and stop is said.
func (sps *Spaces) shareEnd(user access.Asker, space string, sp people.Space, stop error) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	title := sps.PrivateSpaceTitle(user, space)
	held, err := sps.OwnerHolds(taskmodel.PrivateSpaceOwner(user.Name, space))
	if stop != nil {
		oplog.Logf("Share… of %s stopped after its pages moved: %v", title, stop)
	}
	priv := title
	if priv == sp.Title {
		priv = msgSharePrivateSame.With().String()
	}
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return refusal.RefuseAs(refusal.RefusedConflict, msgShareTasksUnreadable, sp.Title, string(unread), priv, sp.Title, title)
	case err != nil:
		return err
	case held.Any():
		what := history.Counted(held.Tasks, "task", "tasks")
		if len(held.Lists) > 0 {
			what = listsSaid(held, true).String()
		}
		left := msgShareListsLeft.With(sp.Title, priv, what, sp.Title, title)
		if re, ok := refusal.RefusalOf(stop); ok {
			left = msgStoppedWhy.With(left, re.Text())
		}
		return refusal.RefuseSaid(refusal.RefusedConflict, left)
	}
	return errors.Join(stop, sps.RemovePrivateSpaceFile(privateSpaceFile(user.Name, space)))
}

// shareSpace: the made space Share… of user's private space space would
// make, as typed, or why not: not user's (ErrNotFound), not theirs to
// make (MayMakeSpace), a name or title no space can have, entries that
// can't be a list (an unknown name). Its entries take user in as owner.
func (sps *Spaces) shareSpace(user access.Asker, space, nameText, title string, entries []people.SpaceEntry) (people.Space, error) {
	if !sps.ownPrivateSpace(user, space) {
		return people.Space{}, refusal.ErrNotFound
	}
	if !sps.MayMakeSpace(user) {
		return people.Space{}, refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err != nil {
		return people.Space{}, err
	}
	if title = strings.TrimSpace(title); title == "" {
		title = sps.PrivateSpaceTitle(user, space)
	}
	if people.SpaceTitleBad(title) {
		return people.Space{}, refusal.Refuse(msgSpaceTitleBad)
	}
	entries = withOwner(entries, user.Name)
	return people.Space{Name: name, Title: title, Entries: entries}, CheckSpaceEntries(sps.LatestSettings(), entries)
}

// folderMoves: the pages in folder and below, each to its name under to,
// by the store's listing of folder. A listing that isn't whole, one that
// skipped an entry too (storage.Skipped: a page's name on something that
// is no file, a folder below that can't be listed), is an error, logged
// with the entries and refused without them as content refuses a
// folder's move past what it couldn't read: a move, or a question
// about one, that would leave pages behind is none to make (Share…,
// Make private, End's move).
func (sps *Spaces) folderMoves(folder, to string) (map[string]string, error) {
	moves := map[string]string{}
	whole := sps.folderListed(folder, func(slug string) {
		rest, _ := strings.CutPrefix(slug, folder+"/")
		moves[slug] = to + "/" + rest
	})
	if !whole {
		return nil, refusal.Refuse(pagespkg.MsgFolderMoveUnread, folder)
	}
	return moves, nil
}

// folderListed hands each page in folder and below to each, by the
// store's listing of folder, and says whether it was whole; one that
// isn't (folderMoves) is logged with its entries, which the caller's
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

// shareRefused: why Share… can't move the pages (moves: folder's, each to
// its name under to) into the made space it makes, asked before its file
// is written, so a refusal leaves no made space (SharePrivateOp):
// each page user's to write where it is, and user not a connection that
// sees less than its user (ReachesLess), which no new space's name was
// given to (grantsName); no guide (AGENTS.md, CLAUDE.md), which would
// steer every member's assistant there, so moved or deleted first; each
// landing where a page can and no guide where it wasn't one
// (FolderMoveRefused); the guides' pulls
// and the uploads as Move folder… asks them; under SpaceStores the
// guides' pulls alone, the folder renamed whole with its uploads. Where they land is the made
// space user will own, empty: no page there is taken (SpaceNameTaken).
func (sps *Spaces) shareRefused(user access.Asker, folder, to string, moves map[string]string) error {
	for _, o := range tasksyntax.SortedKeys(moves) {
		if !sps.CanWrite(user, o) || sps.ReachesLess(user) {
			return refusal.Refuse(pagespkg.MsgFolderMoveNotYours, folder)
		}
		if access.GuideFiles[strings.ToLower(path.Base(o))+".md"] {
			return refusal.Refuse(msgShareGuide, o)
		}
	}
	if err := sps.MovePullsRefused(user, moves); err != nil {
		return err
	}
	if sps.Layout() == place.SpaceStores {
		return nil // the folder renamed whole, its uploads and names along (shareSpaceStore)
	}
	if err := sps.FolderMoveRefused(user, folder, to); err != nil {
		return err
	}
	return sps.UploadsRefused(moves)
}

// shareQuestion: shareAsk's question and the links it lists as written
// plain (sharePlain); none where the folder is renamed whole (whole:
// SpaceStores), which writes no link plain.
func (sps *Spaces) shareQuestion(user access.Asker, from place.Place, sp people.Space, moves map[string]string, held carriedTasks, whole bool) (*shared.AskError, map[string][]string, error) {
	var plain map[string][]string
	if !whole {
		var err error
		if plain, err = sps.sharePlain(user, sp, moves); err != nil {
			return nil, nil, err
		}
	}
	ask, err := sps.shareAsk(user, from, sp, moves, held, plain)
	return ask, plain, err
}

// shareAsk: what Share… asks before the made space sp is written: a move's
// question (crossingQuestion's words) of the pages moved, from user's
// private space from, its people worked out from sp's list as typed
// (ListPeople), "everyone" too; and the task lists that go along, named,
// their tasks counted (held, shareTasks); and the links the move writes
// plain (plain, sharePlain: PlainLinksSaid). Its facts name who sees the
// pages then besides user, A–Z, the lists and their tasks' ids and those
// links, so a yes is to them. Under SpaceStores the space goes whole, with
// its files; its history too where its folder is a store of its own
// (StoreOf: git's), and stays with who has it now in a store that keeps
// the wiki whole. An error, nothing asked, where a fact of it can't be
// read (shareConnections) or its folder can't be told.
func (sps *Spaces) shareAsk(user access.Asker, from place.Place, sp people.Space, moves map[string]string, held carriedTasks, plain map[string][]string) (*shared.AskError, error) {
	var gain []string
	for _, n := range sps.ListPeople(sp.Name, sp.Entries).In() {
		if n != user.Name {
			gain = append(gain, n)
		}
	}
	pages := tasksyntax.SortedKeys(moves)
	list, sees := access.ListWords(people.ListOf(sp))
	left, _, now := sps.SpaceWords(from)
	var what said
	switch len(pages) {
	case 0:
		what = tasklogic.MsgQuoted.With(sps.PrivateSpaceTitle(user, from.Space))
	case 1:
		what = tasklogic.MsgQuoted.With(pages[0])
	default:
		what = shared.MsgMovePages.With(len(pages), pages[0])
	}
	ask := shared.MsgMoveAskSame.With(what, tasksyntax.NameList(sp.Title), sees, now)
	if len(gain) > 0 {
		ask = shared.MsgMoveAskGain.With(what, list, tasksyntax.NameList(sp.Title), now, shared.PeopleNamed(slices.Clone(gain)))
	}
	whole := sps.Layout() == place.SpaceStores
	historyGoes, err := sps.storeOfItsOwn(from)
	if err != nil {
		return nil, err
	}
	switch {
	case historyGoes:
		ask = msgShareHistoryGoes.With(ask)
	case len(pages) == 1:
		ask = shared.MsgMoveAskKept.With(ask, left)
	case len(pages) > 1:
		ask = shared.MsgMoveAskKeptMany.With(ask, left)
	}
	var conns []string
	if whole {
		if !historyGoes {
			ask = msgShareFilesGo.With(ask)
		}
		if conns, err = sps.shareConnections(user); err != nil {
			return nil, err
		}
		if len(conns) > 0 {
			ask = msgShareConnectionsGain.With(ask, strings.Join(conns, ", "))
		}
	}
	ask = sps.PlainLinksSaid(ask, tasksyntax.NameList(sp.Title), len(pages), plain)
	if len(held.lists) > 0 {
		ask = msgShareListsGo.With(ask, hashNames(held.lists), sps.PrivateSpaceTitle(user, from.Space), history.Counted(len(held.ids), "task", "tasks"))
	}
	return &shared.AskError{Said: ask, Facts: fmt.Sprintf("share %q %q %q\nentries %q\ngain %q\nlists %q\ntasks %q\nconnections %q\n",
		from.Space, sp.Name, sp.Title, sp.Entries, gain, held.lists, held.ids, conns) + sps.PlainLinksFacts(plain)}, nil
}

// storeOfItsOwn: the folder of the space at from is a store of its own (the
// store's StoreOf), which a space's move renames with its repository, so
// its history goes along. An error where the space has no folder, or its
// store can't be told.
func (sps *Spaces) storeOfItsOwn(from place.Place) (bool, error) {
	folder, ok := sps.Layout().Folder(from)
	if !ok {
		return false, refusal.ErrNotFound
	}
	key, _, ok := sps.StoreOf(folder + "/index.md")
	if !ok {
		return false, refusal.ErrNotFound
	}
	return string(key) == folder, nil
}

// shareConnections: the names of user's connections that Share… under
// SpaceStores lets see the space (shareAsk): those kept from their
// private pages (no_private) and not limited to some spaces, which see
// every made space of theirs, A–Z; an error where the connections can't
// be read, which refuses the question (never asked as if none gained).
func (sps *Spaces) shareConnections(user access.Asker) ([]string, error) {
	grants, err := sps.ReadGrants()
	if err != nil {
		return nil, fmt.Errorf("the connections can't be read, so who gains the space can't be said: nothing shared: %w", err)
	}
	var names []string
	for _, g := range grants {
		if g.User == user.Name && g.NoPrivate && g.Spaces == nil && !slices.Contains(names, g.Client) {
			names = append(names, g.Client)
		}
	}
	slices.Sort(names)
	return names, nil
}

// sharePlain: the links Share…'s move of moves into the space sp would
// write as their words (MoveAskPlain), asked as shareMove asks it, under
// the latest settings with sp's file in as though written (WithSpace),
// before anything is: what Share…'s question lists. err: they can't be
// worked out (a page that can't be read), which refuses Share….
func (sps *Spaces) sharePlain(user access.Asker, sp people.Space, moves map[string]string) (map[string][]string, error) {
	if len(moves) == 0 {
		return nil, nil
	}
	user.Under = sps.LatestSettings().WithSpace(sp)
	_, plain, err := sps.MoveAskPlain(user, moves)
	return plain, err
}

// shareMove: the pages of Share… (moves: folder's under to) moved as Move
// folder… moves them (MoveFolderPages), its checks asked before
// (shareRefused): links following, uploads shown copied. user is asked
// under the settings with the made space in (LatestSettings, put in
// effect only once the request ends), so its links follow as they would
// into that space made before. Its yes is the move's own question's,
// which Share…'s stands for where it listed the links the move writes
// as their words (asked, sharePlain): any other refuses it (movePlainYes).
func (sps *Spaces) shareMove(ph shared.PagesHeld, user access.Asker, folder, to string, moves map[string]string, asked map[string][]string) error {
	if len(moves) == 0 {
		return nil
	}
	user.Under = sps.LatestSettings()
	yes, err := sps.movePlainYes(user, moves, asked)
	if err != nil {
		return err
	}
	paths, _, _ := sps.FolderHolds(folder)
	_, _, _, err = sps.MoveFolderPages(ph, user, folder, to, "", yes, paths)
	_, err = pagespkg.Partly(err)
	return err
}

// shareHome: the home Share… moved (slug), where it still holds what
// Zonewiki wrote for the private space (was), made a made space's home
// titled title, so it doesn't say its user alone sees it; else as it is.
// The home is read from pages (the wiki's PageStore; another only in a
// test) and written resting on that read (PageWrite.At): one changed by
// hand since is left as it is. user is asked under the settings with the
// made space in, as shareMove asks.
func (sps *Spaces) shareHome(ph shared.PagesHeld, user access.Asker, pages storage.Pages, slug, was, title string) {
	user.Under = sps.LatestSettings()
	text, at, err := pages.Read(context.Background(), path.Clean(slug))
	if err != nil {
		oplog.Logf("Share… left the home %s as it was: it couldn't be read: %v", slug, err)
		return
	}
	if text != was {
		return
	}
	_, err = sps.WritePagesOp(ph, user, pagespkg.PagesWrite{Message: commitwords.PageUpdated.Say(slug), What: slug,
		Pages: []pagespkg.PageWrite{{Slug: slug, Text: spaceHomeText(title), At: at}}})
	if err != nil {
		oplog.Logf("Share… left the home %s as it was: %v", slug, err)
	}
}
