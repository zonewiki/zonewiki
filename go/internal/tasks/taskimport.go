// Tasks brought in whole (docs/spec/tasks.md, Export and import):
// ImportTasksOp, which adds an export's tasks. It takes the page lock's
// value (ph), so the route /api/tasks/import calls it under it.

package tasks

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// readWithIDsLocked: what an import reads under the task files' lock: the
// tasks user sees, for a write, and every owner's ids (IDsLocked: ids stay
// unique across the files; refused while a file of any owner can't be
// read).
func (tk *Tasks) readWithIDsLocked(user access.Asker) (active, closed []*access.Task, ids map[string]bool, err error) {
	if active, closed, err = tk.TaskFiles.ReadForWriteLocked(user); err != nil {
		return nil, nil, nil, err
	}
	if ids, err = tk.TaskFiles.IDsLocked(); err != nil {
		return nil, nil, nil, err
	}
	return active, closed, ids, nil
}

// placedToPut: place puts the task t where it goes (placeImported; true
// where that is user's Inbox though it asked for another place), then user
// is asked whether they may put a task there (MayPutAt); refused where
// either refuses.
func (tk *Tasks) placedToPut(user access.Asker, t *access.Task, place func() (diverted bool, err error)) (bool, error) {
	diverted, err := place()
	if err != nil {
		return false, err
	}
	return diverted, tk.MayPutAt(user, t.Owner)
}

// importMax: the most tasks one import takes.
const importMax = 10000

// importedTag: the tag of a task an import put into the Inbox though it had
// asked for another place, or, being shared, for none (placeSnapshot), to
// find such tasks by and move them on together.
const importedTag = "imported"

// importIDRE: an id an imported task may keep (a UUID, as Zonewiki makes them).
var importIDRE = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// ImportTasksOp adds an export's tasks for user. file is what the export
// wrote ({zone_tasks: 1, …, tasks}, or a bare list of tasks); list the list
// imported into (its ref), where the tasks go, and tag and newTags the
// params of that view, whose tags they get as a new task there would
// (NewTaskTags). Without list (All tasks, a tag's view) a task goes into
// the list it names, or, where user sees no such list, into their Inbox,
// tagged importedTag (placeSnapshot), never into a list it didn't name. A
// task exported private stays private wherever it is imported: into a
// shared list it goes to the user's Inbox instead; one with no private
// folder (an anonymous visitor) leaves it out. A task keeps its id, and one whose id is here already is skipped,
// so the same file imported twice adds nothing. also: more tags for them,
// the user's own for this import.
// Refused, nothing written, for one who may write no tasks, a file that
// isn't an export or holds a task that can't be read, a list user may not
// write, a task file or list that can't be read, or a task that needs an
// Inbox user has none of (inboxRefused). The added tasks are written in
// one commit, each store's part with the number that came into it
// (importSays), and noted as user's to delete again (noteBrought). What it
// did, as Imported says. Under the page lock (ph), so no task lands in a
// space while it ends.
func (tk *Tasks) ImportTasksOp(ph shared.PagesHeld, user access.Asker, file json.RawMessage, list, tag, newTags, also string) (Imported, error) {
	if err := tk.CheckHeld(ph, "ImportTasksOp"); err != nil {
		return Imported{}, err
	}
	if err := tk.MayWriteTasks(user); err != nil {
		return Imported{}, err
	}
	snaps, add, err := importAsked(file, tag, newTags, also)
	if err != nil {
		return Imported{}, err
	}
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	to, err := tk.importTargetOf(user, list)
	if err != nil {
		return Imported{}, err
	}
	plan, err := tk.planImport(user, snaps, add, to)
	if err != nil {
		return Imported{}, err
	}
	ids := plan.got.IDs
	isAdded := tasklogic.IDSet(ids)
	added := tasklogic.SelectTasks(slices.Concat(plan.active, plan.closed), func(t *access.Task) bool { return isAdded[t.ID] })
	// The undo deletes them again (mayDeleteTask).
	tk.noteBrought(user.Name, added)
	if len(ids) > 0 {
		if err := tk.TaskFiles.WriteBothSaidLocked(user, plan.active, plan.closed, commitwords.TasksImported.Say(strconv.Itoa(len(ids))), tk.importSays(added)); err != nil {
			return Imported{}, err
		}
	}
	return plan.got, nil
}

// Imported: what ImportTasksOp did. IDs, the added tasks', in the file's
// order, for the notice's Undo (batch-delete); Skipped, how many it left
// out because their id is here already; Elsewhere, how many because their
// id's files are in another space's folder, or may be
// (TaskFolderElsewhere): never which; Private, how many it left out
// because they were exported private and the importer has no private
// folder to keep them in (an anonymous visitor's import); Inbox, how many
// went to the importer's Inbox, tagged importedTag, though they had asked
// for another place (placeImported); Unassigned, how many others lost their
// assignee.
// Open to the doors as a type they are handed.
//
//zone:door
type Imported struct {
	IDs                                            []string
	Skipped, Elsewhere, Private, Unassigned, Inbox int
}

// importSays: what each store's part of an import that adds the tasks added
// says: how many came into that store, never how many the importer brought
// in all, which its readers aren't to learn; TasksChanged for a store none
// came into.
func (tk *Tasks) importSays(added []*access.Task) taskfiles.PartWords {
	in := map[storage.StoreKey]int{}
	for _, t := range added {
		if key, _, ok := tk.StoreOf(tk.registryRel(t.Owner)); ok {
			in[key]++
		}
	}
	return func(key storage.StoreKey) commitwords.Subject {
		if in[key] == 0 {
			return commitwords.TasksChanged.Say()
		}
		return commitwords.TasksImported.Say(strconv.Itoa(in[key]))
	}
}

// notExport: the refusal of a file that isn't one of tasks exported from
// Zonewiki, or holds a task that can't be read.
func notExport() error { return refusal.Refuse(msgTaskNotExport) }

// importAsked: what an import asks, before any lock: the tasks of its file
// (an export's, or a bare list), at most importMax, and the tags they get
// (newTags, else those of tag as a new task in that view gets them, and
// also, the user's own for this import).
func importAsked(file json.RawMessage, tag, newTags, also string) (snaps []json.RawMessage, add []string, err error) {
	snaps, ok := jsonobj.As[[]json.RawMessage](file)
	if !ok {
		export, isObj := jsonobj.As[jsonobj.Obj](file)
		if snaps, ok = jsonobj.As[[]json.RawMessage](export["tasks"]); !isObj || !ok {
			return nil, nil, notExport()
		}
	}
	if len(snaps) > importMax {
		return nil, nil, refusal.Refuse(msgTaskImportTooMany, importMax)
	}
	add = taskmodel.CleanTags(strings.Split(newTags, ","))
	if len(add) == 0 {
		add = tasksyntax.NewTaskTags(tasksyntax.ParseTasksParams("tag=" + strings.Join(strings.Fields(tag), "")))
	}
	// also: tags of the user's own for this import, to find its tasks by.
	add = taskmodel.CleanTags(append(add, strings.Split(also, ",")...))
	return snaps, add, nil
}

// importTarget: where an import's tasks go: into the list shown (list),
// into the Inbox (inbox), or, with neither, each where its own list says
// (lists: those the user sees).
type importTarget struct {
	list  *tasksyntax.ListInfo
	inbox bool
	lists map[string]tasksyntax.ListInfo
}

// importTargetOf: where the tasks of user's import into the list ref (""
// none) go, under the task files' lock, which the caller holds: refused
// when ref is no list user may write, or one that can't be read
// (ListUnread).
func (tk *Tasks) importTargetOf(user access.Asker, ref string) (importTarget, error) {
	to := importTarget{lists: tk.TaskLists(user)}
	to.inbox = tasksyntax.IsInbox(ref, to.lists)
	if to.inbox {
		if err := tk.inboxRefused(user); err != nil {
			return importTarget{}, err
		}
	}
	if ref := tasksyntax.CleanList(ref); ref != "" && !to.inbox {
		l, ok := tasksyntax.ResolveList(ref, to.lists)
		if !ok || !tk.CanSeeList(user, l) {
			if err := tk.ListUnread(user, ref); err != nil {
				return importTarget{}, err // it may be there
			}
			return importTarget{}, refusal.Refuse(shared.MsgNoList, ref)
		}
		if err := tk.MayWriteTasksAt(user, tk.OwnerPlace(l.Owner)); err != nil {
			return importTarget{}, err
		}
		to.list = &l
	}
	return to, nil
}

// taskImport: what an import will add, worked out under the task files'
// lock and not yet written (planImport): the open and closed tasks user
// writes, the imported ones among them; and what the import does
// (Imported).
type taskImport struct {
	got            Imported
	active, closed []*access.Task
}

// planImport: the tasks of snaps as user's import adds them to, with the
// tags add, each placed as to says (placeImported), read under the task
// files' lock, which the caller holds until it is written. A task keeps its
// id unless it is no UUID; one whose id is here already is skipped, or whose
// id's files are in another space (importSkips), as is one exported
// private when user has no private folder. It writes no
// file; refused when a task can't be read.
func (tk *Tasks) planImport(user access.Asker, snaps []json.RawMessage, add []string, to importTarget) (*taskImport, error) {
	active, closed, existing, err := tk.readWithIDsLocked(user)
	if err != nil {
		return nil, err
	}
	plan := &taskImport{got: Imported{IDs: []string{}}}
	others := map[string]bool{} // by id: the task isn't as Zonewiki had it
	for _, s := range snaps {
		snap, _ := jsonobj.As[jsonobj.Obj](s)
		t, err := tk.importedTask(user, snap)
		if err != nil {
			return nil, err
		}
		if t == nil {
			plan.got.Private++
			continue
		}
		// An admin's import keeps the file's names and series (a wiki
		// moved, a backup put back); anyone else's only their own.
		known := tk.knownTask(t)
		if !tk.AdminWrites(user) {
			tk.checkArrived(user.Name, t)
		}
		// Where it would go is asked before its id: who may not put a task
		// there is told the same whether a task of that id is there or not.
		diverted, err := tk.placedToPut(user, t, func() (bool, error) { return tk.placeImported(user, t, snap, to) })
		if err != nil {
			return nil, err
		}
		if tk.importSkips(t, existing, &plan.got) {
			continue
		}
		existing[strings.ToLower(t.ID)] = true
		others[t.ID] = !known
		t.Tags = tasksyntax.Retag(t.Tags, add, nil)
		tk.importedInto(user, t, !known || !tk.inListOf(user, t, snap))
		// Imported as no one's, though the file names someone (who can't be
		// given tasks here, or the task is private now), and said so: for
		// the Inbox's diverted ones with their number.
		who, _ := jsonobj.As[string](snap["assignee"])
		switch {
		case diverted:
			t.Tags = tasksyntax.Retag(t.Tags, []string{importedTag}, nil)
			plan.got.Inbox++
		case t.Assignee == "" && taskmodel.CleanAssignee(who) != "":
			plan.got.Unassigned++
		}
		if t.IsOpen() {
			active = append(active, t)
		} else {
			closed = append(closed, t)
		}
		plan.got.IDs = append(plan.got.IDs, t.ID)
	}
	tk.forgetDeleted(others)
	plan.active, plan.closed = active, closed
	return plan, nil
}

// importedInto: the task t comes into its list by user's import: its
// assignee as any write takes one, one who writes in the list's space, also
// where the task comes back as Zonewiki had it, since the file may name
// another list than it had. anew: it doesn't come back so, into the list its
// file names, and its history says it came in (logListed).
func (tk *Tasks) importedInto(user access.Asker, t *access.Task, anew bool) {
	if !t.Private() && tk.AssigneeGone(t) {
		t.Assignee = ""
	}
	if anew {
		tk.logListed(t, user.Name)
	}
}

// inListOf: the imported task t was put into the list its file, snap, names.
func (tk *Tasks) inListOf(user access.Asker, t *access.Task, snap jsonobj.Obj) bool {
	private := jsonobj.True(snap["private"])
	ref, _ := jsonobj.As[string](snap["list"])
	home, readable := tk.snapshotHome(user, snap, private)
	owner, name, named := tasksyntax.AddressedList(ref, home, tk.InboxOwner(user))
	return readable && named && owner == t.Owner && name == t.List
}

// importSkips: the import leaves t out, counted in got: its id is one of
// existing, or its id's files are another space's (TaskFolderElsewhere).
func (tk *Tasks) importSkips(t *access.Task, existing map[string]bool, got *Imported) bool {
	switch {
	case existing[strings.ToLower(t.ID)]:
		got.Skipped++
	case tk.TaskFolderElsewhere(t.ID, t.Owner):
		got.Elsewhere++
	default:
		return false
	}
	return true
}

// importedTask: the task an import makes of snap (sanitizeSnapshot), with
// a new id unless the file's is a UUID; nil when it was exported private
// and user has no private folder to keep it in (snapshotPrivate), which the
// import leaves out and counts. Refused when snap is no task, or doesn't
// say readably who may see it (audienceUnread).
func (tk *Tasks) importedTask(user access.Asker, snap jsonobj.Obj) (*access.Task, error) {
	t := tk.sanitizeSnapshot(snap)
	if t == nil || audienceUnread(snap) {
		return nil, notExport()
	}
	if jsonobj.True(snap["private"]) && tk.PrivateFolder(user) == "" {
		return nil, nil
	}
	if id, _ := jsonobj.As[string](snap["id"]); !importIDRE.MatchString(id) {
		t.ID = tasklogic.UUID4()
	}
	return t, nil
}

// audienceUnread: who may see the task snap can't be told: its "private" is
// neither true, false nor null, or that word or "space" is written in
// another case. Never read as shared, or as the main space's. A "list" in
// another case needs no refusal: without its list a task goes into the Inbox.
func audienceUnread(snap jsonobj.Obj) bool {
	for key, raw := range snap {
		for _, word := range []string{"private", "space"} {
			if key != word && strings.EqualFold(key, word) {
				return true
			}
		}
		if _, ok := jsonobj.As[bool](raw); key == "private" && !ok && !jsonobj.IsNull(raw) {
			return true
		}
	}
	return false
}

// placeImported: the list and owner of the imported task t (snap, as the
// file has it) as to says: into the list shown, into the importer's Inbox
// (intoInbox), or, in a view of neither, where its own list says
// (placeSnapshot). A task exported private stays private, wherever it is
// imported: into a shared list it goes to the importer's Inbox instead; one
// with no private folder is refused it (snapshotPrivate). diverted: it is
// in the Inbox, and neither the view nor the task asked for that.
func (tk *Tasks) placeImported(user access.Asker, t *access.Task, snap jsonobj.Obj, to importTarget) (diverted bool, err error) {
	into := to.list
	private, err := tk.snapshotPrivate(user, snap)
	switch {
	case err != nil:
		return false, err
	case to.inbox:
		return false, tk.intoInbox(user, t)
	case into == nil:
		return tk.placeSnapshot(user, t, snap, to.lists)
	case private && !into.Private():
		return true, tk.intoInbox(user, t)
	}
	t.List, t.Owner = into.Name, into.Owner
	if into.Private() {
		t.Assignee = "" // a private task has no assignee
	}
	return false, nil
}
