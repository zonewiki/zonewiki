// Task lists: a list is a place a task is in, kept in a registry beside the
// task files (lists.json; package taskfiles) in the folder of the list's
// space: the main space's lists in main/_tasks/, a user's own in
// ~/<user>/home/_tasks/, a made space's in <name>/_tasks/. A task
// names its list (Task.List), and its file says which registry that name
// is in, so a task is seen by whoever is in its list's space (OwnerPlace).
// Here: the lists a user sees, the writes of their registries, a new list,
// the general list and a list's settings, which the routes and the MCP tools
// share, with the errors of their landing. My tasks, Inbox and All, pins and
// tabs are listviews.go's; a list deleted, shared or moved to another place
// is listmove.go's, its rename listrename.go's.

package tasks

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// listRegistries: the registries user reads, those of the owners whose
// task files they read (Store.Owners, which the access code tells the
// store): the shared one (empty for who isn't in the main space), with
// users their own (nil without, and for a connection that wasn't given
// it), and those of the groups they are in and of their private spaces
// (groups). A visitor sees no list. whole: each of them could be read.
func (tk *Tasks) listRegistries(user access.Asker) (shared, own *taskfiles.Registry, groups []*taskfiles.Registry, whole bool) {
	shared = &taskfiles.Registry{}
	if user.Name == store.Visitor {
		return shared, nil, nil, true
	}
	whole = true
	for _, o := range tk.TaskFiles.Owners(user) {
		reg, read := tk.TaskFiles.ReadListsWhole(o)
		whole = whole && read
		_, space := o.Space()
		switch {
		case o.Shared():
			shared = reg
		case o.Personal() && !space:
			own = reg
		default:
			groups = append(groups, reg)
		}
	}
	return shared, own, groups, whole
}

// TaskLists: the lists user sees, by their addresses where there is no
// page (ListInfo.Ref, ListRef): the main space's by name, their own as
// private/<name>, a space's as <space>/<name>. A name is one list's in its
// space (tasksyntax.RegTaken), so an address is one list's. Of their own
// registry's mine_unassigned (ListInfo.MineUnassigned) only a shared list
// among them counts, and not in an archived space, where no one is given
// tasks and so every task would be no one's.
func (tk *Tasks) TaskLists(user access.Asker) map[string]tasksyntax.ListInfo {
	lists, _ := tk.taskListsWhole(user)
	return lists
}

// taskListsWhole: TaskLists, and whether that is all of them: false where a
// registry user reads (listRegistries) is there and can't be read. One of a
// place they don't see is none of those.
func (tk *Tasks) taskListsWhole(user access.Asker) (lists map[string]tasksyntax.ListInfo, whole bool) {
	shared, own, groups, whole := tk.listRegistries(user)
	out := map[string]tasksyntax.ListInfo{}
	regs := append(groups, shared)
	if own != nil {
		regs = append(regs, own)
	}
	for _, reg := range regs {
		for _, l := range reg.Lists {
			ref := tasksyntax.ListRef(l.Owner, l.Name)
			if _, taken := out[ref]; taken {
				continue // a name kept twice in one registry (a merge, a hand edit): the first counts
			}
			if info := tasksyntax.ListInfoOf(l, ref); l.Owner.Personal() || tk.CanSeeList(user, info) {
				out[ref] = info
			}
		}
	}
	if own != nil {
		for _, ref := range own.MineUnassigned {
			if l, ok := tasksyntax.ResolveList(ref, out); ok && tk.OffersMineUnassigned(l) {
				l.MineUnassigned = true
				out[l.Ref] = l
			}
		}
	}
	return out, whole
}

// ListOnPage: the list an embed's list=<address> shows on page: a plain
// name is the list of the page's space (ListsOwnerAt), so a page shows everyone
// who reads it the same list; off any page (page "") the main space's.
func (tk *Tasks) ListOnPage(ref, page string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, bool) {
	if page == "" {
		return tasksyntax.ResolveList(ref, lists)
	}
	return tasksyntax.ResolveListIn(ref, tk.ListsOwnerAt(page), lists)
}

// ListRefsOn: the addresses of lists as page writes them (ListRefOn): a
// list of the page's space by its name alone, the main space's from another
// space's page main/<name>; sorted. What the editor offers for an embed's
// list= on that page, so that what it writes shows the list picked.
func (tk *Tasks) ListRefsOn(page string, lists map[string]tasksyntax.ListInfo) []string {
	home := tk.ListsOwnerAt(page)
	refs := make([]string, 0, len(lists))
	for _, l := range lists {
		refs = append(refs, tasksyntax.ListRefOn(l.Owner, l.Name, home))
	}
	slices.Sort(refs)
	return refs
}

// ListHomeOf: the space a plain list name is read in on page, as an
// address names it (ListSpace: main, private, a space's name): what the
// browser reads its embeds' filter words in.
func (tk *Tasks) ListHomeOf(page string) string { return tasksyntax.ListSpace(tk.ListsOwnerAt(page)) }

// InboxOwner: whose files hold the tasks of user's Inbox, and whose
// registry their pins and the settings, tabs and order of their own views:
// their own. One with no private folder (Zonewiki, a visitor, a nameless
// asker) has none of these: the shared owner, which no write puts a task
// in no list of (inboxRefused), nor anything of one user's
// (OwnRegistryRefused).
func (tk *Tasks) InboxOwner(user access.Asker) access.Owner {
	if tk.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner()
}

// ListOwner: whose a task user puts in the list ref would be, as a
// write's "list" names it (listWritten, applyList's reading: for a new
// task, fresh, a space's general not made yet too): the Inbox's ("" too)
// their own; false where ref names no list they see, or the Inbox of one
// who has none (inboxRefused). For what depends on where its texts are
// kept (their links' space); whether user may put a task there is the
// write's to ask.
func (tk *Tasks) ListOwner(user access.Asker, ref string, fresh bool) (access.Owner, bool) {
	l, ok := tk.listWritten(user, ref, fresh)
	if !ok || l.Name == "" && tk.inboxRefused(user) != nil {
		return access.Owner{}, false
	}
	return l.Owner, true
}

// listWritten: the list a write's list ref (cleaned here) puts a task of
// user's in: for the Inbox ("" too) no name and their InboxOwner, else
// the list writtenList names (fresh: a new task's), false where that is
// none or one they don't see.
func (tk *Tasks) listWritten(user access.Asker, ref string, fresh bool) (tasksyntax.ListInfo, bool) {
	ref = tasksyntax.CleanList(ref)
	lists := tk.TaskLists(user)
	if ref == "" || tasksyntax.IsInbox(ref, lists) {
		return tasksyntax.ListInfo{Owner: tk.InboxOwner(user)}, true
	}
	l, ok := tk.writtenList(user, ref, lists, fresh)
	if !ok || !tk.CanSeeList(user, l) {
		return tasksyntax.ListInfo{}, false
	}
	return l, true
}

// inboxRefused: why user has no Inbox, pins nor My tasks of their own to
// write, if not: one with no private folder (InboxOwner's shared owner,
// whose Inbox, pins and settings are no one's), or one whose connection
// wasn't given it (LacksPrivate), refused as every task write refuses it
// the place (MayPutAt): a refusal, not a viewer's ReadOnly.
func (tk *Tasks) inboxRefused(user access.Asker) error {
	switch {
	case tk.PrivateFolder(user) == "":
		return refusal.Refuse(MsgTaskNoInbox)
	case tk.LacksPrivate(user):
		return tk.PrivateRefused(user)
	}
	return nil
}

// intoInbox: t put in user's Inbox: in no list, theirs, and no one's to do;
// refused, t as it was, for one who has none (inboxRefused).
func (tk *Tasks) intoInbox(user access.Asker, t *access.Task) error {
	if err := tk.inboxRefused(user); err != nil {
		return err
	}
	t.List, t.Owner, t.Assignee = "", tk.InboxOwner(user), ""
	return nil
}

// errRegistryUnchanged: what a change of ChangeRegistry answers when it
// changes nothing: no write and no commit, and nil to the caller.
var errRegistryUnchanged = errors.New("registry unchanged")

// changeRegistry: owner's registry, read strictly under the lock (one that
// can't be read refuses), changed by change (its error refuses;
// errRegistryUnchanged writes nothing), written and committed by user with
// words.
func (tk *Tasks) changeRegistry(user access.Asker, owner access.Owner, words commitwords.Subject, change func(*taskfiles.Registry) error) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	return tk.changeRegistryLocked(user, owner, words, change)
}

// changeRegistryLocked: ChangeRegistry, under the task files' lock its
// caller holds.
func (tk *Tasks) changeRegistryLocked(user access.Asker, owner access.Owner, words commitwords.Subject, change func(*taskfiles.Registry) error) error {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	if err := change(reg); err != nil {
		if errors.Is(err, errRegistryUnchanged) {
			return nil
		}
		return err
	}
	path, err := tk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return tk.commitLists(user, words, path)
}

// ---- operations ----

// ListUnread: why the lists of the space ref names (a plain name's: the
// main space) can't be read, so that ref, which no list has, may be one of
// them; nil where they can, and where user doesn't see that space's lists:
// to them its names are as those of a space that isn't there.
func (tk *Tasks) ListUnread(user access.Asker, ref string) error {
	at, _, ok := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), taskmodel.UserOwner(user.Name))
	if !ok || !slices.Contains(tk.TaskFiles.Owners(user), at) || !at.Personal() && !tk.SeesTasksAt(user, tk.OwnerPlace(at)) {
		return nil
	}
	_, err := tk.TaskFiles.ReadListsStrict(at)
	return err
}

// ListsUnread: why some lists of user's are missing from those they see: a
// registry of a place of theirs that can't be read; nil where all can.
func (tk *Tasks) ListsUnread(user access.Asker) error {
	for _, o := range tk.TaskFiles.Owners(user) {
		if _, err := tk.TaskFiles.ReadListsStrict(o); err != nil {
			return err
		}
	}
	return nil
}

// noList: what a write to the list ref, which user sees none of, is
// refused with: that there is no such list, or ErrCorrupt where it can't be
// told (ListUnread).
func (tk *Tasks) noList(user access.Asker, ref string) error {
	if err := tk.ListUnread(user, ref); err != nil {
		return err
	}
	return refusal.RefuseAs(refusal.RefusedNotFound, shared.MsgNoList, tasksyntax.CleanList(ref))
}

// listForWrite: the list ref names for user, which they may change; none is
// refused by noList.
func (tk *Tasks) listForWrite(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return tasksyntax.ListInfo{}, err
	}
	l, ok := tasksyntax.ResolveList(ref, lists)
	if !ok || !tk.CanSeeList(user, l) {
		return tasksyntax.ListInfo{}, tk.noList(user, ref)
	}
	return l, tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner))
}

// listForManage: the list ref names for user, which they may rename,
// delete and set (CanManageList): its owners and its space's owners, for a
// shared list.
func (tk *Tasks) listForManage(user access.Asker, ref string, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, error) {
	l, err := tk.listForWrite(user, ref, lists)
	if err != nil {
		return l, err
	}
	if !tk.CanManageList(user, l) {
		return tasksyntax.ListInfo{}, refusal.RefuseSaid(refusal.RefusedReadOnly, tasksyntax.NotOwnerMsg(l))
	}
	return l, nil
}

// listFilesApart: of the files a list's op wrote (paths), those of
// user's commit, of the place of owner (the list's), and the others by
// place (RepointedApart), for Zonewiki's landings after it (LandApart):
// the pins in users' own registries (the actor's, those a rename takes
// along or a delete drops), the pages of other places a rename rewrites.
func (tk *Tasks) listFilesApart(user access.Asker, owner access.Owner, paths []string) (mine []string, theirs []shared.PlaceFiles) {
	return tk.RepointedApart(user, []place.Place{tk.OwnerPlace(owner)}, nil, tasksyntax.NonEmpty(paths))
}

// commitLists lands what a list operation wrote, by user, under the task
// files' lock the caller holds: its registries, pending until then
// (WriteListsOf), in one version (CommitFilesLocked); its error as
// listsLanded tells it.
func (tk *Tasks) commitLists(user access.Asker, message commitwords.Subject, paths []string) error {
	paths = tasksyntax.NonEmpty(paths)
	if len(paths) == 0 {
		return nil
	}
	return listsLanded(tk.TaskFiles.CommitFilesLocked(user, message, false, paths...))
}

// cleanGroup: the space a list is to be of, as it is named ("dev" or "@dev";
// "" or "everyone", NoGroupsWord: none, a shared list), or why that can't
// be: a space's list is its members', so it is one of a space user is in
// (SpacesFor, a group's or a made one), or a list they would no longer
// see. A space user isn't in and one there is not are refused in the same
// words: the refusal tells no one which spaces there are. Who may reopen a
// closed one is told it is closed (WriteRefused), and refused though it is
// open again by now: "" without an error would be the main space.
func (tk *Tasks) cleanGroup(user access.Asker, text string) (string, error) {
	g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "@")
	at, ok := tk.GroupPlace(g)
	switch {
	case g == "" || g == people.NoGroupsWord:
		return "", nil
	case strings.HasPrefix(g, tasksyntax.NoSpaceMark):
		return "", refusal.Refuse(msgListGroupNotMember, strings.TrimPrefix(g, tasksyntax.NoSpaceMark))
	case !place.GroupNameRE.MatchString(g):
		return "", refusal.Refuse(msgListGroupUnknown, g)
	case ok && tk.MayRestore(user, at):
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, tk.WriteRefused(user, at))
	case !ok || !tk.Sees(at, user):
		return "", refusal.Refuse(msgListGroupNotMember, g)
	}
	return g, nil
}

// ListSpaceOwner: whose lists the word word of a list's address names
// (ListAddress.Space, "" read as where there is no page: the main space;
// "main", "private" user's own, "private/<space>" one of their private
// spaces, a made space's name), and whether user
// sees the tasks kept there (SeesTasksAt). False alike for a word that
// names no space, a space they aren't in and one their connection wasn't
// given, so what says so tells nothing of which spaces there are.
func (tk *Tasks) ListSpaceOwner(user access.Asker, word string) (access.Owner, bool) {
	if strings.Contains(word, "/") && tasksyntax.ParseListAddress(word+"/x").Space != word {
		return access.Owner{}, false
	}
	owner, _, ok := tasksyntax.AddressedList(word+"/x", taskmodel.SharedOwner(), tk.InboxOwner(user))
	if word == "" {
		owner, ok = taskmodel.SharedOwner(), true
	}
	return owner, ok && tk.SeesTasksAt(user, tk.OwnerPlace(owner))
}

// newListAsked: the name and the place of the list user asks to make
// (CreateListOp's name, private and group), refused where it won't do.
func (tk *Tasks) newListAsked(user access.Asker, name string, private bool, group string) (list string, owner access.Owner, err error) {
	if err := tk.MayWriteTasks(user); err != nil {
		return "", owner, err
	}
	if list, err = tasksyntax.CheckListName(name); err != nil {
		return "", owner, err
	}
	if owner, err = tk.newListOwner(user, private, group); err != nil {
		return "", owner, err
	}
	if err := tk.MayPutAt(user, owner); err != nil {
		return "", owner, err
	}
	return list, owner, nil
}

// broughtNameRefused: why a list called name can't be brought to a shared
// place by Who sees… or Make shared…: its name has a lock
// (mdtext.HasLockSign), from before that was refused, and would read as
// private to those who see it there.
func broughtNameRefused(name string) error {
	if mdtext.HasLockSign(name) {
		return refusal.Refuse(msgListLockMove, name)
	}
	return nil
}

// newListOwner: whose a new list is, or one moved (listPlaceFor), by CreateListOp's private and group:
// the main space's, a made space's (cleanGroup), user's own, or with
// private and group, user's private space of that name, which their
// connection was given and whose file is there (ListSpaceOwner): any
// other name, theirs or not, is refused alike, so what says so tells
// nothing of another's spaces, and the list is never made among their own
// instead.
func (tk *Tasks) newListOwner(user access.Asker, private bool, group string) (access.Owner, error) {
	if !private {
		g, err := tk.cleanGroup(user, group)
		if err != nil || g == "" {
			return taskmodel.SharedOwner(), err
		}
		return taskmodel.SpaceOwner(g), nil
	}
	space := strings.ToLower(strings.TrimSpace(group))
	switch {
	case tk.PrivateFolder(user) == "":
		return taskmodel.SharedOwner(), refusal.Refuse(msgListPrivateNameless)
	case tk.LacksPrivate(user):
		return taskmodel.SharedOwner(), tk.PrivateRefused(user)
	case space == "":
		return taskmodel.UserOwner(user.Name), nil
	}
	owner, ok := tk.ListSpaceOwner(user, tasksyntax.AddressPrivate+"/"+space)
	if _, kept := owner.Space(); !ok || !kept {
		return taskmodel.SharedOwner(), refusal.Refuse(msgListNoPrivateSpace, strings.TrimSpace(group))
	}
	return owner, nil
}

// newListRegistry: the registry of owner the new list called list goes
// into, read under the task files' lock, which the caller holds; refused
// where a list of that space has the name (tasksyntax.RegTaken), which user sees, as
// they may put a list there (MayPutAt): a list of a space they aren't in
// leaves every name free.
func (tk *Tasks) newListRegistry(user access.Asker, list string, owner access.Owner) (*taskfiles.Registry, error) {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return nil, err
	}
	if tasksyntax.RegTaken(reg, list) {
		return nil, refusal.RefuseAs(refusal.RefusedExists, msgListExists, list)
	}
	return reg, nil
}

// CheckNewList: why CreateListOp of the same name, private and group would
// be refused, nil when it would make the list; nothing is written. New
// list…'s dialog says its refusal again from it, of the name alone.
func (tk *Tasks) CheckNewList(user access.Asker, name string, private bool, group string) error {
	list, owner, err := tk.newListAsked(user, name, private, group)
	if err != nil {
		return err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	_, err = tk.newListRegistry(user, list, owner)
	return err
}

// NewListAt: the list the address ref names where no list has it, read on
// page ("": where there is no page, the main space's for a plain name), as
// CreateListOp takes it: its name, and private or the made space whose it
// is (NewListPlace: private and the name for one of user's private spaces); false where user may not make it (CheckNewList: they aren't in that
// space, don't write there, the name is refused or taken), which answers a
// space they aren't in as one there isn't.
func (tk *Tasks) NewListAt(user access.Asker, ref, page string) (name string, private bool, space string, ok bool) {
	home := taskmodel.SharedOwner()
	if page != "" {
		home = tk.ListsOwnerAt(page)
	}
	own := tk.InboxOwner(user)
	owner, name, named := tasksyntax.AddressedList(ref, home, own)
	whose, _ := owner.User()
	mine, _ := own.User()
	if !named || owner.Personal() && (!own.Personal() || whose != mine) {
		return "", false, "", false
	}
	private, space = tasksyntax.NewListPlace(owner)
	return name, private, space, tk.CheckNewList(user, name, private, space) == nil
}

// NewListPrivateSpaces: user's private spaces besides the personal one
// where they may make a list (New list…'s For), each its name and its
// label (MarkLabel), asked as CreateListOp asks (newListOwner: their own,
// their connection given Private, its file there and read; MayPutAt).
func (tk *Tasks) NewListPrivateSpaces(user access.Asker) []access.Choice {
	var out []access.Choice
	for _, sp := range tk.PrivateSpaces(user) {
		if owner, err := tk.newListOwner(user, true, sp.Name); err == nil && tk.MayPutAt(user, owner) == nil {
			out = append(out, access.Choice{Value: sp.Name, Label: tk.MarkLabel(tk.OwnerPlace(owner), user)})
		}
	}
	return out
}

// CreateListOp makes a list called name, shared or (private) user's own,
// or (private and group) one of their private spaces' (newListOwner);
// returns its address (ListRef). A name of a list they see is refused. pin:
// the new list is pinned for user, last (it would else be out of sight
// under More): in the same commit where the pin is in the list's own
// registry, else in Zonewiki's commit right after (listFilesApart). shown:
// the lists with a line in user's sidebar, maybe none, which only the web
// knows: pinned with it while no pin counts; without it the new list isn't
// pinned then, as the others' lines would go (newListPinned). group: a group user is in whose list it
// is (cleanGroup; "": a shared list, for everyone), kept in its folder.
func (tk *Tasks) CreateListOp(ph shared.PagesHeld, user access.Asker, name string, private, pin bool, group string, suffix commitwords.Subject, shown ...[]string) (string, error) {
	if err := tk.CheckHeld(ph, "CreateListOp"); err != nil {
		return "", err
	}
	list, owner, err := tk.newListAsked(user, name, private, group)
	if err != nil {
		return "", err
	}
	// The pin is kept with the user's own lists: none for an asker who has
	// none, or whom they aren't there for (inboxRefused).
	pin = pin && tk.inboxRefused(user) == nil
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	reg, err := tk.newListRegistry(user, list, owner)
	if err != nil {
		return "", err
	}
	made := tasksyntax.NewListEntry(list)
	made.Owner = owner
	// A shared or group's list belongs to who made it.
	if !owner.Personal() && tk.PrivateFolder(user) != "" {
		made.SetOwners([]string{user.Name})
	}
	reg.Lists = append(reg.Lists, made)
	pins := tk.newListPinned(user, owner, list, reg, pin, shown)
	path, err := tk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return "", err
	}
	paths := path
	if pins != reg {
		if path, err = tk.TaskFiles.WriteListsLocked(user, tk.InboxOwner(user), pins); err != nil {
			return "", err
		}
		paths = append(paths, path...)
	}
	mine, theirs := tk.listFilesApart(user, owner, paths)
	ref := tasksyntax.ListRef(owner, list)
	err = tk.commitLists(user, commitwords.ListCreated.Say(list)+suffix, mine)
	if err != nil && !pagefiles.WrittenAnyway(err) {
		return ref, err // refused, nothing saved: the pin goes with the list
	}
	// Who followed a list of this name taken away since by hand, or by a start
	// (a move killed there), didn't ask for this one.
	tk.listFollowsMoved(owner, list, taskmodel.SharedOwner(), "")
	// The list is made (its commit may have failed): so is its pin.
	return ref, errors.Join(err, tk.LandApart(ph, user, commitwords.NewListPinned.Say(), shared.PinsApart(theirs), nil))
}

// newListPinned: CreateListOp's registry that holds user's pins, with the
// new list list of owner pinned where pin: the user's registry, which is
// reg, the list's own, unless the list is shared. While no pin counts the lists
// of shown are pinned with it (pinsBegun); without shown, or where that can't
// be told, the user's registry unreadable too, the list is made and not pinned.
// Under TaskFiles' lock.
func (tk *Tasks) newListPinned(user access.Asker, owner access.Owner, list string, reg *taskfiles.Registry, pin bool, shown [][]string) *taskfiles.Registry {
	if !pin {
		return reg
	}
	pins := reg
	if tk.InboxOwner(user) != owner {
		var err error
		if pins, err = tk.TaskFiles.ReadListsStrict(tk.InboxOwner(user)); err != nil {
			return reg
		}
	}
	begun := pins.Pinned
	if len(shown) > 0 {
		var err error
		if begun, _, err = tk.pinsBegun(user, pins, slices.Concat(shown...)); err != nil {
			return reg
		}
	} else if !slices.ContainsFunc(begun, func(ref string) bool { return tk.pinCounts(user.Name, ref) }) {
		return reg
	}
	pins.Pinned = append(begun, tasksyntax.ListRef(owner, list))
	return pins
}

// pinCounts: the pin ref in the registry of the user of that name is of a list
// that is there, in a place they are in: asked of the user, whatever a
// connection of theirs was given, and to know that alone, as no answer says it.
func (tk *Tasks) pinCounts(name, ref string) bool {
	owner, list, ok := tasksyntax.AddressedList(ref, taskmodel.SharedOwner(), taskmodel.UserOwner(name))
	members, listed := tk.Members(tk.OwnerPlace(owner))
	return ok && listed && members.UserIn(tk.Settings(), name) && tk.TaskFiles.ReadLists(owner).Find(list) != nil
}

// GeneralFor: the list "general" of the place owner (the main space's, a
// space's), where a task of that place goes that loses its list (with
// users), and whether there is one there or can be: every place but a
// user's own has its own, whatever other places have, so a space's task
// never goes to another place's general. A user's own place has none: their tasks go to their
// Inbox. A list of the place whose name looks like general (tasksyntax.RegLike) is
// that list, as its name would be taken for it.
func (tk *Tasks) GeneralFor(owner access.Owner) (tasksyntax.ListInfo, bool) {
	if owner.Personal() {
		return tasksyntax.ListInfo{}, false
	}
	name := tasksyntax.GeneralListName
	if l := tasksyntax.RegLike(tk.TaskFiles.ReadLists(owner), tasksyntax.GeneralListName); l != nil {
		name = l.Name
	}
	return tasksyntax.ListInfo{Ref: tasksyntax.ListRef(owner, name), Name: name, Owner: owner}, true
}

// EnsureGeneralLocked: the list "general" of the place owner, made when
// it has none, nor one whose name looks the same (tasksyntax.GeneralIn); refused for
// a user's own place, which has none. Where a task of that place goes that loses its
// list. Returns the registry's path when it was written, "" when it wasn't.
func (tk *Tasks) EnsureGeneralLocked(owner access.Owner) (string, error) {
	reg, err := tk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return "", err
	}
	if _, made := tasksyntax.GeneralIn(reg); !made {
		return "", nil
	}
	if owner.Personal() {
		return "", ErrListsChanged
	}
	paths, err := tk.TaskFiles.WriteListsOf(owner, reg)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return tk.TaskFiles.ListsPath(owner), nil
}

// SetListSettingsOp changes the settings of the list user names ref: set
// maps a setting (ListSettingKeys) to its value, "" taking it out.
func (tk *Tasks) SetListSettingsOp(user access.Asker, ref string, set map[string]string) error {
	set, err := tasksyntax.CheckEmbedSettings(set, tasksyntax.ListSettingKeys)
	if err != nil {
		return err
	}
	return tk.changeListEntry(user, ref, commitwords.ListSettingsChanged, func(_ tasksyntax.ListInfo, entry *taskfiles.List) error {
		for k, v := range set {
			if v == "" {
				delete(entry.Settings, k)
			} else {
				entry.Settings[k] = v
			}
		}
		return nil
	})
}

// changeListEntry: change made to the registry entry of the list user
// names ref, which they must be able to manage (listForManage), written
// and committed by user in words of the list's name; under the task files'
// lock, from a strict read of the list's registry: one that can't be read
// refuses (never an empty registry written over it), an entry gone since
// is msgListsChanged (never one added). change answering
// errRegistryUnchanged writes nothing.
func (tk *Tasks) changeListEntry(user access.Asker, ref string, words commitwords.Word, change func(tasksyntax.ListInfo, *taskfiles.List) error) error {
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	l, err := tk.listForManage(user, ref, tk.TaskLists(user))
	if err != nil {
		return err
	}
	return tk.changeRegistryLocked(user, l.Owner, words.Say(l.Name), func(reg *taskfiles.Registry) error {
		entry := reg.Find(l.Name)
		if entry == nil {
			return ErrListsChanged
		}
		return change(l, entry)
	})
}

// ErrListsChanged: a list operation refused as the lists changed since they
// were read, nothing written: a door tells it apart with errors.Is, as its
// dialog can't tell it from the names.
//
//zone:door
var ErrListsChanged = refusal.RefuseAs(refusal.RefusedConflict, msgListsChanged)

// ErrListMoveInPart: a list's move across stores that stopped, the list in
// both places (taskfiles.InBoth's kind).
var ErrListMoveInPart = errors.New("the list is in both places")

// listsLanded: the error of the landing of a list op's registries,
// pending till then (CommitFilesLocked), as its user is told: placed
// and not committed (storage.ErrNotCommitted, ErrTakeBack too) is
// NotCommitted; refused before anything was placed (ErrChanged, ErrBusy,
// a step before placing), the registries are dropped at Unlock and
// nothing is saved: never NotCommitted. ErrChanged (a hand edit since
// the read) is msgListsChanged's refusal, read again; a refusal, a
// WriteError (its words and whether written) and ErrTakeBack (placed,
// taken back in part) are themselves; any other (a full disk) is a
// change not made (a WriteError not written: MsgListsNotSaved),
// never the store's text, which may name a path on the server.
func listsLanded(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, storage.ErrNotCommitted):
		return pagefiles.NotCommitted(err)
	case errors.Is(err, storage.ErrChanged):
		oplog.Logf("lists' landing refused: %v", err)
		return ErrListsChanged
	}
	var said *pagefiles.WriteError
	if _, refused := refusal.RefusalOf(err); refused || errors.As(err, &said) || errors.Is(err, storage.ErrTakeBack) {
		return err // its own words, and whether it was written, kept
	}
	return pagefiles.WriteFailed(shared.MsgListsNotSaved.With().String(), err)
}
