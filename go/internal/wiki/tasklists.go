// Task lists: a list is a place a task is in, kept in a registry beside the
// task files (lists.json; package taskfiles) in the folder of the list's
// space: the main space's lists in _tasks/, a user's own in
// spaces/~<user>/_tasks/, a made space's in spaces/<name>/_tasks/. A task
// names its list (Task.List), and its file says which registry that name
// is in, so a task is seen by whoever is in its list's space (OwnerPlace).
// Here: the lists a user sees, their pins, and the operations on lists
// (make, rename, delete, share, pin, settings), which the routes and the
// MCP tools share.

package wiki

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"

	"golang.org/x/text/unicode/norm"
)

// sharedWord: a word no space or group may be called, which once named the
// main space's lists beside a user's own of the same name: a list's address
// that holds it is no space's.
const sharedWord = "shared"

// GeneralListName: the shared list that takes a shared task that loses its
// list (with users a shared task is always in one): one in no list at start
// (FileInGeneral), a deleted list's when no other is named, a restored task
// whose list is gone. Made when first needed.
const GeneralListName = "general"

// ListInfo: a list as one user sees it.
type ListInfo struct {
	Ref     string      // its address where there is no page (ListRef): todo, private/todo, dev/todo
	Name    string      // as its registry has it
	Owner   Owner       // whose it is, its place (OwnerPlace): everyone's, a user's private list, a group's
	Params  TasksParams // its settings as an embed's params, with list=<Ref>
	NoShare bool        // left out in sharing mode
	Owners  []string    // a shared or group's list's owners (CanManageList); none: a list from before owners, and a general (listInfo)
}

// Private: only its owner sees the list and the tasks in it.
func (l ListInfo) Private() bool { return l.Owner.Personal() }

// Group: the group whose list it is (its members see it), "" for any other.
func (l ListInfo) Group() string {
	g, _ := l.Owner.Group()
	return g
}

// LeftOut: the list's tasks are left out of My tasks (its setting home=off):
// a catalogue, a someday list. It counts for a list that is its user's own
// (a private one; without users any): a shared task is in My tasks by its
// assignee.
func (l ListInfo) LeftOut() bool { return strings.EqualFold(l.Params.Get("home"), "off") }

// ListSettingKeys: what List settings… sets on a list (the registry's
// keys), in the order they are kept.
var ListSettingKeys = []string{"view", "group", "limit", "labels", "new", "keep", "noshare", "home"}

// listInfo: a registry's list as the user who names it ref sees it. A
// general's owners are none, whatever its entry says (an older Zonewiki
// gave one the owners of a list deleted into it): it holds the tasks of
// whoever's list goes or comes back, so it is its space's owners' alone,
// to manage (CanManageList) and in what a refusal names (notOwnerMsg).
func listInfo(l *taskfiles.List, ref string) ListInfo {
	owners := l.Owners()
	if l.Name == GeneralListName {
		owners = nil
	}
	args := []string{"list=" + ref}
	for _, k := range taskfiles.ListSettings {
		if v := l.Settings[k]; v != "" && k != "noshare" && len(strings.Fields(v)) == 1 {
			args = append(args, k+"="+v)
		}
	}
	return ListInfo{Ref: ref, Name: l.Name, Owner: l.Owner, Params: ParseTasksParams(strings.Join(args, " ")),
		NoShare: IsTrue(l.Settings["noshare"]), Owners: owners}
}

// listRegistries: the registries user reads, those of the owners whose
// task files they read (Store.Owners, which the access code tells the
// store): the shared one (empty for who isn't in the main space), with
// users their own (nil without, and for a connection that wasn't given
// it), and those of the groups they are in. A visitor sees no list.
func (wk *Wiki) listRegistries(user Asker) (shared, own *taskfiles.Registry, groups []*taskfiles.Registry) {
	shared = &taskfiles.Registry{}
	if user.Name == Visitor {
		return shared, nil, nil
	}
	for _, o := range wk.TaskFiles.Owners(user) {
		switch {
		case o.Shared():
			shared = wk.TaskFiles.ReadLists(o)
		case o.Personal():
			own = wk.TaskFiles.ReadLists(o)
		default:
			groups = append(groups, wk.TaskFiles.ReadLists(o))
		}
	}
	return shared, own, groups
}

// TaskLists: the lists user sees, by their addresses where there is no
// page (ListInfo.Ref, ListRef): the main space's by name, their own as
// private/<name>, a space's as <space>/<name>. A name is one list's in its
// space (regTaken), so an address is one list's.
func (wk *Wiki) TaskLists(user Asker) map[string]ListInfo {
	shared, own, groups := wk.listRegistries(user)
	out := map[string]ListInfo{}
	regs := append(groups, shared)
	if own != nil {
		regs = append(regs, own)
	}
	for _, reg := range regs {
		for _, l := range reg.Lists {
			ref := ListRef(l.Owner, l.Name)
			if _, taken := out[ref]; taken {
				continue // a name kept twice in one registry (a merge, a hand edit): the first counts
			}
			if info := listInfo(l, ref); l.Owner.Personal() || wk.CanSeeList(user, info) {
				out[ref] = info
			}
		}
	}
	return out
}

// spaceListNames: the names of every space's lists, and whose (each
// space's owner in the task store that has a list of that name, as a name
// is one list's in its space only): what a commit message names only to
// who sees that space's tasks (HideNames). The main space's lists
// (SharedOwner), and every made space's with a folder (madeSpacesOnDisk),
// whether or not it has a file and whatever the groups are called: a list
// is the space's, whoever its members are.
// Kept as read (spaceLists) for as long as the spaces' folders are the
// same ones and the look at the files it was read from is the same
// (spaceListsLook): spaces/ is listed, but no registry read again while
// nothing changed. The folders are listed, not told by spaces/'s time: a
// folder made within one tick of the file system's clock, or while the
// names were read, would otherwise be missed for good.
func (wk *Wiki) spaceListNames() map[string][]Owner {
	if wk.Settings().Users == nil {
		return nil
	}
	spaces := wk.madeSpacesOnDisk()
	if b := wk.spaceLists.Load(); b != nil && slices.Equal(b.spaces, spaces) && b.look == wk.spaceListsLook(spaces) {
		return b.names
	}
	b := &spaceListBook{spaces: spaces, look: wk.spaceListsLook(spaces), names: map[string][]Owner{}}
	for _, owner := range spaceListOwners(spaces) {
		for _, l := range wk.TaskFiles.ReadLists(owner).Lists {
			b.names[l.Name] = append(b.names[l.Name], owner)
		}
	}
	wk.spaceLists.Store(b)
	return b.names
}

// spaceListOwners: the owners in the task store of the main space and of
// the made spaces spaces, whose registries spaceListNames reads.
func spaceListOwners(spaces []string) []Owner {
	owners := []Owner{taskmodel.SharedOwner}
	for _, name := range spaces {
		owners = append(owners, taskmodel.SpaceOwner(name))
	}
	return owners
}

// spaceListBook: the spaces' lists by name (spaceListNames), the
// spaces they were read from, and the look at their files taken before
// they were read, so that a change while they were read makes the next
// call read them again.
type spaceListBook struct {
	spaces []string
	look   string
	names  map[string][]Owner
}

// spaceListsLook: a word that is another one when the spaces' lists may
// have changed: spaces/ itself, the main space's registry and each of
// spaces' by its time and size (a change by hand too), and the task
// store's count of its own writes to them (Word: two within one tick of
// the file system's clock). A look at each file, not a read.
func (wk *Wiki) spaceListsLook(spaces []string) string {
	var b strings.Builder
	add := func(st os.FileInfo) {
		if st != nil {
			b.WriteString(strconv.FormatInt(st.ModTime().UnixNano(), 36) + ":" + strconv.FormatInt(st.Size(), 36))
		}
		b.WriteByte(' ')
	}
	add(wk.spacesFolderStat())
	var places []taskfiles.Place
	for _, owner := range spaceListOwners(spaces) {
		st, _ := os.Stat(wk.TaskFiles.ListsPath(owner))
		add(st)
		places = append(places, taskfiles.Place{Owner: owner})
	}
	return b.String() + wk.TaskFiles.Word(taskfiles.Everyone, places)
}

// ResolveList: the list the address ref names among lists where there is
// no page (the Tasks page, the API, a tool, a pin): a plain name is the
// main space's (ResolveListIn).
func ResolveList(ref string, lists map[string]ListInfo) (ListInfo, bool) {
	return ResolveListIn(ref, taskmodel.SharedOwner, lists)
}

// ResolveListIn: the list the address ref names among lists, read in the
// space home: a plain name is home's list of that name and never another
// space's, whatever other lists there are. A list of a space the user isn't
// in is none of lists, so its address names nothing, as a name no list has.
func ResolveListIn(ref string, home Owner, lists map[string]ListInfo) (ListInfo, bool) {
	l, ok := lists[ListRefIn(ref, home)]
	return l, ok
}

// ListOnPage: the list an embed's list=<address> shows on page: a plain
// name is the list of the page's space (listsHome), so a page shows everyone
// who reads it the same list; off any page (page "") the main space's.
func (wk *Wiki) ListOnPage(ref, page string, lists map[string]ListInfo) (ListInfo, bool) {
	if page == "" {
		return ResolveList(ref, lists)
	}
	return ResolveListIn(ref, wk.listsHome(page), lists)
}

// listsHome: whose lists a plain name means on page (Place.listsOwner):
// its space's.
func (wk *Wiki) listsHome(page string) Owner { return wk.PlaceOf(page).listsOwner() }

// ListRefsOn: the addresses of lists as page writes them (ListRefOn): a
// list of the page's space by its name alone, the main space's from another
// space's page main/<name>; sorted. What the editor offers for an embed's
// list= on that page, so that what it writes shows the list picked.
func (wk *Wiki) ListRefsOn(page string, lists map[string]ListInfo) []string {
	home := wk.listsHome(page)
	refs := make([]string, 0, len(lists))
	for _, l := range lists {
		refs = append(refs, ListRefOn(l.Owner, l.Name, home))
	}
	slices.Sort(refs)
	return refs
}

// ListHomeOf: the space a plain list name is read in on page, as an
// address names it (ListSpace: main, private, a space's name): what the
// browser reads its embeds' filter words in.
func (wk *Wiki) ListHomeOf(page string) string { return ListSpace(wk.listsHome(page)) }

// TaskListRef: the address of the list a task is in (ListRef), among the
// lists the user sees; "" for none, and for a list they don't see.
func TaskListRef(t *Task, lists map[string]ListInfo) string {
	if t.List == "" {
		return ""
	}
	ref := ListRef(t.Owner, t.List)
	if l, ok := lists[ref]; ok && l.Owner == t.Owner {
		return ref
	}
	return ""
}

// InboxRef: what names the Inbox where a list is named: the tasks in no
// list (/tasks?list=inbox, [[tasks: list=inbox]], the filter word
// list:inbox). With users those are each user's own, private: a new task
// goes there unless it is made in a list or names one, and a shared task is
// always in a list. Without users they are the wiki's. No list is called so
// (checkListName). "none" names them too.
const InboxRef = "inbox"

// IsInbox: ref names the Inbox: "inbox" or "none", but for a user who sees
// a list of that name (one made before the name was kept).
func IsInbox(ref string, lists map[string]ListInfo) bool {
	if r := CleanList(ref); r != InboxRef && r != "none" {
		return false
	}
	_, ok := ResolveList(ref, lists)
	return !ok
}

// InboxOwner: whose files hold the tasks of user's Inbox: their own with
// users, the shared ones without.
func (wk *Wiki) InboxOwner(user Asker) Owner {
	if wk.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// InScope: a task belongs to a view: scope is a list's address (its tasks,
// read where there is no page), several joined by "|" (any of theirs),
// "inbox" for the tasks in no list (IsInbox), or "" for every task.
func InScope(t *Task, scope string, lists map[string]ListInfo) bool {
	if scope == "" {
		return true
	}
	if IsInbox(scope, lists) {
		return t.List == ""
	}
	ref := TaskListRef(t, lists)
	return ref != "" && slices.ContainsFunc(strings.Split(scope, "|"), func(s string) bool { return ListRefIn(s, taskmodel.SharedOwner) == ref })
}

// PinnedLists: the lists user pinned, in order: the pills of their list
// switcher, and nothing else. A user's pins are their own (their registry;
// none until they pin one); without users the wiki's (the shared registry).
func (wk *Wiki) PinnedLists(user Asker, lists map[string]ListInfo) []ListInfo {
	owner := wk.pinOwner(user)
	if owner.Shared() && wk.Settings().Users != nil || wk.LacksPrivate(user) {
		return nil
	}
	var out []ListInfo
	seen := map[string]bool{}
	for _, ref := range wk.TaskFiles.ReadLists(owner).Pinned {
		if l, ok := ResolveList(ref, lists); ok && !seen[l.Ref] {
			seen[l.Ref] = true
			out = append(out, l)
		}
	}
	return out
}

// ---- My tasks ----

// MineScope: the scope of My tasks (MineFilter), as paramsScope and
// queryScope give it. No list's ref: a name has no "|".
const MineScope = "|mine"

// MineAssigns: tasks can be assigned to user, so assignment counts in their
// My tasks. Not without users, nor for one no task can be given to (a
// viewer): there no task is anyone's.
func (wk *Wiki) MineAssigns(user Asker) bool {
	s := wk.Settings()
	return s.Users != nil && s.Assignable(user.Name)
}

// MineFilter: My tasks, the home view the Tasks links open and count: what
// is user's. A task of their own (a private one: in their Inbox or a
// private list) unless its list is left out (ListInfo.LeftOut), and a
// shared task assigned to them, wherever it is. An unassigned shared task
// is its list's, not anyone's. Where no task can be assigned (without
// users; a viewer: MineAssigns) every list is the user's own: every task
// but those of a list left out. The browser has the same rule
// (TasksCore.inMine; go/testdata/mine_cases.json runs through both).
func (wk *Wiki) MineFilter(user Asker, lists map[string]ListInfo) func(*Task) bool {
	assigns := wk.MineAssigns(user)
	return func(t *Task) bool {
		ref := TaskListRef(t, lists)
		return InMine(t, ref != "" && lists[ref].LeftOut(), user, assigns)
	}
}

// InMine: MineFilter's rule for one task: out, its list is left out of My
// tasks; assigns, assignment counts for user (MineAssigns).
func InMine(t *Task, out bool, user Asker, assigns bool) bool {
	if assigns && !t.Private() {
		return t.Assignee == user.Name
	}
	return !out
}

// UpdatesScope: the scope of Updates (/updates, updates.go): the tasks with
// news for the user (NewsFor), wherever they are, the closed ones of this
// month and the last among them (UpdatesFor). No list's ref, as MineScope.
const UpdatesScope = "|updates"

// hasUpdates: user has an Updates view: with users, anyone who sees tasks
// (news is what someone else did).
func (wk *Wiki) hasUpdates(user Asker) bool {
	return wk.Settings().Users != nil && user.Name != "" && user.Name != Visitor
}

// ScopeFilter: the tasks a view of scope shows user: My tasks (MineScope),
// Updates (UpdatesScope: those with news for them), or what InScope says
// of a list's ref, "none" or "".
func (wk *Wiki) ScopeFilter(user Asker, scope string, lists map[string]ListInfo) func(*Task) bool {
	if scope == MineScope {
		return wk.MineFilter(user, lists)
	}
	if scope == UpdatesScope {
		has := wk.hasUpdates(user)
		return func(t *Task) bool { return has && wk.NewsFor(t, user).Kind != "" }
	}
	return func(t *Task) bool { return InScope(t, scope, lists) }
}

// mineSettingKeys: what My tasks' settings dialog sets.
var mineSettingKeys = []string{"view", "group", "limit", "labels"}

// MineOwner: whose registry holds user's settings of My tasks: their own,
// without users the wiki's.
func (wk *Wiki) MineOwner(user Asker) Owner {
	if wk.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// mineRegistry: the registry My tasks' settings and order are in
// (MineOwner's: the user's own with users), as user reads it: an empty one
// for an asker its user's private place isn't there for.
func (wk *Wiki) mineRegistry(user Asker) *taskfiles.Registry {
	if wk.LacksPrivate(user) {
		return &taskfiles.Registry{}
	}
	return wk.TaskFiles.ReadLists(wk.MineOwner(user))
}

// MineParams: the params of My tasks (/tasks?mine=1) for user: its own
// settings ("mine" in MineOwner's registry: the tab, Plan, the limit, the
// tabs' names), of the scope mine=1. A value that can't be read is left
// out, the others stay (ValidSettings).
func (wk *Wiki) MineParams(user Asker) TasksParams {
	mine := maps.Clone(wk.mineRegistry(user).Mine)
	// What mail a user wants was kept here once; it is in their watch file
	// now (notify.go), and what is left here says nothing.
	delete(mine, "mail")
	set := ValidSettings(mine, mineSettingKeys, wk.TaskFiles.ListsPath(wk.MineOwner(user)))
	raw := SetEmbedArgs("", set)
	p := ParseTasksParams(raw).With("mine", "1")
	p.Src = &EmbedSrc{-1, raw}
	return p
}

// SetMineParams writes user's settings of My tasks with those of set
// changed, in a commit by user; was: the params as the dialog saw them.
func (wk *Wiki) SetMineParams(user Asker, was string, set map[string]string) error {
	owner := wk.MineOwner(user)
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return err
	}
	set, err := CheckEmbedSettings(set, mineSettingKeys)
	if err != nil {
		return err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	if wk.MineParams(user).Src.Raw != was {
		return ErrEmbedChanged
	}
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	reg.Mine = ParseTasksParams(SetEmbedArgs(was, set)).M
	path, err := wk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return wk.CommitLists(user, "Change the settings of My tasks", path)
}

// MineOrder: the manual order of user's My tasks as the view shows it, task
// ids first to last. It is the view's own (their registry's "order";
// without users the wiki's): a list's order (Task.SortOrder) is the list's,
// for everyone who looks at it, and what one ranks in My tasks, across
// lists, moves nothing there. Until they rank something it is the order
// a view over several spaces shows their tasks in (OpenOrder).
func (wk *Wiki) MineOrder(user Asker) []string {
	return mineOrderOf(wk.mineRegistry(user), wk.TaskFiles.Open(user), wk.MineFilter(user, wk.TaskLists(user)), wk.SpaceOrder(user))
}

// mineOrderOf: My tasks' order as reg keeps it, of the open tasks open,
// those of them in My tasks (in) that have no place in it on top, newest
// first: a task given to the user, a capture, until they place it
// (TasksCore.byOpenOrder shows them so, and placeUnplaced places a list's).
// Before anything is ranked there it is the spaces' order (OpenOrder, the
// made spaces in the order spaces names them), each space's tasks in its
// own. What is closed or gone is not in it.
func mineOrderOf(reg *taskfiles.Registry, open []*Task, in func(*Task) bool, spaces []string) []string {
	var order []string
	placed := map[string]bool{}
	if reg.OrderSet {
		isOpen := make(map[string]bool, len(open))
		for _, t := range open {
			isOpen[t.ID] = true
		}
		for _, id := range reg.Order {
			if isOpen[id] && !placed[id] {
				order, placed[id] = append(order, id), true
			}
		}
	} else {
		var ranked []*Task
		for _, t := range open {
			if in(t) {
				ranked = append(ranked, t)
			}
		}
		slices.Reverse(ranked) // as the views do: of two made at one moment, the later in the file first
		slices.SortStableFunc(ranked, OpenOrder(spaces))
		for _, t := range ranked {
			order, placed[t.ID] = append(order, t.ID), true
		}
	}
	var unplaced []*Task
	for _, t := range open {
		if in(t) && !placed[t.ID] {
			unplaced = append(unplaced, t)
		}
	}
	slices.Reverse(unplaced)
	slices.SortStableFunc(unplaced, func(a, b *Task) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
	ids := make([]string, 0, len(unplaced)+len(order))
	for _, t := range unplaced {
		ids = append(ids, t.ID)
	}
	return append(ids, order...)
}

// moveIDs: the order of ids order after moves, one after the other: each
// moved id right after the id After names, else right before the one Before
// names, else first. As a list's moves (PlaceTasks), it is the order the
// server has that they are made in, so a view that is stale in one browser
// doesn't put its old order back over what was ranked in another. An id
// that isn't in order is not moved.
func moveIDs(order []string, moves []TaskMove) []string {
	for _, m := range moves {
		i := slices.Index(order, m.ID)
		if i < 0 {
			continue
		}
		order = slices.Delete(order, i, i+1)
		at := 0
		if j := slices.Index(order, m.After); m.After != "" && j >= 0 {
			at = j + 1
		} else if j := slices.Index(order, m.Before); m.Before != "" && j >= 0 {
			at = j
		}
		order = slices.Insert(order, at, m.ID)
	}
	return order
}

// ReorderMine changes the manual order of user's My tasks by the moves that
// moves gives for the order as it is (mineOrderOf: a task not yet placed
// there is placed where it is shown, first), in a commit by user: no task
// is written, and no list's order changes.
func (wk *Wiki) ReorderMine(user Asker, message string, moves func(order []string) ([]TaskMove, error)) error {
	owner := wk.MineOwner(user)
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return err
	}
	if wk.LacksPrivate(user) {
		return Refuse(msgListMineNoPrivate)
	}
	open, in := wk.TaskFiles.Open(user), wk.MineFilter(user, wk.TaskLists(user))
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	order := mineOrderOf(reg, open, in, wk.SpaceOrder(user))
	made, err := moves(order)
	if err != nil {
		return err
	}
	reg.Order, reg.OrderSet = moveIDs(order, made), true
	path, err := wk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return wk.CommitLists(user, message, path)
}

// PositionMine puts the tasks ids, in that order, at pos in the manual
// order of user's My tasks (an assistant's update_task with mine): the
// first at the top, at the bottom, or right after or before pos's task,
// each next one after the one before it. Refused with nothing changed for
// a task that isn't in My tasks.
func (wk *Wiki) PositionMine(user Asker, ids []string, pos OrderPos, message string) error {
	return wk.ReorderMine(user, message, func(order []string) ([]TaskMove, error) {
		for _, id := range append(slices.Clone(ids), pos.Task) {
			if id != "" && !slices.Contains(order, id) {
				return nil, Refuse(msgListMineNotInOrder)
			}
		}
		if slices.Contains(ids, pos.Task) {
			return nil, Refuse(msgPositionItself)
		}
		var rest []string
		for _, id := range order {
			if !slices.Contains(ids, id) {
				rest = append(rest, id)
			}
		}
		var after, before string
		switch pos.At {
		case "top":
		case "bottom":
			if len(rest) > 0 {
				after = rest[len(rest)-1]
			}
		case "after":
			after = pos.Task
		case "before":
			before = pos.Task
		default:
			return nil, Refuse(msgPositionUnknown)
		}
		var moves []TaskMove
		for _, id := range ids {
			if !slices.ContainsFunc(moves, func(m TaskMove) bool { return m.ID == id }) {
				moves = append(moves, TaskMove{ID: id, After: after, Before: before})
				after, before = id, ""
			}
		}
		return moves, nil
	})
}

// ---- operations ----

// ErrSharedListed: a shared task can't be taken out of its list into its
// user's own place (the Inbox): a shared task is always in a shared list.
var ErrSharedListed = Refuse(msgListSharedTaskListed)

var errSharedStays = Refuse(msgListSharedTaskStays)

// checkListName: a list's name as it is kept (CleanList), or why it can't
// be one, without the name: a dialog says it again from the name in its
// address, which any link can fill (a length first, so no sentence of any
// length is said back).
func checkListName(name string) (string, error) {
	// In its composed form (NFC): "café" typed with a combining accent is
	// the café of a keyboard that has é, as a file system may give either.
	list := norm.NFC.String(CleanList(strings.TrimLeft(strings.TrimSpace(name), "#")))
	switch {
	case list == "":
		return "", Refuse(msgListNameMissing)
	case len(list) > 60:
		return "", Refuse(msgListNameTooLong)
	case strings.ContainsAny(list, "[],|=\"/`\n"), strings.ContainsFunc(list, mdtext.BadNameRune):
		return "", Refuse(msgListNameBadChars)
	case list == InboxRef || list == "none":
		return "", Refuse(msgListNameInbox, list)
	case list == GeneralListName:
		// Each place's is made by Zonewiki alone (EnsureGeneralLocked).
		return "", Refuse(msgListNameGeneral)
	}
	return list, nil
}

// listForWrite: the list ref names for user, which they may change.
func (wk *Wiki) listForWrite(user Asker, ref string, lists map[string]ListInfo) (ListInfo, error) {
	if err := wk.MayWriteTasks(user); err != nil {
		return ListInfo{}, err
	}
	l, ok := ResolveList(ref, lists)
	if !ok || !wk.CanWriteList(user, l) {
		return ListInfo{}, RefuseAs(RefusedNotFound, MsgNoList, CleanList(ref))
	}
	return l, nil
}

// listForManage: the list ref names for user, which they may rename,
// delete and set (CanManageList): its owners and its space's owners, for a
// shared list with users.
func (wk *Wiki) listForManage(user Asker, ref string, lists map[string]ListInfo) (ListInfo, error) {
	l, err := wk.listForWrite(user, ref, lists)
	if err != nil {
		return l, err
	}
	if !wk.CanManageList(user, l) {
		return ListInfo{}, RefuseSaid(RefusedReadOnly, notOwnerMsg(l))
	}
	return l, nil
}

// notOwnerMsg: why a member who is no owner can't change the list itself.
func notOwnerMsg(l ListInfo) said {
	if len(l.Owners) == 0 {
		return msgListNotOwnerSpace.With(l.Name)
	}
	// "anna's and bo's and cy": each owner but the last with the words after it.
	var owners fmt.Stringer = nameList(l.Owners[len(l.Owners)-1])
	for i := len(l.Owners) - 2; i >= 0; i-- {
		owners = msgListOwnersAnd.With(l.Owners[i], owners)
	}
	return msgListNotOwner.With(l.Name, owners)
}

// listNameKey: what tells list names apart to who reads them: their
// compatibility form (NFKC: "ﬁ" is "fi", a full-width "ｔｅａｍ" is "team",
// a combining accent its letter's) in lower case. Two names with one key
// look alike, so in one space one list's name is taken for the other
// (nameTaken, regTaken): no list sits beside another of the same look to
// take its tasks. In another space a name is free: a list is named with
// its space (ListRef).
func listNameKey(name string) string { return strings.ToLower(norm.NFKC.String(name)) }

// nameTaken: user sees a list of the space owner called name, or by a name
// that looks the same (listNameKey), but for the list except names (its own
// address, for a rename).
func nameTaken(name string, owner Owner, lists map[string]ListInfo, except ...string) bool {
	key := listNameKey(name)
	for ref, l := range lists {
		if l.Owner == owner && listNameKey(l.Name) == key && !slices.Contains(except, ref) {
			return true
		}
	}
	return false
}

// regTaken: the registry reg has a list called name, or by a name that
// looks the same (listNameKey), but except.
func regTaken(reg *taskfiles.Registry, name string, except ...string) bool {
	key := listNameKey(name)
	return slices.ContainsFunc(reg.Lists, func(l *taskfiles.List) bool {
		return listNameKey(l.Name) == key && !slices.Contains(except, l.Name)
	})
}

// NonEmpty: paths without the empty ones (a file that didn't change).
func NonEmpty(paths []string) []string {
	return slices.DeleteFunc(paths, func(p string) bool { return p == "" })
}

// listFilesApart: of the files a list's op wrote (paths), those of
// user's commit, of the place of owner (the list's), and the others by
// place (repointedApart), for Zonewiki's commits after it (commitApart):
// the pins in users' own registries (the actor's, those a rename takes
// along or a delete drops), the pages of other places a rename rewrites.
func (wk *Wiki) listFilesApart(user Asker, owner Owner, paths []string) (mine []string, theirs []placeFiles) {
	return wk.repointedApart(user, []Place{wk.OwnerPlace(owner)}, nil, NonEmpty(paths))
}

// CommitLists commits what a list operation wrote, by user.
func (wk *Wiki) CommitLists(user Asker, message string, paths []string) error {
	paths = NonEmpty(paths)
	if len(paths) == 0 {
		return nil
	}
	// The files are written: no reader waits for the commit.
	wk.TaskFiles.Release()
	return NotCommitted(wk.GitCommit(user.Name, message, paths...))
}

// pinOwner: whose registry holds user's pins: their own with users, else
// the shared one.
func (wk *Wiki) pinOwner(user Asker) Owner {
	if wk.PrivateFolder(user) != "" {
		return taskmodel.UserOwner(user.Name)
	}
	return taskmodel.SharedOwner
}

// noSpaceMark starts a group's name that names no space (NoSpace): no
// group's name has it.
const noSpaceMark = "\x00"

// NoSpace: the group a new list's place takes for text, which names no
// space (a For that is none of New list…'s): cleanGroup refuses it as it
// refuses a space the asker isn't in, so a For mistyped makes the list
// nowhere else and tells nothing.
func NoSpace(text string) string { return noSpaceMark + text }

// NoSpaceName: whether a space's name as a For says it after group: or @
// names none, which cleanGroup takes for the main space: empty or
// everyone (noGroupsName).
func NoSpaceName(name string) bool {
	name = strings.ToLower(strings.TrimSpace(name))
	return name == "" || name == noGroupsName
}

// cleanGroup: the space a list is to be of, as it is named ("dev" or "@dev";
// "" or "everyone", noGroupsName: none, a shared list), or why that can't
// be: a space's list is its members', so it is one of a space user is in
// (SpacesFor, a group's or a made one), or a list they would no longer
// see. A space user isn't in and one there is not are refused in the same
// words: the refusal tells no one which spaces there are.
func (wk *Wiki) cleanGroup(user Asker, text string) (string, error) {
	g := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(text)), "@")
	at, ok := wk.GroupPlace(g)
	switch {
	case g == "" || g == noGroupsName:
		return "", nil
	case wk.Settings().Users == nil:
		return "", Refuse(msgListGroupNoUsers)
	case strings.HasPrefix(g, noSpaceMark):
		return "", Refuse(msgListGroupNotMember, strings.TrimPrefix(g, noSpaceMark))
	case !GroupNameRE.MatchString(g):
		return "", Refuse(msgListGroupUnknown, g)
	case !ok || !at.Sees(wk, user):
		return "", Refuse(msgListGroupNotMember, g)
	}
	return g, nil
}

// MayPutAt: why user may not put a list or a task into the place of owner
// (a new list, one shared or moved there, a task restored or imported
// there), nil if they may: they see the tasks kept there and write there
// (MayWriteTasksAt). Asked before any name or id is looked at, so who
// isn't in the place is told the same whatever they name, and learns
// nothing of the lists and tasks it has.
func (wk *Wiki) MayPutAt(user Asker, owner Owner) error {
	p := wk.OwnerPlace(owner)
	if wk.seesTasksAt(user, p) {
		return wk.MayWriteTasksAt(user, p)
	}
	if g, ok := owner.Group(); ok {
		return Refuse(msgListGroupNotMember, g)
	}
	if owner.Shared() {
		return Refuse(msgNotInMain)
	}
	return Refuse(msgNoPrivate)
}

// ListSpaceOwner: whose lists the word word of a list's address names
// (ListAddress.Space, "" read as where there is no page: the main space;
// "main", "private" user's own, a made space's name), and whether user
// sees the tasks kept there (seesTasksAt). False alike for a word that
// names no space, a space they aren't in and one their connection wasn't
// given, so what says so tells nothing of which spaces there are; without
// users the main space is the only one.
func (wk *Wiki) ListSpaceOwner(user Asker, word string) (Owner, bool) {
	if strings.Contains(word, "/") {
		return taskmodel.SharedOwner, false
	}
	owner, _, ok := addressedList(word+"/x", taskmodel.SharedOwner, wk.InboxOwner(user))
	if word == "" {
		owner, ok = taskmodel.SharedOwner, true
	}
	if _, made := owner.Group(); made && wk.Settings().Users == nil {
		ok = false
	}
	return owner, ok && wk.seesTasksAt(user, wk.OwnerPlace(owner))
}

// newListAsked: the name and the place of the list user asks to make
// (CreateListOp's name, private and group), refused where it won't do.
func (wk *Wiki) newListAsked(user Asker, name string, private bool, group string) (list string, owner Owner, err error) {
	if err := wk.MayWriteTasks(user); err != nil {
		return "", owner, err
	}
	if list, err = checkListName(name); err != nil {
		return "", owner, err
	}
	g, err := wk.cleanGroup(user, group)
	if err != nil {
		return "", owner, err
	}
	owner = taskmodel.SharedOwner
	if g != "" {
		owner = taskmodel.SpaceOwner(g)
	}
	if private {
		switch {
		case wk.PrivateFolder(user) == "":
			return "", owner, Refuse(msgListPrivateNoUsers)
		case g != "":
			return "", owner, Refuse(msgListPrivateGroup)
		case wk.LacksPrivate(user):
			return "", owner, Refuse(msgNoPrivate)
		}
		owner = taskmodel.UserOwner(user.Name)
	}
	if err := wk.MayPutAt(user, owner); err != nil {
		return "", owner, err
	}
	return list, owner, nil
}

// newListRegistry: the registry of owner the new list called list goes
// into, read under the task files' lock, which the caller holds; refused
// where a list of that space has the name (regTaken), which user sees, as
// they may put a list there (MayPutAt): a list of a space they aren't in
// leaves every name free.
func (wk *Wiki) newListRegistry(user Asker, list string, owner Owner) (*taskfiles.Registry, error) {
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return nil, err
	}
	if regTaken(reg, list) {
		return nil, RefuseAs(RefusedExists, msgListExists, list)
	}
	return reg, nil
}

// CheckNewList: why CreateListOp of the same name, private and group would
// be refused, nil when it would make the list; nothing is written. New
// list…'s dialog says its refusal again from it, of the name alone.
func (wk *Wiki) CheckNewList(user Asker, name string, private bool, group string) error {
	list, owner, err := wk.newListAsked(user, name, private, group)
	if err != nil {
		return err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	_, err = wk.newListRegistry(user, list, owner)
	return err
}

// NewListAt: the list the address ref names where no list has it, read on
// page ("": where there is no page, the main space's for a plain name), as
// CreateListOp takes it: its name, and private or the made space whose it
// is; false where user may not make it (CheckNewList: they aren't in that
// space, don't write there, the name is refused or taken), which answers a
// space they aren't in as one there isn't.
func (wk *Wiki) NewListAt(user Asker, ref, page string) (name string, private bool, space string, ok bool) {
	home := taskmodel.SharedOwner
	if page != "" {
		home = wk.listsHome(page)
	}
	own := wk.InboxOwner(user)
	owner, name, named := addressedList(ref, home, own)
	if !named || owner.Personal() && owner != own {
		return "", false, "", false
	}
	private = owner.Personal()
	space, _ = owner.Group()
	return name, private, space, wk.CheckNewList(user, name, private, space) == nil
}

// CreateListOp makes a list called name, shared or (private) user's own;
// returns its address (ListRef). A name of a list they see is refused. pin:
// the new list is pinned for user, last (it would else be out of sight
// under More): in the same commit where the pin is in the list's own
// registry, else in Zonewiki's commit right after (listFilesApart). group: a group user is in whose list it
// is (cleanGroup; "": a shared list, for everyone), kept in its folder.
func (wk *Wiki) CreateListOp(user Asker, name string, private, pin bool, group, suffix string) (string, error) {
	list, owner, err := wk.newListAsked(user, name, private, group)
	if err != nil {
		return "", err
	}
	// The pin is kept with the user's own lists: none for an asker those
	// aren't there for.
	pin = pin && !wk.LacksPrivate(user)
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	reg, err := wk.newListRegistry(user, list, owner)
	if err != nil {
		return "", err
	}
	made := &taskfiles.List{Name: list, Settings: map[string]string{}, Owner: owner}
	// A shared or group's list belongs to who made it (with users).
	if !owner.Personal() && wk.PrivateFolder(user) != "" {
		made.SetOwners([]string{user.Name})
	}
	reg.Lists = append(reg.Lists, made)
	// The pin is in the user's registry, which is the list's own unless the
	// list is shared and the wiki has users.
	pins := reg
	if pin && wk.pinOwner(user) != owner {
		if pins, err = wk.TaskFiles.ReadListsStrict(wk.pinOwner(user)); err != nil {
			return "", err
		}
	}
	if pin {
		pins.Pinned = append(pins.Pinned, ListRef(owner, list))
	}
	path, err := wk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return "", err
	}
	paths := path
	if pins != reg {
		if path, err = wk.TaskFiles.WriteListsLocked(user, wk.pinOwner(user), pins); err != nil {
			return "", err
		}
		paths = append(paths, path...)
	}
	mine, theirs := wk.listFilesApart(user, owner, paths)
	if err := wk.CommitLists(user, "Create list #"+list+suffix, mine); err != nil {
		return ListRef(owner, list), err
	}
	return ListRef(owner, list), NotCommitted(wk.commitApart(user, "Pin a new list", theirs))
}

// GeneralFor: the list "general" of the place owner (the main space's, a
// space's), where a task of that place goes that loses its list (with
// users), and whether there is one there or can be: every place but a
// user's own has its own, whatever other places have, so a space's task
// never goes to another place's general. A user's own place has none: their tasks go to their
// Inbox.
func (wk *Wiki) GeneralFor(owner Owner) (ListInfo, bool) {
	return ListInfo{Ref: generalRef(owner), Name: GeneralListName, Owner: owner}, !owner.Personal()
}

// generalRef: the address of the list "general" of the place owner
// (ListRef): the main space's "general", a space's with its space
// ("dev/general").
func generalRef(owner Owner) string { return ListRef(owner, GeneralListName) }

// EnsureGeneralLocked: the list "general" of the place owner, made when
// there is none of that name (GeneralFor said it can be), with no owners
// of its own: its space's owners manage it (CanManageList), not the member
// whose restore or import made it. Where a task of that place goes that
// loses its list (with users). Returns the registry's path when it was
// written, "" when it wasn't.
func (wk *Wiki) EnsureGeneralLocked(owner Owner) (string, error) {
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return "", err
	}
	if reg.Find(GeneralListName) != nil {
		return "", nil
	}
	if _, ok := wk.GeneralFor(owner); !ok {
		return "", RefuseAs(RefusedConflict, msgListsChanged)
	}
	reg.Lists = append(reg.Lists, &taskfiles.List{Name: GeneralListName, Settings: map[string]string{}})
	paths, err := wk.TaskFiles.WriteListsOf(owner, reg)
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return wk.TaskFiles.ListsPath(owner), nil
}

// renameRefs: a registry's pins with the refs rename changes renamed;
// true when one was.
func renameRefs(reg *taskfiles.Registry, rename func(ref string) string) bool {
	changed := false
	for i, ref := range reg.Pinned {
		if n := rename(ref); n != ref {
			reg.Pinned[i], changed = n, true
		}
	}
	return changed
}

// dropRefs: a registry's pins without those drop names; true when one went.
func dropRefs(reg *taskfiles.Registry, drop func(ref string) bool) bool {
	n := len(reg.Pinned)
	reg.Pinned = slices.DeleteFunc(reg.Pinned, drop)
	return len(reg.Pinned) != n
}

// renameListInText: page or task text of the space home with the lists its
// [[tasks: list=…]] embeds and its links to /tasks?list= name renamed as
// rename says (an address, and the space it is read in, to an address; the
// same for one it leaves): an embed's address is read in home, as the page
// shows it (ListOnPage), a link's in the main space, as the Tasks page
// reads it (ResolveList). Code stays as written.
func renameListInText(text string, home Owner, rename func(ref string, home Owner) string) string {
	return rewriteListRefs(text, home, func(ref string, home Owner, _ bool) string { return rename(ref, home) })
}

// rewriteListRefs: renameListInText, rename told also whether the address
// is a link's (link: read where there is no page) or an embed's, which the
// upgrade to spaces reads by different rules (upgrade_listnames.go).
func rewriteListRefs(text string, home Owner, rename func(ref string, home Owner, link bool) string) string {
	masked, stash := mdtext.MaskCode(text)
	masked = TasksRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := TasksRE.FindStringSubmatchIndex(m) // at[2:4]: the args
		args := embedWordRE.ReplaceAllStringFunc(m[at[2]:at[3]], func(word string) string {
			k, v, ok := strings.Cut(word, "=")
			if ok && strings.ToLower(k) == "list" {
				if n := rename(CleanList(v), home, false); n != CleanList(v) {
					return k + "=" + n
				}
			}
			return word
		})
		return m[:at[2]] + args + m[at[3]:]
	})
	masked = tasksURLRE.ReplaceAllStringFunc(masked, func(m string) string {
		at := strings.Index(m, "/tasks?") + len("/tasks?")
		parts := strings.Split(m[at:], "&")
		for i, part := range parts {
			k, v, _ := strings.Cut(part, "=")
			value, err := url.QueryUnescape(v)
			if err != nil || k != "list" {
				continue
			}
			if n := rename(CleanList(value), taskmodel.SharedOwner, true); n != CleanList(value) {
				parts[i] = k + "=" + strings.TrimPrefix(ListHref(n), "/tasks?list=")
			}
		}
		return m[:at] + strings.Join(parts, "&")
	})
	return mdtext.UnmaskCode(masked, stash)
}

// listRename: what a rename did, as far as its user may see.
type listRename struct {
	Ref   string   // the list's address now (ListRef)
	Tasks int      // the tasks in it
	Pages []string // the pages whose embeds and links were re-pointed
}

// listRenameTasks: a task file a list's rename writes, with its tasks as
// they will be.
type listRenameTasks struct {
	path  string
	Tasks []*Task
}

// listRenamePage: a page a list's rename writes, with its new text.
type listRenamePage struct {
	PageFile
	Text string
}

// listRenamePlan: what a list's rename will do, worked out under the task
// files' lock and not yet done (PlanListRename): the registries that name
// the list, the list already renamed in its owner's; the task files whose
// tasks it changes (the list's own, and those whose text names it); the
// pages whose text names it, with their new text; and what the rename will
// say it did, but for how user names the list then, which only the write
// can say. Making it writes nothing, so it can be looked at;
// ApplyListRename does it.
type listRenamePlan struct {
	l      ListInfo         // the list, as it was
	to     Owner            // whose it is then: its own place's, or another's it moves to
	name   string           // its new name
	into   func(Place) bool // whether a place's text names it anew (followsInto)
	owners []Owner          // whose tasks' text it is renamed in
	pins   []Owner          // whose registries name it: its place's, and theirs who see it (their pins)
	regs   map[Owner]*taskfiles.Registry
	check  []func(pages []string) error // a door's own, asked before anything is written (writeListRefs)
	moved  *movedOut                    // its space's Moved out, what it kept of the list listed under the new name (nil: nothing to write)
	Tasks  []listRenameTasks
	Pages  []listRenamePage
	Done   *listRename
}

// RenameListOp renames the list user names ref to newName: in its
// registry, on its tasks (open, closed, archived), in the users' pins, and
// where pages and tasks' text name it ([[tasks: list=…]], /tasks?list=),
// in one commit, and Zonewiki's of each other place right after
// (ApplyListRename). The door holds PagesMu (it writes pages). A name of
// another list of its space is refused: two lists are made one by deleting
// one into the other. Text names it anew only where every reader sees the
// list, and in user's own personal space (followsInto, as a moved page's
// links follow): a page or a task of a place some of whose readers don't
// see it keeps the old address, which tells them nothing of it; and, as
// their follows, the pins of everyone who sees it (pinOwners). A private
// list's only its owner's.
//
// check (a door's own, optional) is asked before anything is written, with
// the pages the rename will change as far as user sees them: its refusal
// stops the rename (an assistant's guides, checkGuides).
func (wk *Wiki) RenameListOp(user Asker, ref, newName, suffix string, check ...func(pages []string) error) (*listRename, error) {
	l, name, err := wk.ListRenameAsked(user, ref, newName)
	if err != nil {
		return nil, err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	plan, err := wk.PlanListRename(user, l, name)
	if err != nil {
		return nil, err
	}
	plan.check = check
	return wk.ApplyListRename(user, plan, suffix)
}

// CheckListRename: why RenameListOp of the same list to newName would be
// refused, nil when it would go on; nothing is written. Rename…'s dialog
// says its refusal again from it, of the name alone.
func (wk *Wiki) CheckListRename(user Asker, ref, newName string) error {
	l, name, err := wk.ListRenameAsked(user, ref, newName)
	if err != nil {
		return err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	_, err = wk.PlanListRename(user, l, name)
	return err
}

// ListRenameAsked: the list user names ref, one they may manage, and
// newName made a list's name, as what user asks to rename: refused when
// it is the list's name already, or one of another list of its space.
func (wk *Wiki) ListRenameAsked(user Asker, ref, newName string) (ListInfo, string, error) {
	lists := wk.TaskLists(user)
	l, err := wk.listForManage(user, ref, lists)
	if err != nil {
		return ListInfo{}, "", err
	}
	name, err := checkListName(newName)
	if err != nil {
		return ListInfo{}, "", err
	}
	if name == l.Name {
		return ListInfo{}, "", RefuseAs(RefusedUnchanged, msgListRenameUnchanged, name)
	}
	if _, space := l.Owner.Group(); space && l.Name == GeneralListName {
		// A space's general is named with its space (generalRef), every other
		// list by its name: a rename would rewrite where pages and tasks name
		// it into a name for another list.
		return ListInfo{}, "", Refuse(msgListSpaceGeneralKept)
	}
	if nameTaken(name, l.Owner, lists, l.Ref) {
		return ListInfo{}, "", RefuseAs(RefusedExists, msgListRenameExists, name, l.Name)
	}
	return l, name, nil
}

// PlanListRename: what renaming the list l to name takes, read under the
// task files' lock, which the caller holds until the plan is done: the
// registries that name it (newListPlan), refused where the lists changed
// since they were read or another list of its space has the name; then the
// tasks and pages whose text names it (scanTasks, scanPages). Nothing is
// written.
func (wk *Wiki) PlanListRename(user Asker, l ListInfo, name string) (*listRenamePlan, error) {
	plan, err := wk.newListPlan(user, l, l.Owner, name)
	if err != nil {
		return nil, err
	}
	reg := plan.regs[l.Owner]
	entry := reg.Find(l.Name)
	if entry == nil || reg.Find(name) != nil {
		return nil, RefuseAs(RefusedConflict, msgListsChanged)
	}
	if regTaken(reg, name, l.Name) {
		return nil, RefuseAs(RefusedExists, msgListExists, name)
	}
	entry.Name = name
	if plan.moved, err = wk.movedOutRenamed(l.Owner, l.Name, name); err != nil { // its Moved out follows it
		return nil, err
	}
	if err := plan.scanTasks(wk); err != nil {
		return nil, err
	}
	if err := plan.scanPages(wk, user); err != nil {
		return nil, err
	}
	return plan, nil
}

// newListPlan: the plan (nothing scanned yet) of the list l's new
// address, the list name of to (l's own place: a rename; another: a move
// there), read under the task files' lock: the places whose text names it
// anew, where every reader sees it where it is then (followsInto); whose
// tasks' text that is, its own place's always (its tasks say its name, and
// go where it goes); and the registries of its place, of to, and of who sees it
// there and is such a place (pinOwners).
func (wk *Wiki) newListPlan(user Asker, l ListInfo, to Owner, name string) (*listRenamePlan, error) {
	into := wk.followsInto(user, []Place{wk.OwnerPlace(to)})
	var owners []Owner
	for _, o := range wk.TaskFiles.EveryOwner() {
		if o == l.Owner || into(wk.OwnerPlace(o)) {
			owners = append(owners, o)
		}
	}
	pins := []Owner{l.Owner}
	if to != l.Owner {
		pins = append(pins, to)
	}
	for _, o := range wk.pinOwners(ListInfo{Owner: to}) {
		if !slices.Contains(pins, o) && into(wk.OwnerPlace(o)) {
			pins = append(pins, o)
		}
	}
	regs := map[Owner]*taskfiles.Registry{}
	for _, o := range pins {
		var err error
		if regs[o], err = wk.TaskFiles.ReadListsStrict(o); err != nil {
			return nil, err
		}
	}
	return &listRenamePlan{l: l, to: to, name: name, into: into, owners: owners, pins: pins, regs: regs, Done: &listRename{Ref: ListRef(to, name)}}, nil
}

// renameFor: how the text and the pins of owner o (the pages and tasks of
// its space, its registry) name the list before and after: an address that
// names it, read in the space it is read in (private/ as o's own, for a user
// o), keeps its spelling with the new name, or after a move is its address
// there as that space writes it (ListRefOn); any other stays.
func (p *listRenamePlan) renameFor(o Owner) func(ref string, home Owner) string {
	return func(r string, home Owner) string {
		if !addressNames(r, home, o, p.l) {
			return r
		}
		if p.to != p.l.Owner {
			return ListRefOn(p.to, p.name, home)
		}
		a := ParseListAddress(r)
		a.Name = p.name
		return a.String()
	}
}

// addressNames: the address ref, read in the space home by the owner o (whose
// own private/ is), names the list l.
func addressNames(ref string, home, o Owner, l ListInfo) bool {
	owner, name, ok := addressedList(ref, home, o)
	return ok && owner == l.Owner && name == l.Name
}

// pinsRenamed: what a registry's pins (addresses where there is no page)
// become by rename.
func pinsRenamed(rename func(ref string, home Owner) string) func(string) string {
	return func(r string) string { return rename(r, taskmodel.SharedOwner) }
}

// scanTasks: the tasks in the plan: the list's own (their list renamed;
// moved, they are the move's own write: ownTextMoved), and the text of
// every task of a place that names it anew (into).
func (p *listRenamePlan) scanTasks(wk *Wiki) error {
	moving := p.to != p.l.Owner
	for _, f := range wk.TaskFiles.Files(p.owners) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return err
		}
		changed, follows := false, p.into(wk.OwnerPlace(f.Owner))
		for _, t := range tasks {
			own := f.Owner == p.l.Owner && t.List == p.l.Name
			if own && moving || !own && !follows {
				continue
			}
			if own {
				t.List, changed = p.name, true
				p.Done.Tasks++
			}
			if p.renameText(t, f.Owner, f.Owner) {
				changed = true
			}
		}
		if changed {
			p.Tasks = append(p.Tasks, listRenameTasks{f.Path, tasks})
		}
	}
	return nil
}

// renameText: the text of the task t of owner o, read in the space home,
// with what names the list renamed (renameFor); true when it changed.
func (p *listRenamePlan) renameText(t *Task, o, home Owner) bool {
	changed := false
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := renameListInText(*field, home, p.renameFor(o)); n != *field {
			*field, changed = n, true
		}
	}
	return changed
}

// ownTextMoved: of tasks (read for the move's write), the moving list's
// own with their text read where they go, as every reader of them reads
// it then. Re-pointed in the write that moves them, not before: the space
// they leave keeps them as they were there (Moved out), and nothing is
// written into its files that names the list's new place.
func (p *listRenamePlan) ownTextMoved(tasks []*Task) {
	for _, t := range tasks {
		if t.Owner == p.l.Owner && t.List == p.l.Name {
			p.renameText(t, p.l.Owner, p.to)
		}
	}
}

// scanPages: the pages in the plan: those of the places whose text names
// the list anew (into), but a guide user doesn't write (guideRefused, as a
// moved page's links), each with its new text; those user sees are what
// the rename will say it changed.
func (p *listRenamePlan) scanPages(wk *Wiki, user Asker) error {
	for _, page := range wk.pagesToRewrite() {
		o := wk.listsHome(page.Slug)
		if !p.into(wk.PlaceOf(page.Slug)) || wk.guideRefused(user, page.Slug) {
			continue
		}
		text, err := ReadText(page.Path)
		if err != nil {
			Logf("rename of list #%s: %v", p.l.Name, err)
			return Refuse(msgRenamePageUnreadable)
		}
		if n := renameListInText(text, o, p.renameFor(o)); n != text {
			p.Pages = append(p.Pages, listRenamePage{page, n})
			if wk.CanSee(user, page.Slug) {
				p.Done.Pages = append(p.Done.Pages, page.Slug)
			}
		}
	}
	return nil
}

// ApplyListRename does what plan says, in one commit of the list's place
// and Zonewiki's of each other place right after (listFilesApart: other
// users' pins, other places' pages and tasks), under the task files' lock
// the caller still holds: the pages and the task files (writeListRefs),
// then the registries (the pins renamed on the way), in that order. A
// write that fails stops the rest; what was written is committed all the
// same.
func (wk *Wiki) ApplyListRename(user Asker, plan *listRenamePlan, suffix string) (*listRename, error) {
	l, name := plan.l, plan.name
	written, failed, err := wk.writeListRefs(user, plan)
	if err != nil {
		return nil, err
	}
	if failed == nil {
		// The list's tasks say its new name: into the folder of that name.
		written = append(written, wk.TaskFiles.FileByListLocked([]Owner{l.Owner})...)
	}
	if failed == nil && plan.moved != nil {
		path := wk.movedOutPath(l.Owner)
		if failed = plan.moved.write(wk, path); failed == nil {
			written = append(written, path)
		}
	}
	changed := plan.pinsFollow()
	for _, o := range plan.pins {
		if failed == nil && (o == l.Owner || slices.Contains(changed, o)) {
			var path []string
			path, failed = wk.TaskFiles.WriteListsOf(o, plan.regs[o])
			written = append(written, path...)
		}
	}
	if mine, theirs := wk.listFilesApart(user, l.Owner, written); len(mine) > 0 {
		err := NotCommitted(wk.GitCommit(user.Name, "Rename list #"+l.Name+" to #"+name+suffix, mine...))
		if err == nil {
			err = NotCommitted(wk.commitApart(user, "Re-point links and pins to a renamed list", theirs))
		}
		failed = errors.Join(failed, err)
	}
	if failed == nil {
		wk.listFollowsMoved(l.Owner, l.Name, l.Owner, name) // who followed it follows it by its new name
	}
	return plan.Done, failed
}

// writeListRefs writes the pages and the task files of plan, under the
// task files' lock the caller holds: its door's checks asked first, with
// the pages it changes as far as user sees them (plan.check: an
// assistant's guides), then what the pages held uncommitted kept
// (keepPendingPages), then the pages, then the task files, none
// committed. err: refused, nothing written; failed: a write that failed,
// which stops the rest; written: the files written.
func (wk *Wiki) writeListRefs(user Asker, plan *listRenamePlan) (written []string, failed, err error) {
	for _, ok := range plan.check {
		if err := ok(plan.Done.Pages); err != nil {
			return nil, nil, err
		}
	}
	paths := make([]string, len(plan.Pages))
	files := make([]fileWrite, len(plan.Pages))
	for i, p := range plan.Pages {
		paths[i], files[i] = p.Path, fileWrite{path: p.Path, text: &p.Text}
	}
	what := "renaming"
	if plan.to != plan.l.Owner {
		what = "moving" // its name alone: every reader of these pages sees the list by it there
	}
	keep := func() error {
		_, err := wk.keepPendingPages(paths, "pages before "+what+" list #"+plan.l.Name)
		return err
	}
	written, failed, err = wk.writeFiles(user, fileWrites{files: files, first: keep})
	if err != nil {
		return nil, nil, err
	}
	for _, w := range plan.Tasks {
		if failed != nil {
			break
		}
		wk.TaskFiles.Hold()
		if failed = taskfiles.Write(w.path, w.Tasks); failed == nil {
			written = append(written, w.path)
		}
	}
	return written, failed, nil
}

// pinsFollow: plan's registries with their pins of the list re-pointed
// (renameRefs), not written; the owners of those whose pins changed.
func (p *listRenamePlan) pinsFollow() []Owner {
	var changed []Owner
	for _, o := range p.pins {
		if renameRefs(p.regs[o], pinsRenamed(p.renameFor(o))) {
			changed = append(changed, o)
		}
	}
	return changed
}

// moveListTasks puts the tasks of the list from (of those tasks holds)
// into to (nil: no list, which for a private list's tasks is their user's
// Inbox: they stay private); a task that leaves a private list for a shared
// one is shared, and its history says so and gives it to user (sharedBy).
// The open ones that change their space go on top of its order there, in
// their order (PutOnTop), the closed ones leave their old space's order
// (LeftItsSpace). Returns how many moved. whole: the list's entry, as its
// registry had it, where its tasks leave its space with it (moved, or
// deleted into a list of another space): its space's Moved out keeps them
// as one entry of the list.
func (wk *Wiki) moveListTasks(user Asker, tasks []*Task, from ListInfo, to *ListInfo, whole *taskfiles.List) int {
	n := 0
	var open, arrived []*Task
	defer func() { PutOnTop(open, arrived) }()
	for _, t := range tasks {
		if t.IsOpen() {
			open = append(open, t)
		}
		if t.List != from.Name || t.Owner != from.Owner {
			continue
		}
		t.List, n = "", n+1
		owner := from.Owner
		if to != nil {
			t.List, owner = to.Name, to.Owner
		}
		if t.Owner != owner {
			if wk.Settings().Users != nil {
				wk.TaskFiles.Leaves(t.ID, t.Owner, from.Name, whole) // the list's Moved out keeps it (movedout.go)
			}
			if t.Owner.Personal() && !owner.Personal() {
				wk.sharedBy(t, user.Name, true)
			}
			t.Owner = owner
			if t.IsOpen() {
				arrived = append(arrived, t)
			} else {
				LeftItsSpace(t)
			}
		}
	}
	return n
}

// DeleteListOp deletes the list user names ref; its tasks go to the list
// to names, never away. With no list named (""), a private list's go to
// their user's Inbox, and a shared list's, which with users are always in a
// list, to the list "general" of the list's own place, the main space's or
// a space's (made for them when there is none; refused where it can't be,
// GeneralFor), so they never leave the place; without users they are in no
// list, the wiki's Inbox. wontDo: its open tasks are closed
// undone on the way, as Won't do closes one (no next occurrence, a keep
// task too), so a list that is over leaves no open tasks behind; they can
// be reopened from Closed. Pins of it go; embeds that name it stay, and say
// that there is no such list.
//
// Into a list of another space (a private list's into a shared one too)
// its tasks go as a task moves there: it asks first (AskError,
// listTasksQuestion), until yes is the digest of that question
// (AskError.Digest): a yes to a question changed since asks again.
func (wk *Wiki) DeleteListOp(user Asker, ref, to string, wontDo bool, yes, suffix string) (int, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	l, target, err := wk.ListDeleteAsked(user, ref, to)
	if err != nil {
		return 0, err
	}
	plan, err := wk.PlanListDelete(user, l, target, wontDo, yes)
	if err != nil {
		return 0, err
	}
	return wk.ApplyListDelete(user, plan, suffix)
}

// CheckListDelete: why DeleteListOp of the same list, target and choices
// would be refused or asked first (its AskError, no yes given), nil when it
// would go on; nothing is written. Delete…'s dialog says its refusal and its
// question again from it, of the names alone.
func (wk *Wiki) CheckListDelete(user Asker, ref, to string, wontDo bool) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	l, target, err := wk.ListDeleteAsked(user, ref, to)
	if err != nil {
		return err
	}
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return err
	}
	_, err = wk.listDeleteTarget(l, target, slices.Concat(active, closed), "")
	return err
}

// ListDeleteAsked: the list user names ref, one they may manage, and the
// list to names, one they may write (nil: none named), as what user asks
// to delete, under the task files' lock, which DeleteListOp takes first:
// refused when the two are one.
func (wk *Wiki) ListDeleteAsked(user Asker, ref, to string) (ListInfo, *ListInfo, error) {
	lists := wk.TaskLists(user)
	l, err := wk.listForManage(user, ref, lists)
	if err != nil {
		return ListInfo{}, nil, err
	}
	var target *ListInfo
	if CleanList(to) != "" {
		t, err := wk.listForWrite(user, to, lists)
		if err != nil {
			return ListInfo{}, nil, err
		}
		if t.Ref == l.Ref {
			return ListInfo{}, nil, Refuse(msgListDeleteSameTarget)
		}
		target = &t
	}
	return l, target, nil
}

// listDeletePlan: what a list's delete will do, worked out under the task
// files' lock and not yet written (PlanListDelete): the list; the tasks
// user writes, the list's moved where they go (and its open ones closed,
// with wontDo); the registries that name it, the list gone from its
// owner's and the refs to it from the others'; whose of them change, in
// the order they are written; and how many tasks moved. Making it writes
// nothing; ApplyListDelete does it.
type listDeletePlan struct {
	l              ListInfo
	Active, closed []*Task
	Regs           map[Owner]*taskfiles.Registry
	Writes         []Owner
	Moved          int
}

// PlanListDelete: what deleting the list l takes, its tasks going to
// target (nil: none named), read under the task files' lock, which the
// caller holds until the plan is written: the tasks and the registries,
// refused or asked first where its tasks can't go there yet
// (listDeleteTarget); then the list
// taken out of its owner's registry (with general made for its tasks when
// they go there and there is none), its open tasks closed with wontDo, its
// tasks moved, and the refs to it dropped. Nothing is written.
func (wk *Wiki) PlanListDelete(user Asker, l ListInfo, target *ListInfo, wontDo bool, yes string) (*listDeletePlan, error) {
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(user)
	if err != nil {
		return nil, err
	}
	general, err := wk.listDeleteTarget(l, target, slices.Concat(active, closed), yes)
	if err != nil {
		return nil, err
	}
	toGeneral := general != nil
	if toGeneral {
		target = general
	}
	// The refs to it: in its owner's registry, and the pins of who sees it
	// (pinOwners), as their follows go; no other place's registry.
	owners := []Owner{l.Owner}
	if !l.Private() {
		owners = append(owners, slices.DeleteFunc(wk.pinOwners(l), func(o Owner) bool { return o == l.Owner })...)
	}
	plan := &listDeletePlan{l: l, Regs: map[Owner]*taskfiles.Registry{}}
	for _, o := range owners {
		if plan.Regs[o], err = wk.TaskFiles.ReadListsStrict(o); err != nil {
			return nil, err
		}
	}
	reg := plan.Regs[l.Owner]
	whole := reg.Find(l.Name)
	reg.Lists = slices.DeleteFunc(reg.Lists, func(x *taskfiles.List) bool { return x.Name == l.Name })
	if toGeneral && reg.Find(GeneralListName) == nil {
		// With no owners of its own, as every general: its space's owners'
		// (CanManageList), not who managed the list, since later deletes,
		// restores and imports put others' tasks there.
		reg.Lists = append(reg.Lists, &taskfiles.List{Name: GeneralListName, Settings: map[string]string{}})
	}
	if wontDo {
		stamp := wk.Timestamp()
		closing, closingIDs := SelectTasks(active, func(t *Task) bool { return t.List == l.Name && t.Owner == l.Owner && t.IsOpen() })
		for _, t := range closing {
			t.ClosedAt, t.WontDo = stamp, true
			wk.LogEvent(t, user.Name, "wontdo", "", "")
		}
		active = WithoutIDs(active, closingIDs)
		closed = append(closed, closing...)
	}
	plan.Active, plan.closed = active, closed
	plan.Moved = wk.moveListTasks(user, slices.Concat(active, closed), l, target, whole)
	for _, o := range owners {
		gone := dropRefs(plan.Regs[o], func(r string) bool { return addressNames(r, taskmodel.SharedOwner, o, l) })
		if o == l.Owner || gone {
			plan.Writes = append(plan.Writes, o)
		}
	}
	return plan, nil
}

// listDeleteTarget: why the list l's tasks (of those tasks holds) can't go
// to target (nil: none named) as DeleteListOp would move them, if not:
// refused, or asked first where target is in another space
// (listTasksQuestion) and yes isn't the digest of that question; and
// general, the list "general" of l's own place (GeneralFor) they go to
// when none is named and they are shared, with users (nil otherwise):
// refused where that place's general can't be made. Nothing is changed.
func (wk *Wiki) listDeleteTarget(l ListInfo, target *ListInfo, tasks []*Task, yes string) (general *ListInfo, err error) {
	has := slices.ContainsFunc(tasks, func(t *Task) bool { return t.List == l.Name && t.Owner == l.Owner })
	switch {
	case has && !l.Private() && target != nil && target.Private():
		return nil, errSharedStays
	case has && !l.Private() && target == nil && wk.Settings().Users != nil && l.Name == GeneralListName:
		return nil, Refuse(msgListDeleteNeedsTarget, l.Name)
	}
	if has && !l.Private() && target == nil && wk.Settings().Users != nil {
		g, ok := wk.GeneralFor(l.Owner)
		if !ok {
			return nil, Refuse(msgListDeleteNeedsTarget, l.Name)
		}
		general = &g
	}
	if has && target != nil {
		if err := wk.leavesAsked(wk.listTasksQuestion(l, *target, tasks), l.Owner, yes); err != nil {
			return nil, err
		}
	}
	return general, nil
}

// ApplyListDelete writes what plan says, under the task files' lock the
// caller still holds: the registries that change, then the tasks, in one
// commit of the list's place, and the pins it drops from users' own
// registries in Zonewiki's commits right after (listFilesApart); then
// nobody follows the list any more. Returns how many tasks
// moved.
func (wk *Wiki) ApplyListDelete(user Asker, plan *listDeletePlan, suffix string) (int, error) {
	l, n := plan.l, plan.Moved
	var paths []string
	for _, o := range plan.Writes {
		path, err := wk.TaskFiles.WriteListsOf(o, plan.Regs[o])
		if err != nil {
			return 0, err
		}
		paths = append(paths, path...)
	}
	mine, theirs := wk.listFilesApart(user, l.Owner, paths)
	if err := wk.TaskFiles.WriteBothLocked(user, plan.Active, plan.closed, "Delete list #"+l.Name+suffix, mine...); err != nil {
		return n, err
	}
	if err := wk.commitApart(user, "Unpin a deleted list", theirs); err != nil {
		return n, NotCommitted(err)
	}
	wk.listFollowsMoved(l.Owner, l.Name, taskmodel.SharedOwner, "") // nobody follows what is gone
	return n, nil
}

// listShareAsked: the private list user names ref, the group (cleanGroup)
// and the place it is to be shared with, as ShareListOp asks, under the
// task files' lock, which the caller holds, with the tasks read for the
// write: refused where it is shared already or a list of the place it
// goes to has its name, and asked first (AskError, listMoveQuestion) as
// any list's move to another space is, where yes isn't the digest of its
// question.
func (wk *Wiki) listShareAsked(user Asker, ref, group, yes string) (l ListInfo, g string, to Owner, active, closed []*Task, err error) {
	if g, err = wk.cleanGroup(user, group); err != nil {
		return
	}
	to = taskmodel.SharedOwner
	if g != "" {
		to = taskmodel.SpaceOwner(g)
	}
	if err = wk.MayPutAt(user, to); err != nil {
		return
	}
	if l, err = wk.listForWrite(user, ref, wk.TaskLists(user)); err != nil {
		return
	}
	switch {
	case !l.Private():
		err = RefuseAs(RefusedUnchanged, msgListSharedAlready, l.Name)
	case l.Name == GeneralListName: // one made before the name was kept
		err = Refuse(msgListNameGeneral)
	case regTaken(wk.TaskFiles.ReadLists(to), l.Name):
		err = RefuseAs(RefusedExists, msgListSharedExists, l.Name)
	}
	if err != nil {
		return
	}
	if active, closed, err = wk.TaskFiles.ReadForWriteLocked(user); err != nil {
		return
	}
	err = wk.leavesAsked(wk.listMoveQuestion(l, slices.Concat(active, closed), to), l.Owner, yes)
	return
}

// CheckShareList: why ShareListOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would
// go on; nothing is written. Make shared…'s dialog says its refusal and
// its question again from it, of the names alone.
func (wk *Wiki) CheckShareList(user Asker, ref, group string) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	_, _, _, _, _, err := wk.listShareAsked(user, ref, group, "")
	return err
}

// ShareListOp makes user's private list ref a shared one, its tasks with
// it: everyone who uses the wiki then sees them, or the members of group
// (cleanGroup: one user is in; "": everyone), once asked and said yes to
// (yes: the digest of its question, listShareAsked). Never the other way.
// What names it follows where every reader sees it there (moveListTo); the
// door holds PagesMu (it writes pages).
func (wk *Wiki) ShareListOp(user Asker, ref, group, yes, suffix string, check ...func(pages []string) error) (string, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	l, g, to, _, _, err := wk.listShareAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	msg := "Share list #" + l.Name
	if g != "" {
		msg += " with the group " + g
	}
	// Shared now, and theirs to manage.
	err = wk.moveListTo(user, l, to, msg+suffix, func(e *taskfiles.List) { e.SetOwners([]string{user.Name}) }, check)
	return ListRef(to, l.Name), err
}

// moveListTo moves the list l with its tasks to the place to, once asked
// and said yes to (the callers), under the task files' lock they hold:
// first what names it (pages, tasks' text, pins) re-pointed to its address
// there where every reader sees it there and in user's personal space, as
// a rename re-points (newListPlan, writeListRefs, pinsFollow); then its
// entry taken from its place's registry into to's (with what made does to
// it), and its tasks moved (moveListTasks), in one commit by user of
// message with what was re-pointed in to that user writes; the rest in
// Zonewiki's commits right after, one per place (listFilesApart). Who
// followed it and sees it there follows it there (listFollowsMoved).
// check (a door's own) is asked as a rename asks it (RenameListOp).
func (wk *Wiki) moveListTo(user Asker, l ListInfo, to Owner, message string, made func(*taskfiles.List), check []func(pages []string) error) error {
	plan, err := wk.newListPlan(user, l, to, l.Name)
	if err != nil {
		return err
	}
	plan.check = check
	from, dest := plan.regs[l.Owner], plan.regs[to]
	entry := from.Find(l.Name)
	if entry == nil || dest.Find(l.Name) != nil {
		return RefuseAs(RefusedConflict, msgListsChanged)
	}
	if err := plan.scanTasks(wk); err != nil {
		return err
	}
	if err := plan.scanPages(wk, user); err != nil {
		return err
	}
	written, failed, err := wk.writeListRefs(user, plan)
	if err != nil {
		return err
	}
	for _, o := range plan.pinsFollow() {
		if failed == nil && o != l.Owner && o != to {
			var path []string
			path, failed = wk.TaskFiles.WriteListsOf(o, plan.regs[o])
			written = append(written, path...)
		}
	}
	// Read after the other tasks' text is written, so the move's write keeps it.
	active, closed, err := wk.TaskFiles.ReadForWriteLocked(user)
	if err = errors.Join(failed, err); err != nil {
		return wk.moveStopped(user, to, written, err)
	}
	plan.ownTextMoved(slices.Concat(active, closed))
	from.Lists = slices.DeleteFunc(from.Lists, func(x *taskfiles.List) bool { return x.Name == l.Name })
	entry.Owner = to
	if made != nil {
		made(entry)
	}
	dest.Lists = append(dest.Lists, entry)
	wk.moveListTasks(user, slices.Concat(active, closed), l, &ListInfo{Name: l.Name, Owner: to}, entry)
	var paths []string
	for _, o := range []Owner{l.Owner, to} {
		path, err := wk.TaskFiles.WriteListsLocked(user, o, plan.regs[o])
		if err != nil {
			return err
		}
		paths = append(paths, path...)
	}
	mine, theirs := wk.listFilesApart(user, to, written)
	if err := wk.TaskFiles.WriteBothLocked(user, active, closed, message, append(paths, mine...)...); err != nil {
		return err
	}
	wk.listFollowsMoved(l.Owner, l.Name, to, l.Name) // followed there by who sees it there
	return NotCommitted(wk.commitApart(user, "Re-point links and pins to a moved list", theirs))
}

// moveStopped: a list's move to the place to that stopped (err) once
// what names it was re-pointed (written): as a rename stops, the rest isn't
// done, and the list stays where it was; what was written is committed as
// Zonewiki's, one commit per place (commitApart: the move, user's, wasn't
// made), naming the list's address there, which names no list until it is
// moved again. err, and why a commit failed.
func (wk *Wiki) moveStopped(user Asker, to Owner, written []string, err error) error {
	mine, theirs := wk.listFilesApart(user, to, written)
	if len(mine) > 0 {
		theirs = append(theirs, placeFiles{place: wk.OwnerPlace(to), files: mine})
	}
	return errors.Join(err, NotCommitted(wk.commitApart(user, "Re-point links and pins to a moved list", theirs)))
}

// PinListOp pins the list user names ref ("1": last), makes it their first
// pinned list ("first"), or unpins it ("0"). The pins are the user's own
// (their registry); without users the wiki's.
func (wk *Wiki) PinListOp(user Asker, ref, pin string) error {
	owner := wk.pinOwner(user)
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return err
	}
	if wk.LacksPrivate(user) {
		return RefuseAs(RefusedReadOnly, msgNoPrivate)
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	lists := wk.TaskLists(user)
	l, ok := ResolveList(ref, lists)
	if !ok {
		return RefuseAs(RefusedNotFound, MsgNoList, CleanList(ref))
	}
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	is := func(r string) bool { x, ok := ResolveList(r, lists); return ok && x.Ref == l.Ref }
	msg := "Pin list #" + l.Name
	switch pin {
	case "0":
		reg.Pinned = slices.DeleteFunc(reg.Pinned, is)
		msg = "Unpin list #" + l.Name
	case "1":
		if !slices.ContainsFunc(reg.Pinned, is) {
			reg.Pinned = append(reg.Pinned, l.Ref)
		}
	case "first":
		reg.Pinned = append([]string{l.Ref}, slices.DeleteFunc(reg.Pinned, is)...)
		msg = "Pin list #" + l.Name + " first"
	default:
		return Refuse(msgListPinInvalid)
	}
	reg.PinsSet = true
	path, err := wk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return wk.CommitLists(user, msg, path)
}

// PinOrderOp puts user's pinned lists in the order refs names them (the
// row's pills, dragged): the pinned lists among refs first, as named, then
// the pinned ones it leaves out, as they were. Nothing is pinned or unpinned by it; an order that is the one
// they have writes nothing.
func (wk *Wiki) PinOrderOp(user Asker, refs []string) error {
	owner := wk.pinOwner(user)
	if err := wk.MayWriteTasksAt(user, wk.OwnerPlace(owner)); err != nil {
		return err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	lists := wk.TaskLists(user)
	var was, now []string
	for _, l := range wk.PinnedLists(user, lists) {
		was = append(was, l.Ref)
	}
	for _, ref := range refs {
		if l, ok := ResolveList(CleanList(ref), lists); ok && slices.Contains(was, l.Ref) && !slices.Contains(now, l.Ref) {
			now = append(now, l.Ref)
		}
	}
	for _, ref := range was {
		if !slices.Contains(now, ref) {
			now = append(now, ref)
		}
	}
	if slices.Equal(was, now) {
		return nil
	}
	reg, err := wk.TaskFiles.ReadListsStrict(owner)
	if err != nil {
		return err
	}
	reg.Pinned, reg.PinsSet = now, true
	path, err := wk.TaskFiles.WriteListsLocked(user, owner, reg)
	if err != nil {
		return err
	}
	return wk.CommitLists(user, "Reorder the pinned lists", path)
}

// placeWords: a list's place as a commit or a message says it: "everyone",
// "the group dev".
func placeWords(owner Owner) said {
	if g, ok := owner.Group(); ok {
		return msgListPlaceGroup.With(g)
	}
	return msgSpaceMain.With()
}

// SetListPlaceOp moves the shared or group's list user names ref, with its
// tasks, to the place group says (cleanGroup: a group user is in; "":
// everyone's), for who manages it (CanManageList): its entry goes to that
// place's registry and its tasks' files to that place's folder, in one
// commit. It asks first (AskError, listMoveQuestion: who will see it, who
// no longer will), until yes is the digest of that question
// (AskError.Digest; a question changed since asks again); tasks given to
// someone who no longer sees them keep their names and count as no one's
// (AssigneeGone). What names it follows where every reader sees it there
// (moveListTo); the door holds PagesMu (it writes pages). Returns the
// list's address there (ListRef).
func (wk *Wiki) SetListPlaceOp(user Asker, ref, group, yes, suffix string, check ...func(pages []string) error) (string, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	l, to, _, _, err := wk.listPlaceAsked(user, ref, group, yes)
	if err != nil {
		return "", err
	}
	return ListRef(to, l.Name), wk.moveListTo(user, l, to, "Move list #"+l.Name+" to "+placeWords(to).String()+suffix, nil, check)
}

// CheckListPlace: why SetListPlaceOp of the same list and group would be
// refused or asked first (its AskError, no yes given), nil when it would go
// on; nothing is written. Who sees…'s dialog says its refusal and its
// question again from it, of the names alone.
func (wk *Wiki) CheckListPlace(user Asker, ref, group string) error {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	_, _, _, _, err := wk.listPlaceAsked(user, ref, group, "")
	return err
}

// listPlaceAsked: the list user names ref and the place group says, as
// SetListPlaceOp asks to move it there, under the task files' lock, which
// the caller holds; with the tasks read for the write. Refused where it
// can't go there, asked first (AskError, listMoveQuestion) where yes is
// not the digest of its question.
func (wk *Wiki) listPlaceAsked(user Asker, ref, group, yes string) (l ListInfo, to Owner, active, closed []*Task, err error) {
	if l, err = wk.listForManage(user, ref, wk.TaskLists(user)); err != nil {
		return
	}
	if l.Private() {
		err = Refuse(msgListPlacePrivate, l.Name)
		return
	}
	g, err := wk.cleanGroup(user, group)
	if err != nil {
		return
	}
	to = taskmodel.SharedOwner
	if g != "" {
		to = taskmodel.SpaceOwner(g)
	}
	if err = wk.MayPutAt(user, to); err != nil {
		return
	}
	if to == l.Owner {
		err = RefuseAs(RefusedUnchanged, msgListPlaceUnchanged, l.Name, placeWords(to))
		return
	}
	// A place's general is the one its tasks fall back to: it stays there,
	// even where it would go to a place that has none.
	if l.Name == GeneralListName {
		err = Refuse(msgListPlaceGeneral)
		return
	}
	if regTaken(wk.TaskFiles.ReadLists(to), l.Name) {
		err = Refuse(msgListPlaceTaken, l.Name, placeWords(to))
		return
	}
	if active, closed, err = wk.TaskFiles.ReadForWriteLocked(user); err != nil {
		return
	}
	err = wk.leavesAsked(wk.listMoveQuestion(l, slices.Concat(active, closed), to), l.Owner, yes)
	return
}

// AskError: an operation that wants a yes first: what it would do, said;
// the door asks, and calls again confirmed. As an error it says its
// Text. facts: what the question stands for beyond its words, which its
// yes is to as well ("" for none): a move's every page and everyone it
// takes them from and to by name, and the lists it goes between with
// their roles (moveQuestion), where its words say a few of them.
type AskError struct {
	said
	facts string
	name  string // what a yes to a move names (Yes): where the task or list goes; "" for other questions
}

// Text: the question for the user, the key's text with its values.
func (e *AskError) Text() string { return e.said.String() }

func (e *AskError) Error() string { return e.Text() }

// Digest: what the yes to the question carries of it: the digest
// (QuestionDigest) of its text and its facts, so a yes is to the facts
// the question stood for, not only to its words.
func (e *AskError) Digest() string { return QuestionDigest(e.digested()) }

// Confirm: the yes a door sends back to the question, of a move to the
// name to (ConfirmValue of its text and its facts).
func (e *AskError) Confirm(to string) string { return ConfirmValue(to, e.digested()) }

// Yes: the yes a door sends back to the question of a task's or a list's
// move to another space (spaceMoveQuestion), of the name it goes to: the
// list's address (Confirm of that name).
func (e *AskError) Yes() string { return e.Confirm(e.name) }

// digested: what Digest is of: the text, and its facts after it.
func (e *AskError) digested() string {
	if e.facts == "" {
		return e.Text()
	}
	return e.Text() + "\n\n" + e.facts
}

// SetListSettingsOp changes the settings of the list user names ref: set
// maps a setting (ListSettingKeys) to its value, "" taking it out.
func (wk *Wiki) SetListSettingsOp(user Asker, ref string, set map[string]string) error {
	set, err := CheckEmbedSettings(set, ListSettingKeys)
	if err != nil {
		return err
	}
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	l, err := wk.listForManage(user, ref, wk.TaskLists(user))
	if err != nil {
		return err
	}
	reg, err := wk.TaskFiles.ReadListsStrict(l.Owner)
	if err != nil {
		return err
	}
	entry := reg.Find(l.Name)
	if entry == nil {
		return RefuseAs(RefusedConflict, msgListsChanged)
	}
	for k, v := range set {
		if v == "" {
			delete(entry.Settings, k)
		} else {
			entry.Settings[k] = v
		}
	}
	path, err := wk.TaskFiles.WriteListsLocked(user, l.Owner, reg)
	if err != nil {
		return err
	}
	return wk.CommitLists(user, "Change the settings of list #"+l.Name, path)
}
