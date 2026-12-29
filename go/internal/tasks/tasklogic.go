// What Zonewiki does with tasks beyond keeping them: a series' next occurrence,
// completing and reopening, history and comments, a rename followed in the
// tasks' links, and what pages need from tasks (links to pages, [[task:…]]
// references). A task is a *Task (package taskmodel); its files, their lock
// and their writes are package taskfiles' (TaskFiles, below).

package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// CatchUpTasks: the task store's CatchUp. Of the task files paths, each
// that a task write left uncommitted, its commit failed (its draft,
// Draft, asked of these files alone: another space's that can't be read
// is no matter here), is committed on its own in its writer's name, Zonewiki's
// for its own (LandTaskDrafts). Best effort: where the commit fails
// (logged), the write goes on as it did before there was a catch-up,
// its own commit taking the leftover in; not a way around anything,
// since that is all a write did before, and refusing would leave a file
// whose leftover a hook rejects written by nobody again, not even to
// fix it. One made that isn't known to be on disk stops the write all the
// same: its own Land refuses then (gitstore's KeptUnsynced). Where the writers can't be read, though, the write is refused
// (PendingUnknown): it would land another's leftover in its own
// writer's name. So it is where a file holds a moved task's old copy, which the
// write drops, that the history lacks (oldCopyUnkept): that file is committed
// too, in Zonewiki's name where no writer is noted for the file, and the write
// refused where the history lacks the copy still, as the text would be nowhere
// then.
func (tk *Tasks) CatchUpTasks(paths []string) error {
	if !tk.Cfg.Caps.History {
		return nil // no version to commit a leftover to, no draft noted
	}
	byAuthor := map[string][]string{}
	unkept := map[string]string{} // path -> rel
	for _, path := range paths {
		rel, ok := tk.WikiRel(path)
		if !ok {
			continue
		}
		lacks := tk.oldCopyUnkept(rel, path)
		if lacks {
			unkept[path] = rel
		}
		d, err := tk.Draft(rel)
		if err != nil {
			return shared.PendingUnknown(err)
		}
		if lacks || len(d.Writers) > 0 || !d.Since.IsZero() { // noted; no writer: Zonewiki's own
			byAuthor[d.Writer()] = append(byAuthor[d.Writer()], path)
		}
	}
	tk.LandTaskDrafts(byAuthor, true) // its errors logged: the write goes on (above)
	for path, rel := range unkept {
		if tk.oldCopyUnkept(rel, path) {
			oplog.Logf("%s holds a moved task's old copy the history lacks, and couldn't be committed: a write that would drop it is refused", rel)
			return pagefiles.NotCommittedFirst("a task file changed by hand", errors.New("see Zonewiki's log"))
		}
	}
	return nil
}

// keepTaskText: the task store's KeepText. Each task file of held whose tasks
// given the newest version doesn't have as they are is committed as it lies, in
// the name of who left it so, Zonewiki's where none is noted (a hand edit). An
// error where the history lacks one still, or can't say: the write that
// would drop it is refused. False, and no error, without a history.
func (tk *Tasks) keepTaskText(held map[string][]*access.Task) (kept bool, err error) {
	if !tk.Cfg.Caps.History {
		return false, nil
	}
	lacking := func() (paths []string) {
		for _, path := range tasksyntax.SortedKeys(held) {
			rel, _ := tk.WikiRel(path)
			head, ok := parseTaskText(tk.taskFileAtHead(rel))
			if !ok || slices.ContainsFunc(held[path], func(t *access.Task) bool { return !slices.ContainsFunc(head, t.Same) }) {
				paths = append(paths, path)
			}
		}
		return paths
	}
	byAuthor := map[string][]string{}
	for _, path := range lacking() {
		rel, _ := tk.WikiRel(path)
		d, err := tk.Draft(rel)
		if err != nil {
			return false, shared.PendingUnknown(err)
		}
		byAuthor[d.Writer()] = append(byAuthor[d.Writer()], path)
	}
	if len(byAuthor) == 0 {
		return true, nil
	}
	tk.LandTaskDrafts(byAuthor, true) // its errors logged; what counts is what the history has then
	if left := lacking(); len(left) > 0 {
		oplog.Logf("%s: different tasks of one id that the history lacks, and couldn't be committed: a write that would drop one is refused", strings.Join(left, ", "))
		return false, pagefiles.NotCommittedFirst("a task file changed by hand", errors.New("see Zonewiki's log"))
	}
	return true, nil
}

// oldCopyUnkept: whether the task file rel (at path) holds the old copy of a
// task an open move hides (taskfiles.OpenMove) otherwise than the newest
// version has it, or that can't be told: then a write that drops it would lose
// text no version has. That version is read only where the file holds one.
func (tk *Tasks) oldCopyUnkept(rel, path string) bool {
	if open, _, err := tk.TaskFiles.OldCopyAt(rel); err != nil || !open {
		return err != nil
	}
	seen, err := tk.TaskFiles.ReadStrict(path)
	now, okNow := parseTaskText(tk.taskFileNow(rel))
	if err != nil || !okNow {
		return true
	}
	hidden := slices.DeleteFunc(now, func(t *access.Task) bool {
		return slices.ContainsFunc(seen, func(x *access.Task) bool { return x.ID == t.ID })
	})
	if len(hidden) == 0 {
		return false
	}
	head, _ := parseTaskText(tk.taskFileAtHead(rel)) // none where it can't be told
	return slices.ContainsFunc(hidden, func(t *access.Task) bool { return !slices.ContainsFunc(head, t.Same) })
}

// parseTaskText: the tasks of a task file's text, none of an empty one; false
// where ok is (the text couldn't be read) or it is no task list.
func parseTaskText(text string, ok bool) ([]*access.Task, bool) {
	if !ok || strings.TrimSpace(text) == "" {
		return nil, ok
	}
	return taskmodel.Parse([]byte(text))
}

// LandTaskDrafts: the task files of byAuthor (a writer, "" for Zonewiki
// itself -> their paths), each writer's committed on their own in their
// name, naming the tasks they hold otherwise than HEAD does, as a task
// write's commit would have. A file whose tasks can't be read is
// committed in its writer's name all the same, apart and without Task:
// lines (what changed isn't known, who wrote it is), never left for
// another writer's commit. Committed as they are, through the task
// store's Land (a Landing of Also, under the commit lock, the trailers
// its own). One writer's error stops no other's: each is
// logged and all are returned joined. keep: for a write over them
// (storage.Landing's Keep).
func (tk *Tasks) LandTaskDrafts(byAuthor map[string][]string, keep bool) error {
	var errs []error
	for _, author := range tasksyntax.SortedKeys(byAuthor) {
		var ids []string
		var read, unread []string
		for _, path := range byAuthor[author] {
			changed, err := tk.taskFileChangedIDs(path)
			if err != nil {
				oplog.Logf("the change of %s not in git yet is committed without the tasks it changed: %v", path, err)
				errs = append(errs, err)
				unread = append(unread, path)
				continue
			}
			read = append(read, path)
			ids = append(ids, changed...)
		}
		slices.Sort(ids)
		said := commitwords.TasksUncommittedSaved.Say()
		land := func(ids, paths []string) {
			var rels []string
			for _, path := range paths {
				if rel, ok := tk.WikiRel(path); ok {
					rels = append(rels, rel)
				}
			}
			if len(rels) == 0 {
				return
			}
			touches := make(taskfiles.Touches, len(ids)) // each kept in any of rels, which it doesn't say
			for i, id := range ids {
				touches[i] = taskfiles.Touch{ID: id, Rels: rels}
			}
			if _, err := tk.TaskFiles.Land(author, said, nil, touches, storage.Landing{Also: rels, Keep: keep}); err != nil { // logged by LandWrites
				errs = append(errs, err)
			}
		}
		land(slices.Compact(ids), read)
		land(nil, unread)
	}
	return errors.Join(errs...)
}

// taskFileAtHead: the task file rel as the newest version has it, ""
// where that has none (new since); ok false where the history couldn't
// say, or has no version yet (as git could show no HEAD).
func (tk *Tasks) taskFileAtHead(rel string) (text string, ok bool) {
	_, h, err := tk.HistoryOfRel(rel) // its store's: a file in no store is new since
	if errors.Is(err, storage.ErrNotExist) {
		return "", true
	} else if err != nil {
		return "", false
	}
	ctx := context.Background()
	head, err := h.Head(ctx)
	if err != nil || head == "" {
		return "", false
	}
	text, err = h.TextAt(ctx, head, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", true
	}
	return text, err == nil
}

// taskFileNow: the task file rel's text as the task store holds it now,
// "" where it isn't there; ok false where the store couldn't say.
func (tk *Tasks) taskFileNow(rel string) (text string, ok bool) {
	f, err := tk.TaskFiles.Storage().Open(context.Background(), rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", true
	} else if err != nil {
		return "", false
	}
	defer f.Close()
	raw, err := io.ReadAll(f)
	return string(raw), err == nil
}

// taskFileChangedIDs: the ids of the tasks the task file path holds
// otherwise than HEAD has it, by the tasks' text (a task added, changed,
// moved or gone; all of a file new since HEAD), the file read through the
// task store (taskFileNow); none for a lists.json. An error where HEAD's text or the file's
// can't be read or parsed: what changed isn't known.
func (tk *Tasks) taskFileChangedIDs(path string) ([]string, error) {
	parse := func(text string, ok bool) (map[string]*access.Task, bool) {
		tasks := map[string]*access.Task{}
		list, ok := parseTaskText(text, ok)
		for _, t := range list {
			tasks[t.ID] = t
		}
		return tasks, ok
	}
	rel, _ := tk.WikiRel(path)
	if _, lists := tk.TaskFiles.ListsOwner(rel); lists {
		return nil, nil
	}
	before, okBefore := parse(tk.taskFileAtHead(rel))
	after, okAfter := parse(tk.taskFileNow(rel))
	if !okBefore || !okAfter {
		return nil, fmt.Errorf("%s: its tasks in HEAD or in the store couldn't be read", rel)
	}
	var ids []string
	for id, t := range after {
		if b := before[id]; b == nil || !b.Same(t) {
			ids = append(ids, id)
		}
	}
	for id := range before {
		if after[id] == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// ClosedYearsIn: the years with closed tasks in scope (a list, or ""
// for all) that user sees, newest first; this year always.
func (tk *Tasks) ClosedYearsIn(user access.Asker, scope string) []string {
	lists := tk.TaskLists(user)
	return tk.TaskFiles.ClosedYears(user, tk.ScopeFilter(user, scope, lists))
}

// TasksWord: the word of the tasks user's views of scopes hold
// (TaskFiles.Word): another one after a write to a list one of them shows,
// to the user's Inbox, or to a registry they read; not after a write to a
// list none of them shows, nor to another user's own tasks. A scope that
// is every task ("": All tasks, a tag's view), My tasks or several lists
// takes every list the user sees; no scope at all is every task.
func (tk *Tasks) TasksWord(user access.Asker, scopes ...string) string {
	every := []taskfiles.Place{}
	for _, o := range tk.TaskFiles.Owners(user) {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	lists := tk.TaskLists(user)
	var places []taskfiles.Place
	for _, scope := range scopes {
		l, ok := tasksyntax.ResolveList(scope, lists)
		switch {
		case ok:
			places = append(places, taskfiles.Place{Owner: l.Owner, List: l.Name})
		case scope != "" && tasksyntax.IsInbox(scope, lists):
			places = append(places, taskfiles.Place{Owner: tk.InboxOwner(user)})
		default:
			return tk.TaskFiles.Word(user, every)
		}
	}
	if len(places) == 0 {
		return tk.TaskFiles.Word(user, every)
	}
	// The registries the user reads, whatever the lists: a list made, a pin.
	for _, o := range tk.TaskFiles.Owners(user) {
		places = append(places, taskfiles.Place{Owner: o})
	}
	return tk.TaskFiles.Word(user, places)
}

// placeSnapshot: where a task from a snapshot (an export's)
// goes for user, in a view of no list: the list its address names ("list",
// ListRef; a plain name is read in the place snapshotHome says), when user
// sees that list and it is as private as the snapshot says the task was;
// otherwise user's Inbox (intoInbox), so a task is never in a wider place
// than its file names. A private task has no assignee. A list that can't be
// read is refused (ListUnread), never taken for gone. diverted: it is in the
// Inbox though it didn't ask for it (asksInbox). user is asked by the caller
// whether they may put a task there (MayPutAt).
func (tk *Tasks) placeSnapshot(user access.Asker, t *access.Task, snap jsonobj.Obj, lists map[string]tasksyntax.ListInfo) (diverted bool, err error) {
	private, err := tk.snapshotPrivate(user, snap)
	if err != nil {
		return false, err
	}
	ref, _ := jsonobj.As[string](snap["list"])
	home, readable := tk.snapshotHome(user, snap, private)
	owner, name, named := tasksyntax.AddressedList(ref, home, tk.InboxOwner(user))
	if named && readable {
		l, found, err := tk.snapshotList(user, owner, name, private, lists)
		if err != nil {
			return false, err
		}
		if found {
			t.List, t.Owner = l.Name, l.Owner
			if t.Private() {
				t.Assignee = ""
			}
			return false, nil
		}
	}
	return !asksInbox(snap["list"], private), tk.intoInbox(user, t)
}

// snapshotHome: the place a snapshot's plain list name is read in: user's
// own of a private task; else the space its "space" names, as a snapshot
// from before addresses wrote it: the main space where that is missing,
// null, "" or "main". False where a shared task's "space" is a user's own
// ("~/u/home") or no text: which list it means can't be told, and never is
// it the main space's of that name.
func (tk *Tasks) snapshotHome(user access.Asker, snap jsonobj.Obj, private bool) (access.Owner, bool) {
	space, text := jsonobj.As[string](snap["space"])
	switch {
	case private:
		return tk.InboxOwner(user), true
	case !text && !snap.Null("space") || strings.HasPrefix(space, "~/"):
		return taskmodel.SharedOwner(), false
	case space == "" || space == place.MainSpaceFile:
		return taskmodel.SharedOwner(), true
	}
	return taskmodel.SpaceOwner(space), true
}

// asksInbox: a task whose list is list in its file, and private as it says,
// asks for the Inbox: by its name (IsInbox), or, a private one, by naming no
// list, which is where such a task is. A list that is no text asks for a
// place that can't be told.
func asksInbox(list json.RawMessage, private bool) bool {
	ref, text := jsonobj.As[string](list)
	if !text && !jsonobj.IsNull(list) {
		return false
	}
	return tasksyntax.IsInbox(ref, nil) || private && tasksyntax.CleanList(ref) == ""
}

// snapshotList: the list name of owner a snapshot names, among lists, where
// it is as private as the snapshot says (private); false for none, and an
// error where that can't be told (ListUnread).
func (tk *Tasks) snapshotList(user access.Asker, owner access.Owner, name string, private bool, lists map[string]tasksyntax.ListInfo) (tasksyntax.ListInfo, bool, error) {
	ref := tasksyntax.ListRef(owner, name)
	if l, ok := lists[ref]; ok && l.Owner == owner && l.Private() == private {
		return l, true, nil
	}
	return tasksyntax.ListInfo{}, false, tk.ListUnread(user, ref)
}

// snapshotPrivate: the snapshot snap is of a private task, for user to
// put back or import; refused where it is and user has no private folder
// (no Inbox of their own: Zonewiki itself, a visitor), never read as a
// shared one.
func (tk *Tasks) snapshotPrivate(user access.Asker, snap jsonobj.Obj) (bool, error) {
	if !jsonobj.True(snap["private"]) {
		return false, nil
	}
	if tk.PrivateFolder(user) == "" {
		return false, refusal.Refuse(msgNoPrivate)
	}
	return true, nil
}

// NewsFor: what a shared task has for user that they haven't seen (Updates
// in docs/spec/tasks.md): its mark on their cards, and what the Tasks links
// count (TaskCounts.New). From the task and from when user last looked at
// it (taskseen.go). User has to do with a task they are assigned, that they
// made or that they follow (Task.Followers: who follows is told what who
// made it is told); a mention reaches them whatever the task. What counts is someone else's and
// after the last thing user did on the task (anything of theirs in its
// history, or their look at it, "seen", which is noted when they open the
// task: MarkSeen; or a comment of theirs):
//   - it was given to them: the last "assigned" entry, or "created" for a
//     task made with their name on it, while it is open;
//   - a comment;
//   - a mention of them ("mentioned", logged with the comment or the
//     description that names them);
//   - it was closed, or reopened;
//   - its due date was set, moved or taken away ("due"), or its
//     description changed ("described"); not when it came with giving the
//     task to them (one write, one minute): that is the task given, and
//     after it given stays the news (headline);
//   - for its assignee: its start date was set, moved or taken away
//     ("start"), by someone else (their Today moves), folded and kept
//     below "given" as the due date is;
//   - for who made it or follows it: it was given to someone else, or
//     someone took it.
//
// Who follows the task's list (listfollow.go) is told what who follows the
// task is told, and that someone else added it to the list ("added": it was
// made there, or came there since, "listed"), of
// what came after they began to follow it (ListSince), unless they
// unfollowed the task.
//
// Not a tag, the title or the order, nor the start date to anyone but the
// assignee. No time takes news away: a
// task given a week ago and not looked at is the one that needs the mark.
// The latest of them is the news. History entries are in order, comments
// are, and between the two the minute decides: within one minute a comment
// of the user's own, or their look at the task ("seen"), counts as the
// later one. A look says which comment was the last one then (its "to": a
// comment's id, tasklogic.NoComment for none; taskseen.go), and every comment after
// that one is news, whatever the minute: one written a moment after the
// look is not lost. A look whose comment is gone goes by the minute.
// go/testdata/news_cases.json has the cases. The browser is sent the news
// with the task (APITask) and has no rule of its own.
func (tk *Tasks) NewsFor(t *access.Task, user access.Asker) tasklogic.News {
	all := tk.NewsAll(t, user)
	if len(all) == 0 {
		return tasklogic.News{}
	}
	return tasklogic.Headline(all)
}

// NewsAll: everything a shared task has for user that they haven't seen,
// the oldest first: NewsFor's rule, which keeps the last of them. What
// Updates says on a card and search_tasks of a task: all that happened
// since the user last looked (NewsText).
func (tk *Tasks) NewsAll(t *access.Task, user access.Asker) []tasklogic.News {
	return tk.newsOver(t, tk.historyWithSeen(t), user)
}

// newsOver: NewsAll over history, the task's with the looks in it
// (historyWithSeen). None for who has no Updates (a visitor, no name).
func (tk *Tasks) newsOver(t *access.Task, history []HistoryEntry, user access.Asker) []tasklogic.News {
	if !tk.hasUpdates(user) || t.Private() {
		return nil
	}
	// Who they are to it as TaskAsTold says, asked of them alone (toldRoles);
	// with who looked at it (taskseen.go): a look is the user's, not the
	// task's; and so is following its list (listfollow.go).
	has, made := tk.toldRoles(t, user.Name)
	return tasklogic.NewsAllAs(t, history, user, tk.ListSince(t, user.Name), has, made)
}

// UpdatesFor: the tasks with news for user (NewsFor): of the open tasks
// they see, whatever list they are in, and of the closed ones of this month
// and the last (a task they gave away that was done). What the Tasks links
// count, and what Updates shows (/tasks?updates=1).
func (tk *Tasks) UpdatesFor(user access.Asker, open, recentClosed []*access.Task) []*access.Task {
	if !tk.hasUpdates(user) {
		return nil
	}
	var out []*access.Task
	for _, t := range slices.Concat(open, recentClosed) {
		if tk.NewsFor(t, user).Kind != "" {
			out = append(out, t)
		}
	}
	return out
}

// RecentUpdates: the closed tasks of this month and the last that have news
// for user (TaskFiles.RecentClosed copies those alone).
func (tk *Tasks) RecentUpdates(user access.Asker) []*access.Task {
	if !tk.hasUpdates(user) {
		return nil
	}
	return tk.TaskFiles.RecentClosed(user, func(t *access.Task) bool { return tk.NewsFor(t, user).Kind != "" })
}

// scopedTasks: those of tasks that a view of any of scopes shows user
// (ScopeFilter); every task when one of them is "" (every task).
func (tk *Tasks) scopedTasks(user access.Asker, tasks []*access.Task, lists map[string]tasksyntax.ListInfo, scopes ...string) []*access.Task {
	if slices.Contains(scopes, "") {
		return tasks
	}
	in := make([]func(*access.Task) bool, len(scopes))
	for i, s := range scopes {
		in[i] = tk.ScopeFilter(user, s, lists)
	}
	out := []*access.Task{}
	for _, t := range tasks {
		if slices.ContainsFunc(in, func(f func(*access.Task) bool) bool { return f(t) }) {
			out = append(out, t)
		}
	}
	return out
}

// ViewTasks: the tasks the views of scopes hold for user (scopedTasks of
// the open ones), and with Updates among them the closed tasks with news
// (recentClosed: asked for only then).
func (tk *Tasks) ViewTasks(user access.Asker, open []*access.Task, lists map[string]tasksyntax.ListInfo, recentClosed func() []*access.Task, scopes ...string) []*access.Task {
	tasks := tk.scopedTasks(user, open, lists, scopes...)
	if !slices.Contains(scopes, tasksyntax.UpdatesScope) || !tk.hasUpdates(user) {
		return tasks
	}
	return append(slices.Clone(tasks), recentClosed()...)
}

// mentionsOf: the users a comment or a description names with @name, each
// once, in the text's order: users who can be given tasks, not in code.
func (tk *Tasks) mentionsOf(text string) []string {
	return MentionedNames(text, tk.Settings().Assignable)
}

// MentionedNames: the users text names with @name, each once, in the text's
// order: those ok says yes to, not in code, not the @ of a mail address
// (tasklogic.MentionRE).
// Open to news, which tells whom a task's text names.
//
//zone:door news
func MentionedNames(text string, ok func(name string) bool) []string {
	if !strings.Contains(text, "@") {
		return nil
	}
	masked, _ := mdtext.MaskCode(text)
	var out []string
	for _, m := range tasklogic.MentionRE.FindAllStringSubmatch(strings.ToLower(masked), -1) {
		if name := m[1]; !slices.Contains(out, name) && ok(name) {
			out = append(out, name)
		}
	}
	return out
}

// logMentions logs "mentioned" for each user text names that before didn't
// (a new comment: before is ""; an edited one or a description: what it
// was), by user, on a shared task: it is news to them (NewsFor), and whoever
// turned it on is mailed (tellMentioned). Not for naming oneself. Returns who
// was named.
func (tk *Tasks) logMentions(t *access.Task, user access.Asker, before, text string) []string {
	if t.Owner.Personal() || user.Name == "" {
		return nil
	}
	had := tk.mentionsOf(before)
	var named []string
	for _, name := range tk.mentionsOf(text) {
		// (In a group's list, a name of someone not in the group is text:
		// they don't see the task.)
		if name != user.Name && !slices.Contains(had, name) && tk.Sees(tk.OwnerPlace(t.Owner), access.AsUser(name)) {
			tk.LogEvent(t, user.Name, "mentioned", "", name)
			named = append(named, name)
		}
	}
	return named
}

// Timestamp is the current time as tasks store it (created_at, closed_at).
func (tk *Tasks) Timestamp() string { return tk.Now().Format("2006-01-02T15:04:05") }

// newTask: a new task, created now, every other field at its default.
func (tk *Tasks) newTask() *access.Task {
	return &access.Task{ID: tasklogic.UUID4(), CreatedAt: tk.Timestamp(), Tags: []string{}, History: []HistoryEntry{}, Comments: []Comment{}}
}

// ---- recurrence ----

// spawnRecurring: the next instance of a recurring task, or nil (none, or
// it was made when the task was closed before and its series goes on:
// nextMade).
//
// The series runs on the task's due date, else its start date;
// recurrence.from "completion" steps from today instead. With both dates
// the start keeps its gap to the due date; a start that would be before
// today is today, and the series then remembers the gap (recurrence.lead).
// skip catches up past today: a backlog of missed occurrences collapses
// into the next one after today.
func (tk *Tasks) spawnRecurring(m *statusMoves, task *access.Task, skip bool) *access.Task {
	rec := task.Recurrence
	if rec == nil || tk.nextMade(m, task) {
		return nil
	}
	day0 := tk.Today()
	due, hasDue := tk.parseTaskDate(task.DueDate)
	start, hasStart := tk.parseTaskDate(task.StartDate)
	primary, hasPrimary := due, hasDue
	if !hasDue {
		primary, hasPrimary = start, hasStart
	}
	anchored := hasPrimary && rec.From != "completion"
	base := day0
	if anchored {
		base = primary
	}
	next, nextRec := taskmodel.NextOccurrence(rec, base, anchored, day0, skip)
	nextRec.Lead = nil
	var newDue, newStart string
	switch {
	case hasDue:
		newDue = tasksyntax.IsoDay(next)
		if hasStart {
			lead := tasklogic.DaysBetween(start, due)
			if rec.Lead != nil {
				lead = *rec.Lead
			}
			ns := next.AddDate(0, 0, -lead)
			if ns.Before(day0) {
				ns = day0
				nextRec.Lead = &lead
			}
			newStart = tasksyntax.IsoDay(ns)
		}
	case hasStart:
		newStart = tasksyntax.IsoDay(next)
	default:
		// No date at all: the series gets a due date (API-created only).
		newDue = tasksyntax.IsoDay(next)
	}
	spawned := tk.newTask()
	spawned.Title, spawned.Description = task.Title, task.Description
	spawned.Tags = append([]string{}, task.Tags...)
	spawned.DueDate, spawned.StartDate = newDue, newStart
	spawned.SortOrder, spawned.Importance = task.SortOrder, task.Importance
	spawned.Recurrence, spawned.SpawnedFrom = nextRec, task.ID
	spawned.Owner, spawned.List = task.Owner, task.List // a series stays in its list (a private one private)
	spawned.Assignee = task.Assignee
	spawned.CreatedBy = task.CreatedBy               // the series' maker
	spawned.Followers = slices.Clone(task.Followers) // who follows the series follows on
	// The next occurrence carries the series' history on (it is capped:
	// tasklogic.CapHistory), so the series reads as one log. Not its comments: they
	// have no cap, and each occurrence would be a copy more of all of them (a
	// daily task with ten comments: ten more a day, for good).
	// They stay on the occurrence they were written on, which this one names
	// (spawned_from; its dialog links to it).
	spawned.History = append([]HistoryEntry{}, task.History...)
	spawned.Comments = nil
	when := newDue
	if when == "" {
		when = newStart
	}
	tk.LogEvent(spawned, m.user.Name, "repeat", "", when)
	return spawned
}

// nextMade: task's next occurrence, told by its spawned_from, was made when
// task was closed before, and the series goes on from it (seriesGoesOn).
// Asked of every repeating task, since an undo's reopening leaves no trace
// in its history; by the records (m.records), so no closed file is read for
// it that they have. An open next one in m.open beside task is enough; else
// every task file must be read: false where one can't be (logged), as a
// wrong yes ends the series and nobody is told.
func (tk *Tasks) nextMade(m *statusMoves, task *access.Task) bool {
	if task.ID == "" {
		return false
	}
	if slices.ContainsFunc(m.open, func(t *access.Task) bool {
		return t.SpawnedFrom == task.ID && t.ID != task.ID && t.IsOpen() && t.Owner == task.Owner
	}) {
		return true
	}
	all, whole := m.records()
	if !whole {
		oplog.Logf("tasks: %s repeats, and whether its next occurrence was made before can't be told, as a task file can't be read: one is made", task.ID)
		return false
	}
	return tk.seriesGoesOn(m, task, all)
}

// seriesGoesOn: a chain of occurrences, each naming the one before it
// (spawned_from), leads from task to an open one: of m.open, the closed ones
// between from all (its open ones are m.open's, as the write has them). A
// chain ends at a task m's user doesn't see, at one that is deleted, and at an
// id two owners have a task of, as the next may be the other's: rather a
// second occurrence than none. No id is followed twice, nor back to task, so
// a loop made by hand ends too.
func (tk *Tasks) seriesGoesOn(m *statusMoves, task *access.Task, all []*TaskRecord) bool {
	next := map[string][]*access.Task{} // by the id they follow
	for _, t := range m.open {
		if t.SpawnedFrom != "" {
			next[t.SpawnedFrom] = append(next[t.SpawnedFrom], t)
		}
	}
	for _, d := range all {
		if t := d.task; t.SpawnedFrom != "" && !t.IsOpen() {
			next[t.SpawnedFrom] = append(next[t.SpawnedFrom], t)
		}
	}
	if len(next[task.ID]) == 0 {
		return false // the usual case: never closed before
	}
	ofID := map[string]int{} // the owners of an id that is followed
	for _, d := range all {
		if next[d.task.ID] != nil {
			ofID[d.task.ID]++
		}
	}
	for chain := []string{task.ID}; len(chain) > 0; {
		id := chain[0]
		chain = chain[1:]
		if ofID[id] != 1 {
			continue
		}
		for _, t := range next[id] {
			if t.ID == task.ID || !tk.CanSeeTask(m.user, t) {
				continue
			}
			if t.IsOpen() {
				return true
			}
			chain = append(chain, t.ID)
		}
		delete(next, id)
	}
	return false
}

// parseTaskDate reads a YYYY-MM-DD field.
func (tk *Tasks) parseTaskDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	return tk.ParseDay(s)
}

// ---- history ----

// LogEvent adds an event to a task's history, by user ("" no one:
// Zonewiki); from and to are the days a dated event moved between, or the
// users an assignment went from and to ("" none).
func (tk *Tasks) LogEvent(t *access.Task, user, event, from, to string) {
	entry := HistoryEntry{At: tk.Now().Format("2006-01-02T15:04"), Event: event, By: user}
	if taskmodel.DatedEvents[event] || taskmodel.NamedEvents[event] {
		entry.From, entry.To = from, to
	}
	t.History = tasklogic.CapHistory(append(append([]HistoryEntry{}, t.History...), entry))
}

// ---- comments ----

// keepDone completes a keep task: never archived, it returns to Open
// without start or due date (it leaves Focus), the day kept in last_done.
func (tk *Tasks) keepDone(user access.Asker, t *access.Task) {
	tk.LogEvent(t, user.Name, "done", "", "")
	t.LastDone = tasksyntax.IsoDay(tk.Today())
	t.StartDate, t.DueDate = "", ""
}

// completeTask stamps a task done, as m says; returns the spawned
// recurring instance, if any.
func (tk *Tasks) completeTask(m *statusMoves, t *access.Task) *access.Task {
	t.ClosedAt, t.WontDo = m.stamp, false
	tk.LogEvent(t, m.user.Name, "done", "", "")
	return tk.spawnRecurring(m, t, false)
}

// uncompleteTask clears the completion and returns active without the
// open instance spawned when it was closed, unless that was changed
// since (tasklogic.UntouchedSpawn), may be of another owner's task of t's id
// or is where m's user only reads (staysThere); was: t as the write read
// it; m.protect's ids are never removed.
func (tk *Tasks) uncompleteTask(m *statusMoves, t, was *access.Task, active []*access.Task) []*access.Task {
	if t.Recurrence != nil {
		kept := active[:0:0]
		for _, a := range active {
			if a.SpawnedFrom != "" && a.SpawnedFrom == t.ID && a.IsOpen() && tasklogic.UntouchedSpawn(a, t, was) && !m.protect.Has(a.ID, a.Owner) && !tk.staysThere(m, a, was.Owner) {
				continue
			}
			kept = append(kept, a)
		}
		active = kept
	}
	t.ClosedAt, t.WontDo = "", false
	tk.LogEvent(t, m.user.Name, "reopened", "", "")
	return active
}

// staysThere: the next copy a, in another space than from, isn't m's
// user's to take away with the task of from it names: they only read there,
// or it may be of another owner's task of that id, as one but from has one,
// open, closed or archived (the copy may have moved since, so not a's owner
// alone), or not every task file can be read now. By the records
// (m.records), so no closed file is read for it.
func (tk *Tasks) staysThere(m *statusMoves, a *access.Task, from access.Owner) bool {
	if a.Owner == from {
		return false // an owner's files keep one task of an id
	}
	if !tk.mayChangeTask(m.user, a) {
		return true
	}
	all, whole := m.records()
	return !whole || slices.ContainsFunc(all, func(d *TaskRecord) bool { return d.task.ID == a.SpawnedFrom && d.task.Owner != from })
}

// taskRecords: the tasks user sees as their records (TaskRecords: the task
// without its description, comments and history), the open ones and the
// closed ones. Only to read: they are kept and shared. What needs a task
// by its id asks here, so no closed task of the wiki's years is read and
// copied to show a chip.
func (tk *Tasks) taskRecords(user access.Asker) (open, done []*TaskRecord) {
	return tk.taskRecordsWhere(func(t *access.Task) bool { return tk.CanSeeTask(user, t) })
}

// taskRecordsWhere: taskRecords of the tasks sees takes.
func (tk *Tasks) taskRecordsWhere(sees func(*access.Task) bool) (open, done []*TaskRecord) {
	all, _, _ := tk.TaskRecords() // a space whose tasks can't be read shows none, as in the views
	for _, d := range all {
		switch {
		case !sees(d.task):
		case d.task.IsOpen():
			open = append(open, d)
		default:
			done = append(done, d)
		}
	}
	return open, done
}

// ResolveTaskRefs maps each reference (an id prefix, lowercased) to its
// task among those user sees, nil when none has it (another user's private
// task is as none). An open task wins over a closed one; a closed
// recurring task stands for its series: the reference follows
// spawned_from to the occurrence current now. The tasks are records
// (taskRecords): what a chip, a link or a line of facts shows, to read only.
func (tk *Tasks) ResolveTaskRefs(user access.Asker, refs []string) map[string]*access.Task {
	return tk.resolveTaskRefsWhere(func(t *access.Task) bool { return tk.CanSeeTask(user, t) }, refs)
}

// TasksByID: the task of each of ids (lowercased) that has exactly that
// id, among those user sees, by id; none where no such task, nor for
// "" (a malformed task file's task without an id is no one's). Unlike
// ResolveTaskRefs no id's start names a task, and a closed recurring task
// is itself, not its series' current occurrence. Records, to read only.
func (tk *Tasks) TasksByID(user access.Asker, ids []string) map[string]*access.Task {
	out := map[string]*access.Task{}
	want := map[string]bool{}
	for _, id := range ids {
		if id != "" {
			want[strings.ToLower(id)] = true
		}
	}
	open, done := tk.taskRecords(user)
	for _, d := range slices.Concat(open, done) {
		if id := strings.ToLower(d.task.ID); want[id] && out[id] == nil {
			t := d.Task()
			out[id] = &t
		}
	}
	return out
}

// WholeTaskByID: the task with exactly this id (its case aside; or the copy
// it names: place.ParseTaskRef) among
// those user sees, whole, read from its file (a copy); nil where there is
// none, for "", and where its file no longer holds it, never its record.
func (tk *Tasks) WholeTaskByID(user access.Asker, id string) *access.Task {
	open, done := tk.taskRecords(user)
	return fullTaskOf(slices.Concat(open, done), id)
}

// fullTaskOf: WholeTaskByID among recs.
func fullTaskOf(recs []*TaskRecord, id string) *access.Task {
	ref := place.ParseTaskRef(id)
	for _, d := range recs {
		if ref.ID != "" && strings.EqualFold(d.task.ID, ref.ID) && ref.Names(ref.ID, d.task.Owner) {
			return d.FullTask()
		}
	}
	return nil
}

// PageTaskRefs: the ids of the tasks a page refers to with [[task:…]],
// those user sees.
func (tk *Tasks) PageTaskRefs(user access.Asker, content string) map[string]bool {
	masked, _ := mdtext.MaskCode(content)
	var refs []string
	for _, m := range tasksyntax.TaskRefRE.FindAllStringSubmatch(masked, -1) {
		refs = append(refs, strings.ToLower(m[1]))
	}
	out := map[string]bool{}
	for _, t := range tk.ResolveTaskRefs(user, refs) {
		if t != nil {
			out[t.ID] = true
		}
	}
	return out
}

// TasksEveryReaderSees: the tasks refs name (ResolveTaskRefs: an id or its
// start, a done task by the one it spawned) that every reader of what is
// kept at p sees, asked as EveryReaderAsk says: a personal place's as its
// user given no space but that one; the main space's and the guide's the
// main space's tasks, where every reader of p is in it; anywhere else none.
func (tk *Tasks) TasksEveryReaderSees(p place.Place, refs []string) map[string]*access.Task {
	as, main := tk.EveryReaderAsk(p)
	if as.Name != "" {
		return tk.ResolveTaskRefs(as, refs)
	}
	everyone := place.Everyone()
	return tk.resolveTaskRefsWhere(func(t *access.Task) bool { return main && tk.OwnerPlace(t.Owner) == everyone }, refs)
}

// resolveTaskRefsWhere: ResolveTaskRefs among the tasks sees takes.
func (tk *Tasks) resolveTaskRefsWhere(sees func(*access.Task) bool, refs []string) map[string]*access.Task {
	out := map[string]*access.Task{}
	if len(refs) == 0 {
		return out
	}
	active, done := tk.taskRecordsWhere(sees)
	all := slices.Concat(active, done)
	first := func(takes func(id string) bool) *access.Task {
		if i := slices.IndexFunc(all, func(d *TaskRecord) bool { return takes(d.task.ID) }); i >= 0 {
			return all[i].task
		}
		return nil
	}
	successor := map[string]*access.Task{} // of several the first: an open one, else of the newest month
	for _, d := range all {
		if d.task.SpawnedFrom != "" && successor[d.task.SpawnedFrom] == nil {
			successor[d.task.SpawnedFrom] = d.task
		}
	}
	for _, ref := range refs {
		ref = strings.ToLower(ref)
		task := first(func(id string) bool { return strings.HasPrefix(strings.ToLower(id), ref) })
		seen := map[string]bool{}
		for task != nil && !task.IsOpen() && successor[task.ID] != nil && !seen[task.ID] {
			seen[task.ID] = true
			task = successor[task.ID]
		}
		if len(seen) > 0 { // of two of its id the first, as for any id
			task = first(func(id string) bool { return id == task.ID })
		}
		if task != nil { // a copy, as Task gives
			t := *task
			task = &t
		}
		out[ref] = task
	}
	return out
}

// SeesTasksOfOne: user sees the tasks of one of owners (whose couldn't all
// be read); Zonewiki itself those of any.
func (tk *Tasks) SeesTasksOfOne(user access.Asker, owners []access.Owner) bool {
	return slices.ContainsFunc(owners, func(o access.Owner) bool {
		return user.Name == "" || tk.SeesTasksAt(user, tk.OwnerPlace(o))
	})
}

// SeesUnreadTasks: some of the tasks user sees can't be read now, a whole
// folder's or one file's: for what says that no task has something, where
// a search, which goes on without one file, isn't refused (TaskDocsFor).
func (tk *Tasks) SeesUnreadTasks(user access.Asker) bool { return tk.seesUnread(user, tk.readTasks()) }

// seesUnread: SeesUnreadTasks as of read.
func (tk *Tasks) seesUnread(user access.Asker, read tasksRead) bool {
	return tk.SeesTasksOfOne(user, read.unlisted) || tk.SeesTasksOfOne(user, read.broken)
}

// TasksOfIDs: of the tasks ids, those user sees, by id, as their records
// keep them (TaskRecords: to read only, without a task file read
// for them), and the ids no task has any more (deleted for good). A task
// someone else sees is in neither: it is not to be named, nor counted. While
// some tasks can't be read (tasksRead), an id none has isn't gone for who
// sees whose they are; for anyone else it is, as ever, but where that task
// is known to be there: then it is in neither. Where what was there isn't
// known, after a start, no id is gone.
func (tk *Tasks) TasksOfIDs(user access.Asker, ids map[string]bool) (seen map[string]*access.Task, gone map[string]bool) {
	seen, gone = map[string]*access.Task{}, map[string]bool{}
	if len(ids) == 0 {
		return seen, gone
	}
	found := map[string]bool{}
	read := tk.readTasks()
	for _, d := range read.all {
		id := d.task.ID
		if !ids[id] {
			continue
		}
		found[id] = true
		if tk.CanSeeTask(user, d.task) && seen[id] == nil {
			t := d.Task()
			seen[id] = &t
		}
	}
	if !read.known || tk.seesUnread(user, read) {
		return seen, gone
	}
	for _, d := range read.kept {
		found[d.task.ID] = true
	}
	for id := range ids {
		if !found[id] {
			gone[id] = true
		}
	}
	return seen, gone
}

// FindTasks: every task user sees whose id starts with prefix (lowercase), in
// the space it names where it names one (place.ParseTaskRef);
// only the one with exactly that id when there is one; of two they see of one
// id the first, the one an update by the id takes (oneRecordEach). Each
// whole, read from its file.
func (tk *Tasks) FindTasks(user access.Asker, prefix string) []*access.Task {
	ref := place.ParseTaskRef(prefix)
	var found, exact []*access.Task
	have := map[string]bool{}
	open, done := tk.taskRecords(user)
	for _, d := range slices.Concat(open, done) {
		id := strings.ToLower(d.task.ID)
		if strings.HasPrefix(id, ref.ID) && ref.Names(ref.ID, d.task.Owner) && !have[d.task.ID] {
			have[d.task.ID] = true
			t := d.WholeTask()
			found = append(found, t)
			if id == ref.ID {
				exact = append(exact, t)
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return found
}

// LastActivity: the day a task last changed as far as it records.
func LastActivity(t *access.Task) string {
	stamps := []string{t.ClosedAt, t.CreatedAt}
	for _, e := range t.History {
		stamps = append(stamps, e.At)
	}
	for _, c := range t.Comments {
		stamps = append(stamps, c.At)
	}
	best := ""
	for _, s := range stamps {
		if ymdPrefixRE.MatchString(s) {
			if d := mdtext.RunePrefix(s, 10); d > best {
				best = d
			}
		}
	}
	return best
}

var ymdPrefixRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)

// snapshotIDs: the ids of the snapshot snap on t, sanitizeSnapshot's. A
// task's id as its files' folder takes it (SnapshotIDRE), else left as it
// is (newTask's). spawned_from names no folder: kept as a file written by
// hand may have it (SnapshotRefRE).
func snapshotIDs(t *access.Task, snap jsonobj.Obj) {
	if s, ok := jsonobj.As[string](snap["id"]); ok && tasklogic.SnapshotIDRE.MatchString(s) {
		t.ID = s
	}
	if s, ok := jsonobj.As[string](snap["spawned_from"]); ok && tasklogic.SnapshotRefRE.MatchString(s) {
		t.SpawnedFrom = s
	}
}

// sanitizeSnapshot rebuilds a task from an untrusted snapshot (an
// import's), known fields only; nil without a usable title. A bad optional
// value falls back to its default.
func (tk *Tasks) sanitizeSnapshot(snap jsonobj.Obj) *access.Task {
	title, _ := jsonobj.As[string](snap["title"])
	if title = strings.TrimSpace(title); title == "" {
		return nil
	}
	t := tk.newTask()
	t.Title = title
	t.Description, _ = jsonobj.As[string](snap["description"])
	t.Tags = taskmodel.CleanTags(jsonobj.TextList(snap["tags"]))
	// An assignee only as a write would take it: a snapshot is whatever
	// its sender made it, and an export may come from another wiki.
	if s, ok := jsonobj.As[string](snap["assignee"]); ok && tk.Settings().Assignable(taskmodel.CleanAssignee(s)) {
		t.Assignee = taskmodel.CleanAssignee(s)
	}
	// Dates as a write keeps them (tasklogic.CleanDay): one of one digit, as the API
	// kept them before 2026-11-20, comes in padded.
	for f, field := range map[string]*string{"due_date": &t.DueDate, "start_date": &t.StartDate, "last_done": &t.LastDone} {
		if s, ok := jsonobj.As[string](snap[f]); ok {
			if day, ok := tasklogic.CleanDay(s); ok {
				*field = day
			}
		}
	}
	// Ids and times only as Zonewiki writes them: the browser builds the cards
	// from them, and a snapshot is whatever its sender made it (snapshotIDs).
	// A time that is none is now.
	snapshotIDs(t, snap)
	if s, ok := jsonobj.As[string](snap["created_at"]); ok && tasklogic.SnapshotTimeRE.MatchString(s) {
		t.CreatedAt = s
	}
	// Who made it as the snapshot says, which only an admin's import keeps
	// (importedBy).
	if s, ok := jsonobj.As[string](snap["created_by"]); ok {
		t.CreatedBy = taskmodel.CleanAssignee(s)
	}
	if s, ok := jsonobj.As[string](snap["closed_at"]); ok && s != "" {
		if t.ClosedAt = s; !tasklogic.SnapshotTimeRE.MatchString(s) {
			t.ClosedAt = tk.Timestamp()
		}
	}
	if f, ok := jsonobj.As[float64](snap["sort_order"]); ok {
		t.SortOrder = &f
	}
	t.WontDo, t.Keep = jsonobj.True(snap["wont_do"]), jsonobj.True(snap["keep"])
	importance, _ := jsonobj.As[string](snap["importance"])
	t.Importance = taskmodel.CleanImportance(importance)
	t.History = sentHistory(tasklogic.CleanHistory(snap["history"]), nil)
	t.Comments = tasklogic.CleanComments(snap["comments"])
	if !t.Keep {
		t.Recurrence = taskmodel.CleanRecurrence(snap["recurrence"])
	}
	return t
}
