// What Zonewiki does with tasks beyond keeping them: a series' next occurrence,
// completing and reopening, history and comments, a rename followed in the
// tasks' links, and what pages need from tasks (links to pages, [[task:…]]
// references). A task is a *Task (package taskmodel); its files, their lock
// and their writes are package taskfiles' (TaskFiles, below).

package wiki

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// newTaskStore: a wiki's task store (Wiki.TaskFiles), handed what it needs
// of Zonewiki.
func (wk *Wiki) newTaskStore() *taskfiles.Store {
	return &taskfiles.Store{
		Root:        func() string { return wk.Cfg.Data },
		Folder:      place.OwnerFolder,
		FolderOwner: place.FolderOwner,
		Users:       func() []string { return SortedKeys(wk.Settings().Users) },
		Private:     wk.hasPrivate,
		NoTasks:     func(user Asker) bool { return user.Name == Visitor },
		Shared:      func(user Asker) bool { return wk.seesTasksAt(user, wk.OwnerPlace(taskmodel.SharedOwner)) },
		MayWrite:    wk.mayWriteTaskFiles,
		Groups:      wk.taskSpaces,
		Spaces:      wk.taskPrivateSpaces,
		EverySpace:  wk.everyPrivateSpace,
		Commit:      wk.commitTasks,
		CatchUp:     wk.catchUpTasks,
		Carry:       wk.carryTaskFiles,
		Now:         func() time.Time { return wk.Now() },
	}
}

// commitTasks: the task store's commits (GitCommit), each naming the tasks
// it changed in its trailers (taskTrailers).
func (wk *Wiki) commitTasks(user, message string, tasks []string, paths ...string) (string, error) {
	sha, err := wk.gitCommitSha(user, withTrailers(message, taskTrailers(tasks)), paths...)
	return sha, NotCommitted(err)
}

// catchUpTasks: the task store's CatchUp. Of the task files paths, each
// that a task write left uncommitted, its commit failed (its draft,
// DraftAuthor: known only for a failure since Zonewiki's start), is
// committed on its own in its writer's name, naming the tasks it holds
// otherwise than HEAD does, as a task write's commit would have. Best
// effort: where a file's tasks can't be read (logged here) or the commit
// fails (logged by commitFailed, the draft kept as it was), the write goes
// on as it did before there was a catch-up, its own commit taking the
// leftover in; not a way around anything, since that is all a write did
// before, and refusing would leave a file whose leftover a hook rejects
// written by nobody again, not even to fix it.
func (wk *Wiki) catchUpTasks(paths []string) {
	byAuthor := map[string][]string{}
	for _, path := range paths {
		if wk.DraftAuthor(path) != "" {
			author := wk.CommitAuthorOf(path, "")
			byAuthor[author] = append(byAuthor[author], path)
		}
	}
	for _, author := range SortedKeys(byAuthor) {
		var ids []string
		for _, path := range byAuthor[author] {
			changed, err := wk.taskFileChangedIDs(path)
			if err != nil {
				oplog.Logf("the change of %s not in git yet isn't committed on its own: %v", path, err)
				return
			}
			ids = append(ids, changed...)
		}
		slices.Sort(ids)
		msg := withTrailers(commitwords.TasksUncommittedSaved.Say(), taskTrailers(slices.Compact(ids)))
		if _, err := wk.gitCommitSha(author, msg, byAuthor[author]...); err != nil {
			return
		}
	}
}

// taskFileChangedIDs: the ids of the tasks the task file path holds
// otherwise than HEAD has it, by the tasks' text (a task added, changed,
// moved or gone; all of a file new since HEAD). An error where HEAD's
// text or the file's can't be read or parsed: what changed isn't known.
func (wk *Wiki) taskFileChangedIDs(path string) ([]string, error) {
	parse := func(text string, ok bool) (map[string]*Task, bool) {
		tasks := map[string]*Task{}
		if !ok || strings.TrimSpace(text) == "" {
			return tasks, ok
		}
		list, ok := taskmodel.Parse([]byte(text))
		for _, t := range list {
			tasks[t.ID] = t
		}
		return tasks, ok
	}
	rel, _ := wk.WikiRel(path)
	text, ok := wk.GitShow("HEAD", path)
	if !ok { // new since HEAD, or git failed: ls-tree tells which
		r := wk.RunGit("ls-tree", "--name-only", "HEAD", "--", rel)
		ok = r.Code == 0 && strings.TrimSpace(r.Stdout) == ""
	}
	before, okBefore := parse(text, ok)
	raw, err := os.ReadFile(path)
	after, okAfter := parse(string(raw), err == nil || errors.Is(err, fs.ErrNotExist))
	if !okBefore || !okAfter {
		return nil, fmt.Errorf("%s: its tasks in HEAD or on disk couldn't be read", rel)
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
func (wk *Wiki) ClosedYearsIn(user Asker, scope string) []string {
	lists := wk.TaskLists(user)
	return wk.TaskFiles.ClosedYears(user, wk.ScopeFilter(user, scope, lists))
}

// TasksWord: the word of the tasks user's views of scopes hold
// (TaskFiles.Word): another one after a write to a list one of them shows,
// to the user's Inbox, or to a registry they read; not after a write to a
// list none of them shows, nor to another user's own tasks. A scope that
// is every task ("": All tasks, a tag's view), My tasks or several lists
// takes every list the user sees; no scope at all is every task.
func (wk *Wiki) TasksWord(user Asker, scopes ...string) string {
	every := []taskfiles.Place{}
	for _, o := range wk.TaskFiles.Owners(user) {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	lists := wk.TaskLists(user)
	var places []taskfiles.Place
	for _, scope := range scopes {
		l, ok := ResolveList(scope, lists)
		switch {
		case ok:
			places = append(places, taskfiles.Place{Owner: l.Owner, List: l.Name})
		case scope != "" && IsInbox(scope, lists):
			places = append(places, taskfiles.Place{Owner: wk.InboxOwner(user)})
		default:
			return wk.TaskFiles.Word(user, every)
		}
	}
	if len(places) == 0 {
		return wk.TaskFiles.Word(user, every)
	}
	// The registries the user reads, whatever the lists: a list made, a pin.
	for _, o := range wk.TaskFiles.Owners(user) {
		places = append(places, taskfiles.Place{Owner: o})
	}
	return wk.TaskFiles.Word(user, places)
}

// generalNameIn: the name of the list general of the place owner among
// lists: one whose name looks like general (listLike), as
// EnsureGeneralLocked finds it, else general, which it makes.
func generalNameIn(owner Owner, lists map[string]ListInfo) string {
	if l, ok := listLike(GeneralListName, owner, lists); ok {
		return l.Name
	}
	return GeneralListName
}

// PlaceSnapshot: where a task from a snapshot (an undo's, an export's)
// goes for user: the list its address names ("list", ListRef; a plain name
// with "space" is that space's, as a snapshot from before addresses wrote
// it, and with "private" the user's own), when user sees that list and it
// is as private as the snapshot says it was. A private task whose list is
// gone (or that was in none) goes to user's Inbox. A shared one whose list
// is gone goes, with users, to the list "general" of its place, or to its
// list whose name looks the same (listLike; general: it
// has to be there, EnsureGeneralLocked), since a shared task is always in a
// list: the space the snapshot names, else the main space; there the caller
// asks whether user may put it (MayPutAt), and refuses it where not, as for
// a list it names, so it never goes to another place. Without users to no
// list, the wiki's Inbox. So a snapshot never makes a shared task private,
// nor a private one shared. A private task has no assignee.
func (wk *Wiki) PlaceSnapshot(user Asker, t *Task, snap JSONObj, lists map[string]ListInfo) (general bool) {
	private := jsonobj.True(snap["private"]) && wk.PrivateFolder(user) != ""
	ref, _ := jsonobj.As[string](snap["list"])
	space, _ := jsonobj.As[string](snap["space"])
	home, own := taskmodel.SharedOwner, wk.InboxOwner(user)
	switch {
	case private:
		home = own
	case space != "" && space != place.MainSpaceFile:
		home = taskmodel.SpaceOwner(space)
	}
	owner, name, named := addressedList(ref, home, own)
	place := home
	if named && !owner.Personal() {
		place = owner
	}
	if place.Personal() {
		place = taskmodel.SharedOwner
	}
	t.List, t.Owner = "", taskmodel.SharedOwner
	l, found := lists[ListRef(owner, name)]
	found = found && named && l.Owner == owner && l.Private() == private
	switch {
	case found:
		t.List, t.Owner = l.Name, l.Owner
	case private:
		t.Owner = taskmodel.UserOwner(user.Name)
	case wk.Settings().Users != nil:
		t.List, t.Owner, general = generalNameIn(place, lists), place, true
	}
	if t.Private() {
		t.Assignee = ""
	}
	return general
}

// GivenToOthers: how many of the open shared tasks user made someone else
// has: what they gave away, and are waiting for. My tasks links to them
// (GivenHref): they are not the user's to do, so they are not in it.
func GivenToOthers(user Asker, open []*Task) int {
	n := 0
	for _, t := range open {
		if !t.Private() && t.Assignee != "" && t.Assignee != user.Name && t.CreatedBy == user.Name {
			n++
		}
	}
	return n
}

// GivenHref: the view of what the user gave to others: All tasks, of the
// tasks from them that are not theirs to do, a section per person.
const GivenHref = "/tasks?view=open&group=person&from=me&assignee=-me,-none"

// MineHref: My tasks, where the Tasks links go.
const MineHref = "/tasks?mine=1"

// UpdatesHref: where Updates is.
const UpdatesHref = "/updates"

// News: what someone else did on a task that user has to do with and
// hasn't seen: its kind, who did it and when ("" kind: nothing).
type News struct{ Kind, By, At string }

// The kinds of news: a task given to the user (its card says "new"), a
// comment, a mention of them, the task closed or reopened, its due date or
// its description changed, for who made it that it was given to someone
// else, and for who follows its list that someone added it.
const (
	newsGiven     = "given"
	newsComment   = "comment"
	newsMention   = "mention"
	newsClosed    = "closed"
	newsReopened  = "reopened"
	newsHandedOn  = "handed"
	newsDue       = "due"
	newsDescribed = "described"
	newsStart     = "start"
	newsAdded     = "added"
)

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
//   - for who made it or follows it: it was given to someone else.
//
// Who follows the task's list (listfollow.go) is told what who follows the
// task is told, and that someone else added it to the list ("added"), of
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
// comment's id, noComment for none; taskseen.go), and every comment after
// that one is news, whatever the minute: one written a moment after the
// look is not lost. A look whose comment is gone goes by the minute. The
// browser has the same rule
// (TasksCore.newsFor; go/testdata/news_cases.json runs through both).
func (wk *Wiki) NewsFor(t *Task, user Asker) News {
	all := wk.NewsAll(t, user)
	if len(all) == 0 {
		return News{}
	}
	return headline(all)
}

// NewsIn: NewsFor over a history that has the looks in it, as the API
// answers it (and the shared cases write it), for a user who follows the
// task's list since the minute since ("" not).
func NewsIn(t *Task, history []HistoryEntry, user Asker, since string) News {
	all := NewsAllIn(t, history, user, since)
	if len(all) == 0 {
		return News{}
	}
	return headline(all)
}

// lesserNews: a change of the task's dates or description, which comes
// with giving it and doesn't take the place of "given" (headline).
func lesserNews(kind string) bool {
	return kind == newsDue || kind == newsDescribed || kind == newsStart
}

// headline: the news of all, the latest, except that a due date or a
// description changed after the task was given to the user leaves it given:
// its card still says "new" (TasksCore.newsFor, the shared cases).
func headline(all []News) News {
	i := len(all) - 1
	for i >= 0 && lesserNews(all[i].Kind) {
		i--
	}
	if i >= 0 && all[i].Kind == newsGiven {
		return all[i]
	}
	return all[len(all)-1]
}

// NewsAll: everything a shared task has for user that they haven't seen,
// the oldest first: NewsFor's rule, which keeps the last of them. What
// Updates says on a card and search_tasks of a task: all that happened
// since the user last looked (newsText). The browser has the same
// (TasksCore.newsAll; the shared cases).
func (wk *Wiki) NewsAll(t *Task, user Asker) []News {
	if user.Name == "" || t.Private() {
		return nil
	}
	// Who they are to it as toldOf says, asked of them alone (toldRoles);
	// with who looked at it (taskseen.go): a look is the user's, not the
	// task's; and so is following its list (listfollow.go).
	has, made := wk.toldRoles(t, user.Name)
	return newsAllAs(t, wk.historyWithSeen(t), user, wk.ListSince(t, user.Name), has, made)
}

// NewsText: what all says, in words: "bob commented twice, anna closed it"
// (TasksCore.newsText; the shared cases). What one person did several times
// in a row is said once with how often; a comment that mentions the user is
// the mention alone (both are logged, in one minute). you: how the user is
// called; sep: what stands between two things.
func NewsText(all []News, you, sep string) string {
	words := map[string]string{newsGiven: "gave it to YOU", newsComment: "commented", newsMention: "mentioned YOU",
		newsClosed: "closed it", newsReopened: "reopened it", newsHandedOn: "gave it to someone else",
		newsDue: "changed the due date", newsDescribed: "changed the description", newsAdded: "added it",
		newsStart: "moved the start"}
	type said struct {
		kind, by string
		n        int
	}
	var out []said
	for _, n := range all {
		if n.Kind == newsComment && slices.ContainsFunc(all, func(m News) bool { return m.Kind == newsMention && m.By == n.By && m.At == n.At }) {
			continue
		}
		if l := len(out) - 1; l >= 0 && out[l].kind == n.Kind && out[l].by == n.By {
			out[l].n++
		} else {
			out = append(out, said{n.Kind, n.By, 1})
		}
	}
	parts := make([]string, len(out))
	for i, s := range out {
		parts[i] = s.by + " " + strings.Replace(words[s.kind], "YOU", you, 1)
		switch {
		case s.n == 2:
			parts[i] += " twice"
		case s.n > 2:
			parts[i] += " " + strconv.Itoa(s.n) + " times"
		}
	}
	return strings.Join(parts, sep)
}

// NewsAllIn: NewsAll over a history that has the looks in it, for a user
// who follows the task's list since the minute since ("" not, or they
// unfollowed the task): they are told what who follows the task is told,
// and that someone else added it, of what came from then on.
func NewsAllIn(t *Task, history []HistoryEntry, user Asker, since string) []News {
	return newsAllAs(t, history, user, since, t.Assignee == user.Name, t.CreatedBy == user.Name || slices.Contains(t.Followers, user.Name))
}

// newsAllAs: NewsAllIn for a user who has the task (has) and made or
// follows it (made) as they are told of it (toldRoles), whatever names
// the task holds.
func newsAllAs(t *Task, history []HistoryEntry, user Asker, since string, has, made bool) []News {
	r := newsReaderOf(t, history, user, since)
	r.has, r.made = has, made
	all := withoutGivenParts(r.ofHistory(history))
	if r.has || r.made || r.since != "" {
		all = append(all, r.ofComments()...)
	}
	// By the minute; within one, the history's before the comments, each in
	// its order, so the last is the news.
	slices.SortStableFunc(all, func(a, b News) int { return strings.Compare(a.At, b.At) })
	return all
}

// minuteOf: a history entry's or comment's time, to the minute.
func minuteOf(at string) string { return mdtext.RunePrefix(at, 16) }

// newsReader: what NewsAllIn reads a task's news for one user by: who
// they are to the task, and what they last did on it.
type newsReader struct {
	t            *Task
	user         string
	has          bool   // the task is assigned to them
	made         bool   // they made it or follow it
	since        string // they follow its list since this minute; "" not
	mine         int    // their last entry in the history, -1 none
	myAct        string // its minute
	sawIt        bool   // it is their look at the task ("seen")
	sawComment   string // the last comment that look saw (taskseen.go)
	lastAssigned int    // the history's last "assigned" entry, -1 none
	myComment    int    // their last comment, -1 none
	said         string // its minute
}

// newsReaderOf: user as a reader of the task t, with its history (the
// looks in it) and since, and what they last did on it; who they are to
// it (has, made) newsAllAs sets.
func newsReaderOf(t *Task, history []HistoryEntry, user Asker, since string) newsReader {
	r := newsReader{t: t, user: user.Name, since: since, mine: -1, lastAssigned: -1, myComment: -1}
	for i, e := range history {
		if e.By == user.Name {
			r.mine, r.myAct, r.sawIt, r.sawComment = i, minuteOf(e.At), e.Event == "seen", ""
			if r.sawIt {
				r.sawComment = e.To
			}
		}
		if e.Event == "assigned" {
			r.lastAssigned = i
		}
	}
	for i, c := range t.Comments {
		if c.By == user.Name {
			r.myComment, r.said = i, minuteOf(c.At)
		}
	}
	return r
}

// told: what happened at is told to who made it or follows it, to this
// user, who has it, made it, follows it, or follows its list since then.
func (r newsReader) told(at string) bool { return r.has || r.made || r.since != "" && at >= r.since }

// ofHistory: the news in the history after the user's last entry, by
// someone else and after the user's last comment, the oldest first.
func (r newsReader) ofHistory(history []HistoryEntry) []News {
	t, user, has, made, since := r.t, r.user, r.has, r.made, r.since
	var all []News
	take := func(kind, by, at string) { all = append(all, News{kind, by, at}) }
	for i := r.mine + 1; i < len(history); i++ {
		e := history[i]
		at := minuteOf(e.At)
		if e.By == "" || e.By == user || r.said != "" && at <= r.said {
			continue
		}
		to := strings.ToLower(e.To)
		switch e.Event {
		case "assigned":
			if has && to == user && i == r.lastAssigned && t.IsOpen() {
				take(newsGiven, e.By, at)
			} else if (made || since != "" && at >= since) && to != "" && to != user {
				take(newsHandedOn, e.By, at)
			}
		case "created":
			if has && r.lastAssigned < 0 && t.IsOpen() {
				take(newsGiven, e.By, at)
			} else if since != "" && at >= since {
				take(newsAdded, e.By, at)
			}
		case "done", "wontdo":
			if r.told(at) && !t.IsOpen() {
				take(newsClosed, e.By, at)
			}
		case "reopened":
			if r.told(at) && t.IsOpen() {
				take(newsReopened, e.By, at)
			}
		case "mentioned":
			if to == user {
				take(newsMention, e.By, at)
			}
		case "due":
			if r.told(at) {
				take(newsDue, e.By, at)
			}
		case "described":
			if r.told(at) {
				take(newsDescribed, e.By, at)
			}
		case "start":
			// When someone else plans a task they have (their Today moves),
			// not for who made it or follows it: a start is the assignee's
			// planning.
			if has {
				take(newsStart, e.By, at)
			}
		}
	}
	return all
}

// withoutGivenParts: all but a date or description that came with giving
// the task to the user (by the same person, in the same minute), which is
// part of the task given.
func withoutGivenParts(all []News) []News {
	given := map[News]bool{}
	for _, n := range all {
		if n.Kind == newsGiven {
			given[News{"", n.By, n.At}] = true
		}
	}
	return slices.DeleteFunc(all, func(n News) bool {
		return lesserNews(n.Kind) && given[News{"", n.By, n.At}]
	})
}

// ofComments: the comments that are news to the user, the oldest first:
// someone else's, told to them, after their own last one and after their
// last entry in the history (within its minute, unless that was a look).
// When the look named the last comment it saw, and the task still has it
// (or had none then), what comes after it is news, whatever the minute.
func (r newsReader) ofComments() []News {
	var all []News
	comments := r.t.Comments
	from, after := r.myComment+1, r.sawComment == noComment
	if i := slices.IndexFunc(comments, func(c Comment) bool { return c.ID != "" && c.ID == r.sawComment }); i >= 0 {
		from, after = max(from, i+1), true
	}
	for _, c := range comments[from:] {
		if at := minuteOf(c.At); c.By != "" && c.By != r.user && r.told(at) && (after || r.myAct == "" || at > r.myAct || at == r.myAct && !r.sawIt) {
			all = append(all, News{newsComment, c.By, at})
		}
	}
	return all
}

// UpdatesFor: the tasks with news for user (NewsFor): of the open tasks
// they see, whatever list they are in, and of the closed ones of this month
// and the last (a task they gave away that was done). What the Tasks links
// count, and what Updates shows (/tasks?updates=1).
func (wk *Wiki) UpdatesFor(user Asker, open, recentClosed []*Task) []*Task {
	if !wk.hasUpdates(user) {
		return nil
	}
	var out []*Task
	for _, t := range slices.Concat(open, recentClosed) {
		if wk.NewsFor(t, user).Kind != "" {
			out = append(out, t)
		}
	}
	return out
}

// RecentUpdates: the closed tasks of this month and the last that have news
// for user (TaskFiles.RecentClosed copies those alone).
func (wk *Wiki) RecentUpdates(user Asker) []*Task {
	if !wk.hasUpdates(user) {
		return nil
	}
	return wk.TaskFiles.RecentClosed(user, func(t *Task) bool { return wk.NewsFor(t, user).Kind != "" })
}

// scopedTasks: those of tasks that a view of any of scopes shows user
// (ScopeFilter); every task when one of them is "" (every task).
func (wk *Wiki) scopedTasks(user Asker, tasks []*Task, lists map[string]ListInfo, scopes ...string) []*Task {
	if slices.Contains(scopes, "") {
		return tasks
	}
	in := make([]func(*Task) bool, len(scopes))
	for i, s := range scopes {
		in[i] = wk.ScopeFilter(user, s, lists)
	}
	out := []*Task{}
	for _, t := range tasks {
		if slices.ContainsFunc(in, func(f func(*Task) bool) bool { return f(t) }) {
			out = append(out, t)
		}
	}
	return out
}

// ViewTasks: the tasks the views of scopes hold for user (scopedTasks of
// the open ones), and with Updates among them the closed tasks with news
// (recentClosed: asked for only then).
func (wk *Wiki) ViewTasks(user Asker, open []*Task, lists map[string]ListInfo, recentClosed func() []*Task, scopes ...string) []*Task {
	tasks := wk.scopedTasks(user, open, lists, scopes...)
	if !slices.Contains(scopes, UpdatesScope) || !wk.hasUpdates(user) {
		return tasks
	}
	return append(slices.Clone(tasks), recentClosed()...)
}

// mentionRE: @name in a text: a user's name after a space, a bracket or the
// text's start (not the @ of a mail address).
var mentionRE = regexp.MustCompile(`(?:^|[\s(\[{>,;:])@([a-z0-9][a-z0-9-]*)`)

// mentionsOf: the users a comment or a description names with @name, each
// once, in the text's order: users who can be given tasks, not in code.
func (wk *Wiki) mentionsOf(text string) []string {
	s := wk.Settings()
	if s.Users == nil {
		return nil
	}
	return namesIn(text, s.Assignable)
}

// logMentions logs "mentioned" for each user text names that before didn't
// (a comment: before is ""; a description: what it was), by user, on a
// shared task: it is news to them (NewsFor), and whoever turned it on is
// mailed (TellMentioned). Not for naming oneself. Returns who was named.
func (wk *Wiki) logMentions(t *Task, user Asker, before, text string) []string {
	if t.Owner.Personal() || user.Name == "" {
		return nil
	}
	had := wk.mentionsOf(before)
	var named []string
	for _, name := range wk.mentionsOf(text) {
		// (In a group's list, a name of someone not in the group is text:
		// they don't see the task.)
		if name != user.Name && !slices.Contains(had, name) && wk.Sees(wk.OwnerPlace(t.Owner), AsUser(name)) {
			wk.LogEvent(t, user.Name, "mentioned", "", name)
			named = append(named, name)
		}
	}
	return named
}

// Timestamp is the current time as tasks store it (created_at, closed_at).
func (wk *Wiki) Timestamp() string { return wk.Now().Format("2006-01-02T15:04:05") }

// UUID4 is a random (version 4) UUID, in its usual 36-character form.
func UUID4() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	h := hex.EncodeToString(b)
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// UUID4RE: an id as UUID4 makes them.
var UUID4RE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// newTask: a new task, created now, every other field at its default.
func (wk *Wiki) newTask() *Task {
	return &Task{ID: UUID4(), CreatedAt: wk.Timestamp(), Tags: []string{}, History: []HistoryEntry{}, Comments: []Comment{}}
}

// ---- recurrence ----

// spawnRecurring: the next instance of a recurring task, or nil (none, or
// the one spawned before is still open in active: reopening kept it).
//
// The series runs on the task's due date, else its start date;
// recurrence.from "completion" steps from today instead. With both dates
// the start keeps its gap to the due date; a start that would be before
// today is today, and the series then remembers the gap (recurrence.lead).
// skip catches up past today: a backlog of missed occurrences collapses
// into the next one after today.
func (wk *Wiki) spawnRecurring(user Asker, task *Task, active []*Task, skip bool) *Task {
	rec := task.Recurrence
	if rec == nil {
		return nil
	}
	for _, t := range active {
		if t.SpawnedFrom != "" && t.SpawnedFrom == task.ID && t.IsOpen() {
			return nil
		}
	}
	day0 := wk.Today()
	due, hasDue := wk.parseTaskDate(task.DueDate)
	start, hasStart := wk.parseTaskDate(task.StartDate)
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
		newDue = IsoDay(next)
		if hasStart {
			lead := daysBetween(start, due)
			if rec.Lead != nil {
				lead = *rec.Lead
			}
			ns := next.AddDate(0, 0, -lead)
			if ns.Before(day0) {
				ns = day0
				nextRec.Lead = &lead
			}
			newStart = IsoDay(ns)
		}
	case hasStart:
		newStart = IsoDay(next)
	default:
		// No date at all: the series gets a due date (API-created only).
		newDue = IsoDay(next)
	}
	spawned := wk.newTask()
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
	// capHistory), so the series reads as one log. Not its comments: they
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
	wk.LogEvent(spawned, user.Name, "repeat", "", when)
	return spawned
}

// parseTaskDate reads a YYYY-MM-DD field.
func (wk *Wiki) parseTaskDate(s string) (time.Time, bool) {
	if s == "" {
		return time.Time{}, false
	}
	return wk.parseDay(s)
}

func daysBetween(a, b time.Time) int {
	return int(b.Sub(a).Round(time.Hour).Hours() / 24)
}

// ---- history ----

// A task's history: what happened and when, newest last, capped. Undo
// sends the old history back with the old fields, so an undone change
// leaves no trace.
var historyEvents = map[string]bool{"created": true, "start": true, "due": true, "done": true,
	"reopened": true, "wontdo": true, "skipped": true, "repeat": true, "private": true, "shared": true, "assigned": true, "seen": true, "mentioned": true, "described": true, "moved": true}

const historyLimit = 30

// LogEvent adds an event to a task's history, by user ("" no one: Zonewiki, or
// no users); from and to are the days a dated event moved between, or the
// users an assignment went from and to ("" none).
func (wk *Wiki) LogEvent(t *Task, user, event, from, to string) {
	entry := HistoryEntry{At: wk.Now().Format("2006-01-02T15:04"), Event: event, By: user}
	if taskmodel.DatedEvents[event] || taskmodel.NamedEvents[event] {
		entry.From, entry.To = from, to
	}
	t.History = capHistory(append(append([]HistoryEntry{}, t.History...), entry))
}

// capHistory: h with at most historyLimit entries beside those a task is
// read by for good: who made it ("created"), who has it (the last
// "assigned") and who shared it (the last "shared"). The oldest of the rest
// go: a task's dates moved forty times still says who made it, and its news
// is still right (NewsFor).
func capHistory(h []HistoryEntry) []HistoryEntry {
	kept := map[int]bool{}
	for i, e := range h {
		if e.Event == "created" {
			kept[i] = true
			break
		}
	}
	for _, event := range []string{"assigned", "shared"} {
		for i := len(h) - 1; i >= 0; i-- {
			if h[i].Event == event {
				kept[i] = true
				break
			}
		}
	}
	over := len(h) - len(kept) - historyLimit
	if over <= 0 {
		return h
	}
	out := make([]HistoryEntry, 0, len(h)-over)
	for i, e := range h {
		if !kept[i] && over > 0 {
			over--
			continue
		}
		out = append(out, e)
	}
	return out
}

// cleanHistory validates a history list from a request or snapshot.
func cleanHistory(raw json.RawMessage) []HistoryEntry {
	out := []HistoryEntry{}
	for _, e := range jsonobj.List(raw) {
		at, isStr := jsonobj.As[string](e["at"])
		event, isStrEvent := jsonobj.As[string](e["event"])
		if !isStr || !isStrEvent || !historyEvents[event] {
			continue
		}
		by, _ := jsonobj.As[string](e["by"])
		entry := HistoryEntry{At: mdtext.RunePrefix(at, 16), Event: event, By: byUser(by)}
		if taskmodel.DatedEvents[event] {
			if s, ok := jsonobj.As[string](e["from"]); ok && isoDateRE.MatchString(s) {
				entry.From = s
			}
			if s, ok := jsonobj.As[string](e["to"]); ok && isoDateRE.MatchString(s) {
				entry.To = s
			}
		}
		if taskmodel.NamedEvents[event] {
			from, _ := jsonobj.As[string](e["from"])
			to, _ := jsonobj.As[string](e["to"])
			entry.From, entry.To = byUser(from), byUser(to)
		}
		out = append(out, entry)
	}
	return capHistory(out)
}

// ---- comments ----

// A task's comments: markdown, a line or several, oldest first, {id, at, by, text}
// (by: who wrote it, with users), never capped; undo of other changes
// leaves them alone.
const commentMax = 2000

func newCommentID() string { return strings.ReplaceAll(UUID4(), "-", "")[:8] }

// cleanComments validates a comment list from a request or snapshot.
func cleanComments(raw json.RawMessage) []Comment {
	var cs []Comment
	for _, c := range jsonobj.List(raw) {
		text, isText := jsonobj.As[string](c["text"])
		at, isAt := jsonobj.As[string](c["at"])
		if !isText || !isAt {
			continue
		}
		id, _ := jsonobj.As[string](c["id"])
		by, _ := jsonobj.As[string](c["by"])
		if !snapshotIDRE.MatchString(id) {
			id = "" // a new one (cleanCommentList)
		}
		cs = append(cs, Comment{ID: id, At: at, By: byUser(by), Text: text})
	}
	return cleanCommentList(cs)
}

// cleanCommentList: comments with text and a time, each with an id of its
// own, the time to the minute, the text stripped and capped.
func cleanCommentList(cs []Comment) []Comment {
	out := []Comment{}
	seen := map[string]bool{}
	for _, c := range cs {
		if strings.TrimSpace(c.Text) == "" || c.At == "" {
			continue
		}
		id := c.ID
		if id == "" || seen[id] {
			id = newCommentID()
		}
		seen[id] = true
		out = append(out, Comment{ID: id, At: mdtext.RunePrefix(c.At, 16), By: c.By,
			Text: mdtext.RunePrefix(strings.TrimSpace(c.Text), commentMax)})
	}
	return out
}

// KeepDone completes a keep task: never archived, it returns to Open
// without start or due date (it leaves Focus), the day kept in last_done.
func (wk *Wiki) KeepDone(user Asker, t *Task) {
	wk.LogEvent(t, user.Name, "done", "", "")
	t.LastDone = IsoDay(wk.Today())
	t.StartDate, t.DueDate = "", ""
}

// CompleteTask stamps a task done (by user, at at; "" now); returns
// the spawned recurring instance, if any.
func (wk *Wiki) CompleteTask(user Asker, t *Task, at string, active []*Task) *Task {
	if at == "" {
		at = wk.Timestamp()
	}
	t.ClosedAt, t.WontDo = at, false
	wk.LogEvent(t, user.Name, "done", "", "")
	return wk.spawnRecurring(user, t, active, false)
}

// untouchedSpawn: the occurrence task spawned is still as the spawn made it
// (its history ends with the "repeat", its title, notes, tags and comments
// are task's); only such a spawn may go when task is reopened.
func untouchedSpawn(spawn, task *Task) bool {
	h := spawn.History
	if len(h) == 0 || h[len(h)-1].Event != "repeat" || spawn.Keep {
		return false
	}
	if spawn.Title != task.Title || spawn.Description != task.Description || !slices.Equal(spawn.Tags, task.Tags) ||
		spawn.Importance != task.Importance {
		return false
	}
	for _, c := range spawn.Comments {
		if !slices.Contains(task.Comments, c) {
			return false
		}
	}
	return true
}

// UncompleteTask clears the completion and returns active without the
// open instance spawned when it was closed, unless that was changed
// since (untouchedSpawn); protect ids are never removed.
func (wk *Wiki) UncompleteTask(user Asker, t *Task, active []*Task, protect map[string]bool) []*Task {
	if t.Recurrence != nil {
		kept := active[:0:0]
		for _, a := range active {
			if a.SpawnedFrom != "" && a.SpawnedFrom == t.ID && a.IsOpen() && untouchedSpawn(a, t) && !protect[a.ID] {
				continue
			}
			kept = append(kept, a)
		}
		active = kept
	}
	t.ClosedAt, t.WontDo = "", false
	wk.LogEvent(t, user.Name, "reopened", "", "")
	return active
}

// renamedTags: tags with old (lowercase) as name, first spelling kept if the
// task has both; changed: they differ from tags.
func renamedTags(tags []string, old, name string) (out []string, changed bool) {
	out = slices.Clone(tags)
	for i, t := range out {
		if strings.ToLower(t) == old {
			out[i] = name
		}
	}
	out = taskmodel.CleanTags(out)
	return out, !slices.Equal(out, tags)
}

// RenamePageRefs follows a page rename in the tasks: links in task titles
// and descriptions rewritten (by rewrite, given the files' owner), every
// owner's tasks, a removed private space's too (closedPrivateOwners). Writes the files that changed, doesn't commit: returns
// them for the rename's commit, and what kept any from being read or
// written (a fileErr each), which doesn't stop the others.
func (wk *Wiki) RenamePageRefs(rewrite func(owner Owner, text string) string) ([]string, error) {
	return wk.pageRefs(rewrite, true)
}

// taskFilesRewritten: the task files RenamePageRefs would change with
// rewrite, none written: what a move or an append writes of the tasks,
// known before it writes (writtenBy). One that can't be read is left to
// RenamePageRefs to report.
func (wk *Wiki) taskFilesRewritten(rewrite func(owner Owner, text string) string) []string {
	files, _ := wk.pageRefs(rewrite, false)
	return files
}

// pageRefs: RenamePageRefs, the files written only when write is set.
func (wk *Wiki) pageRefs(rewrite func(owner Owner, text string) string, write bool) ([]string, error) {
	wk.TaskFiles.Lock()
	defer wk.TaskFiles.Unlock()
	var changed []string
	var errs []error
	every := wk.TaskFiles.EveryOwner()
	for _, f := range wk.TaskFiles.Files(append(every, wk.closedPrivateOwners(every)...)) {
		p := f.Path
		tasks, err := taskfiles.ReadStrict(p)
		if err != nil {
			errs = append(errs, &fileErr{p, err})
			continue
		}
		dirty := false
		for _, t := range tasks {
			for _, field := range []*string{&t.Title, &t.Description} {
				if *field != "" {
					if n := rewrite(f.Owner, *field); n != *field {
						*field = n
						dirty = true
					}
				}
			}
		}
		if dirty && !write {
			changed = append(changed, p)
		} else if dirty {
			if err := wk.TaskFiles.WriteHeld(p, tasks); err != nil {
				errs = append(errs, &fileErr{p, err})
				continue
			}
			changed = append(changed, p)
		}
	}
	return changed, errors.Join(errs...)
}

// closedPrivateOwners: the private spaces of the users whose task folder
// is there though every (EveryOwner) leaves them out, their file gone
// (removed) or unreadable: their lists are closed, kept as they were for
// Only me of the name to bring back (A private space removed in
// docs/spec/spaces.md), as an ended space's are, which every holds. Only
// a folder as it is: a link, or a user's folder that can't be read,
// gives none.
func (wk *Wiki) closedPrivateOwners(every []Owner) []Owner {
	var out []Owner
	for _, u := range SortedKeys(wk.Settings().Users) {
		entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.UserFolder(u))))
		for _, e := range entries {
			o, ok := place.FolderOwner(place.UserFolder(u) + "/" + e.Name())
			if !ok || !e.IsDir() || slices.Contains(every, o) {
				continue
			}
			if st, err := os.Lstat(wk.TaskFiles.Dir(o)); err == nil && st.IsDir() {
				out = append(out, o)
			}
		}
	}
	return out
}

// TaskLink is an open task that links to a page: to one of its sections,
// the first such link's section as written and its heading id (anchor).
type TaskLink struct {
	ID, Title       string // the task's
	List            string // the list the task is in (Task.List)
	Owner           Owner  // whose task it is (Task.Owner)
	Section, Anchor string // the link's #section as written, and that heading's id; "" for a link to the page
	Comments        int    // how many comments it has: what was said on it
}

// FindTaskBacklinks: those of the open tasks (a user's: rq.OpenTasks)
// whose title or notes link to slug (a wikilink, or a markdown link to
// /page/<slug>).
func FindTaskBacklinks(open []*Task, slug string) []TaskLink {
	var out []TaskLink
	for _, t := range open {
		text := t.Title + "\n" + t.Description
		found, section, anchor := false, "", ""
		for _, m := range mdtext.WikilinkRE.FindAllStringSubmatch(text, -1) {
			l := parseWikilink(m[0])
			page, sec := strings.TrimSpace(l.page), strings.TrimSpace(l.section)
			if page != "" && (page == slug || mdtext.ToSlug(page) == slug) {
				found = true
				if sec != "" && section == "" {
					section, anchor = sec, render.SectionAnchor(sec)
				}
			}
		}
		for _, m := range mdLinkRE.FindAllStringSubmatch(text, -1) {
			page, frag, _ := strings.Cut(m[2], "#")
			if page == slug {
				found = true
				if frag != "" && section == "" {
					section, anchor = strings.ReplaceAll(frag, "-", " "), render.HeadingID(frag)
				}
			}
		}
		if found {
			out = append(out, TaskLink{ID: t.ID, Title: t.Title, List: t.List, Owner: t.Owner, Section: section, Anchor: anchor, Comments: len(t.Comments)})
		}
	}
	return out
}

// taskRecords: the tasks user sees as the search keeps them (TaskSearchDocs:
// a record each, the task without its description, comments and history),
// the open ones and the closed ones. Only to read: they are the search's
// own. What needs a task by its id asks here, so no closed task of the
// wiki's years is read and copied to show a chip.
func (wk *Wiki) taskRecords(user Asker) (open, done []*SearchDoc) {
	return wk.taskRecordsWhere(func(t *Task) bool { return wk.CanSeeTask(user, t) })
}

// taskRecordsWhere: taskRecords of the tasks sees takes.
func (wk *Wiki) taskRecordsWhere(sees func(*Task) bool) (open, done []*SearchDoc) {
	for _, d := range wk.TaskSearchDocs() {
		switch {
		case !sees(d.Task):
		case d.Task.IsOpen():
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
func (wk *Wiki) ResolveTaskRefs(user Asker, refs []string) map[string]*Task {
	return wk.resolveTaskRefsWhere(func(t *Task) bool { return wk.CanSeeTask(user, t) }, refs)
}

// resolveTaskRefsWhere: ResolveTaskRefs among the tasks sees takes.
func (wk *Wiki) resolveTaskRefsWhere(sees func(*Task) bool, refs []string) map[string]*Task {
	out := map[string]*Task{}
	if len(refs) == 0 {
		return out
	}
	active, done := wk.taskRecordsWhere(sees)
	successor := map[string]*Task{}
	for _, d := range slices.Concat(active, done) {
		if d.Task.SpawnedFrom != "" {
			successor[d.Task.SpawnedFrom] = d.Task
		}
	}
	for _, ref := range refs {
		ref = strings.ToLower(ref)
		var task *Task
		for _, list := range [][]*SearchDoc{active, done} {
			for _, d := range list {
				if strings.HasPrefix(strings.ToLower(d.Task.ID), ref) {
					task = d.Task
					break
				}
			}
			if task != nil {
				break
			}
		}
		seen := map[string]bool{}
		for task != nil && !task.IsOpen() && successor[task.ID] != nil && !seen[task.ID] {
			seen[task.ID] = true
			task = successor[task.ID]
		}
		out[ref] = task
	}
	return out
}

// tasksOfIDs: of the tasks ids, those user sees, by id, as the search keeps
// them (records, TaskSearchDocs: to read only, without a task file read
// for them), and the ids no task has any more (deleted for good). A task
// someone else sees is in neither: it is not to be named, nor counted.
func (wk *Wiki) tasksOfIDs(user Asker, ids map[string]bool) (seen map[string]*Task, gone map[string]bool) {
	seen, gone = map[string]*Task{}, map[string]bool{}
	if len(ids) == 0 {
		return seen, gone
	}
	found := map[string]bool{}
	for _, d := range wk.TaskSearchDocs() {
		id := d.Task.ID
		if !ids[id] {
			continue
		}
		found[id] = true
		if wk.CanSeeTask(user, d.Task) && (seen[id] == nil || d.Task.IsOpen()) {
			seen[id] = d.Task
		}
	}
	for id := range ids {
		if !found[id] {
			gone[id] = true
		}
	}
	return seen, gone
}

// FindTasks: every task user sees whose id starts with prefix (lowercase);
// only the one with exactly that id when there is one. Each whole, read
// from its file.
func (wk *Wiki) FindTasks(user Asker, prefix string) []*Task {
	var found, exact []*Task
	open, done := wk.taskRecords(user)
	for _, d := range slices.Concat(open, done) {
		id := strings.ToLower(d.Task.ID)
		if strings.HasPrefix(id, prefix) {
			t := d.WholeTask()
			found = append(found, t)
			if id == prefix {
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
func LastActivity(t *Task) string {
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

// What a snapshot's ids and times may be (SanitizeSnapshot): an id as Zonewiki
// makes them (a UUID) or as a file written by hand may have it (letters,
// digits, - and _), a time as Timestamp() writes it, or its day alone.
var (
	snapshotIDRE   = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
	snapshotTimeRE = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}(:\d{2})?)?$`)
)

// byUser: who a snapshot's history entry or comment says it is by, if that
// could be a user's name; else no one.
func byUser(by string) string {
	if place.UserNameRE.MatchString(by) {
		return by
	}
	return ""
}

// SanitizeSnapshot rebuilds a task from an untrusted snapshot (undo after
// delete), known fields only; nil without a usable title. A bad optional
// value falls back to its default.
func (wk *Wiki) SanitizeSnapshot(snap JSONObj) *Task {
	title, _ := jsonobj.As[string](snap["title"])
	if title = strings.TrimSpace(title); title == "" {
		return nil
	}
	t := wk.newTask()
	t.Title = title
	t.Description, _ = jsonobj.As[string](snap["description"])
	t.Tags = taskmodel.CleanTags(jsonobj.TextList(snap["tags"]))
	// An assignee only as a write would take it: a snapshot is whatever
	// its sender made it, and an export may come from another wiki.
	if s, ok := jsonobj.As[string](snap["assignee"]); ok && wk.Settings().Assignable(taskmodel.CleanAssignee(s)) {
		t.Assignee = taskmodel.CleanAssignee(s)
	}
	// Dates as a write keeps them (cleanDay): one of one digit, as the API
	// kept them before 2026-11-20, comes in padded.
	for f, field := range map[string]*string{"due_date": &t.DueDate, "start_date": &t.StartDate, "last_done": &t.LastDone} {
		if s, ok := jsonobj.As[string](snap[f]); ok {
			if day, ok := cleanDay(s); ok {
				*field = day
			}
		}
	}
	// Ids and times only as Zonewiki writes them: the browser builds the cards
	// from them, and a snapshot is whatever its sender made it. An id of
	// another shape gets a new one (newTask's), a time that is none is now.
	for f, field := range map[string]*string{"id": &t.ID, "spawned_from": &t.SpawnedFrom} {
		if s, ok := jsonobj.As[string](snap[f]); ok && snapshotIDRE.MatchString(s) {
			*field = s
		}
	}
	if s, ok := jsonobj.As[string](snap["created_at"]); ok && snapshotTimeRE.MatchString(s) {
		t.CreatedAt = s
	}
	// Who made it as the snapshot says, believed only where it comes back
	// as Zonewiki had it, else the sender's (CheckArrived); an admin's
	// import keeps it.
	if s, ok := jsonobj.As[string](snap["created_by"]); ok && wk.Settings().Users != nil {
		t.CreatedBy = taskmodel.CleanAssignee(s)
	}
	if s, ok := jsonobj.As[string](snap["closed_at"]); ok && s != "" {
		if t.ClosedAt = s; !snapshotTimeRE.MatchString(s) {
			t.ClosedAt = wk.Timestamp()
		}
	}
	if f, ok := jsonobj.As[float64](snap["sort_order"]); ok {
		t.SortOrder = &f
	}
	t.WontDo, t.Keep = jsonobj.True(snap["wont_do"]), jsonobj.True(snap["keep"])
	importance, _ := jsonobj.As[string](snap["importance"])
	t.Importance = taskmodel.CleanImportance(importance)
	t.History = sentHistory(cleanHistory(snap["history"]), nil)
	t.Comments = cleanComments(snap["comments"])
	if !t.Keep {
		t.Recurrence = taskmodel.CleanRecurrence(snap["recurrence"])
	}
	return t
}

// IsTaskFile: a file (relative to the wiki) in a tasks folder, the shared
// one or a user's.
func IsTaskFile(fp string) bool {
	return strings.HasPrefix(fp, taskfiles.DirName+"/") || strings.Contains(fp, "/"+taskfiles.DirName+"/")
}

// TaskCounts is what the Tasks module links show.
type TaskCounts struct {
	Count   int `json:"count"`   // overdue and due today together
	Overdue int `json:"overdue"` // due before today (TaskOverdue)
	Today   int `json:"today"`   // due today
	Focus   int `json:"focus"`   // in Focus: started, or due today or earlier (TaskFocus)
	// New: the tasks with news for the user (UpdatesFor): the Tasks links'
	// and Updates' pill's alone. Such a task often has no date, and may not
	// be the user's to do, so it is in neither of the counts above.
	New   int    `json:"new,omitempty"`
	Title string `json:"-"` // the counts in words, the links' tooltip
}

type userCounts struct {
	stamp, day string
	set        *Settings
	counts     map[string]TaskCounts
}

// TaskFocus: the task is for today (the Today tab, the Tasks links' count):
// started, or due today or earlier. TaskOverdue: its due date has passed.
// The browser's rule is TasksCore.isFocus and isOverdue: both run through
// go/testdata/focus_cases.json.
func TaskFocus(t *Task, day string) bool {
	return t.StartDate != "" && t.StartDate <= day || t.DueDate != "" && t.DueDate <= day
}

// TaskOverdue: t was due before day (YYYY-MM-DD, the wiki's today). Due on
// day is not overdue yet, and a task without a due date never is.
func TaskOverdue(t *Task, day string) bool { return t.DueDate != "" && t.DueDate < day }
