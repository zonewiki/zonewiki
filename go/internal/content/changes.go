// The wiki's recent commits as their reader may see them, for the Changes
// page (changesweb.go) and the MCP tool history: when, who, what, which
// pages and tasks (docs/spec/rendering.md, Changes); a page's versions the
// same way, its log across renames (GitLog, pagelog.go), the uncommitted
// files; what a commit's trailers say (whether an assistant wrote it,
// which, where its text is from, the tasks it changed), and what a row of
// Changes offers to undo.

package content

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// WikiChanges: the wiki's latest commits, newest first, as user sees them,
// for every door that lists them (Changes in the browser, the MCP tool
// history): of a commit only the files they may see (CanSeeInHistory; of the
// watched changes only the pages they watch), not a
// commit that changed none of those, and its message without the names of
// what they don't see (HideCommitNames), which are taken from all the commit's
// files, not only those the filter asked git for: a commit listed for a
// watched page may name a private one it moved there. In sharing mode a
// commit shows only when all it changed shows: its message names what it
// changed, so that too is asked of all the commit's files, also of those
// a filter's paths leave out. Only the parts of the wiki whose past they
// may see are asked (PastFolders). An error where one of those couldn't
// give the log (changesLog): another's stops nothing.
func (cn *Content) WikiChanges(user access.Asker, of history.ChangesOf, limit int) ([]history.LogEntry, error) {
	return cn.ChangesSeen(cn.PastSeer(user), of, limit)
}

// ChangesSeen: WikiChanges, of the reader of past.
func (cn *Content) ChangesSeen(past *access.PastSeer, of history.ChangesOf, limit int) ([]history.LogEntry, error) {
	return cn.changesShown(past, of, limit, cn.ShownAt(past, of.Sharing))
}

// changesShown: ChangesSeen, shown its ShownAt (a test's swaps the
// settings between two files): the whole list of one set of settings
// (UnderOneSet), else a commit that each of two sets hides a file of could
// be listed with its message.
func (cn *Content) changesShown(past *access.PastSeer, of history.ChangesOf, limit int, shown func(sha, path string) bool) (entries []history.LogEntry, err error) {
	cn.UnderOneSet(past.Seer, func(*people.Settings) { entries, err = cn.changesOnce(past, of, limit, shown) })
	return entries, err
}

// changesOnce: changesShown, worked out once.
func (cn *Content) changesOnce(past *access.PastSeer, of history.ChangesOf, limit int, shown func(sha, path string) bool) ([]history.LogEntry, error) {
	user := past.Seer
	see, keep := shown, cn.changesKept(past, of, shown)
	var paths []string
	if of.Under != "" {
		paths = []string{of.Under + "/"}
	}
	if of.Watched {
		// Git is asked for the watched pages and folders alone, and of a
		// watched folder only its pages are listed (not its tasks' files).
		w := cn.WatchesOf(user.Name)
		if paths = w.Pathspecs(of.Under); len(paths) == 0 || !cn.MayWatch(user) {
			return nil, nil
		}
		see = watchedSee(w, shown)
	}
	folders, err := cn.PastFolders(user)
	if err != nil {
		return nil, err
	}
	entries, err := cn.changesLog(of.Since, paths, folders, limit, see, keep)
	if err != nil {
		return nil, err
	}
	shown = pages.AskedOnce(shown)
	unsaid := cn.ListsUnsaid(user, of.Sharing)
	splits, asks := changesSplits(past, entries, of, shown, unsaid)
	rn := cn.renamesOf(asks)
	for i := range entries {
		e := &entries[i]
		hidden := changeHiddenPaths(past, e)
		e.Msg = cn.CommitSaid(user, shown, e.Sha, e.Msg, &e.CommitMark, splits[i], hidden, rn, unsaid)
	}
	return entries, nil
}

// seenAt: whether the reader of past sees the file at path in the
// history (CanSeeInHistory, for every commit alike), as SplitSeen asks it.
func seenAt(past *access.PastSeer) func(sha, path string) bool {
	return func(_, path string) bool { return past.At(path) }
}

// watchedSee: of the files shown, the watched pages (w) alone.
func watchedSee(w shared.Watched, shown func(sha, path string) bool) func(sha, path string) bool {
	return func(sha, path string) bool {
		slug, isPage := strings.CutSuffix(path, ".md")
		if _, ok := w.Covers(slug); !isPage || !ok {
			return false
		}
		return shown(sha, path)
	}
}

// changesSplits: each listed commit's files split by what the reader of
// past sees, and the commits whose renames are asked (history.AsksRenames,
// and those whose message isn't told, as CommitSaid asks: unsaid, shown).
func changesSplits(past *access.PastSeer, entries []history.LogEntry, of history.ChangesOf, shown func(sha, path string) bool, unsaid access.Unsaid) ([]history.CommitSplit, []storage.VersionAt) {
	splits := make([]history.CommitSplit, len(entries))
	var asks []storage.VersionAt
	now := func(rel string) bool { return shown("", rel) }
	for i, e := range entries {
		// What the log asked already isn't asked again: a listed file is
		// one user sees, and one the log's see didn't take is one they
		// don't, but where see asks more (the watched pages).
		known := make(map[string]bool, len(e.Files)+len(e.HiddenChanges()))
		for _, f := range e.Files {
			known[f] = true
		}
		if !of.Watched {
			for _, c := range e.HiddenChanges() {
				known[c.Path] = false
			}
		}
		if splits[i] = splitOf(past, of.Sharing, e, known); splits[i].AsksRenames() || unsaid.Text(e.Msg) || unsaid.Page(e.Msg, splits[i].Seen, now) {
			asks = append(asks, e.Sha)
		}
	}
	return splits, asks
}

// splitOf: the files of the listed commit e split by what the reader of
// past sees (known: what is known already), and whether they read it as
// written (sharing: in sharing mode).
func splitOf(past *access.PastSeer, sharing bool, e history.LogEntry, known map[string]bool) history.CommitSplit {
	return pages.SplitSeen(seenAt(past), string(e.Sha.ID), allChanges(e), known, pages.AsWritten(past, sharing, e.Sha.Store, e.Author, e.Email))
}

// allChanges: every file of e's commit, with what it did to each: those
// listed, those the log's see didn't take (HiddenChanges), and those
// outside its paths. The wiki's alone: what isn't listed is hidden from
// e's reader.
func allChanges(e history.LogEntry) []history.FileChange {
	out := append(slices.Clone(e.HiddenChanges()), e.Outside...)
	for i, f := range e.Files {
		if i < len(e.Kinds) {
			out = append(out, history.FileChange{Path: f, Kind: e.Kinds[i]})
		}
	}
	return out
}

// changeHiddenPaths: the paths of the commit e its reader doesn't see, of
// those outside the filter's too where its message may name them.
func changeHiddenPaths(past *access.PastSeer, e *history.LogEntry) []string {
	var hidden []string
	for _, c := range e.HiddenChanges() {
		hidden = append(hidden, c.Path)
	}
	// Only in a message that names a user's or a group's folder, a
	// task's file or a list does HideCommitNames look at the files: of any
	// other the files outside aren't asked about.
	if history.MayNameHidden(e.Msg) {
		for _, c := range e.Outside {
			if !past.At(c.Path) {
				hidden = append(hidden, c.Path)
			}
		}
	}
	return hidden
}

// changesKept: whether ChangesSeen lists a commit (changesLog's keep) to
// the reader of past, of the files it sees (shown): as of filters it, and
// in sharing mode none that changed a file not shown, nor a part of a move
// whose other side isn't (PartUnshown): in a wiki kept in one store the
// move is one commit, which changed both.
func (cn *Content) changesKept(past *access.PastSeer, of history.ChangesOf, shown func(sha, path string) bool) func(history.LogEntry) bool {
	return func(e history.LogEntry) bool {
		if of.Sharing && (e.Hidden > 0 || slices.ContainsFunc(e.Outside, func(c history.FileChange) bool { return !shown(string(e.Sha.ID), c.Path) }) ||
			cn.PartUnshown(shown, e.Sha, e.Msg, e.CommitMark, allChanges(e))) {
			return false
		}
		// Who made it through what, with whom and its source, as
		// CommitSaid tells them: none of a commit told in Zonewiki's words.
		if (of.Assistant || of.Via != "" || of.Outside || of.By != "") && splitOf(past, of.Sharing, e, nil).Told() {
			e.CommitMark = history.CommitMark{}
		}
		return of.Takes(e.Author, e.CommitMark)
	}
}

// renamesOf: renames of the commits shas (those partSaid asks of:
// changesSplits).
func (cn *Content) renamesOf(vs []storage.VersionAt) *pages.Renames {
	return &pages.Renames{Cn: cn.Pages, Versions: vs}
}

// UserNames: the wiki's users by name, sorted; none before the naming.
func (cn *Content) UserNames() []string {
	var names []string
	for name := range cn.Settings().Users {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// UndoOffers: for each of the commits (newest first, as user sees them)
// what Changes offers to undo, by sha. It offers what UndoChangesOp will
// most likely do, cheaply, from what the list knows (the commits' files
// and the tasks they name, ct: those user sees now); the operation checks
// again, and exactly. An undo takes a commit back whole, so each is asked
// about with all its files (wholeEntry), whatever of them the list shows: a
// list of the watched pages or of a folder offers what the list of all
// changes offers.
//
//zone:complex 18
func (cn *Content) UndoOffers(user access.Asker, listed []history.LogEntry, ct history.ChangedTasks) map[storage.VersionAt]history.UndoOffer {
	offers := map[storage.VersionAt]history.UndoOffer{}
	if len(listed) == 0 || cn.ChangesNothing(user) || user.Name == store.Visitor {
		return offers
	}
	entries := make([]history.LogEntry, len(listed))
	for i, e := range listed {
		entries[i] = cn.wholeEntry(e, user)
	}
	latest := cn.RecentCommits(storesOf(listed))
	runs := map[string][]history.LogEntry{} // who (name and address), through what and in which store → their run of work being read
	finish := func(key string) {
		if run := runs[key]; len(run) > 1 && cn.UndoneTogether(run, latest) && cn.putsTasksBack(user, run, ct) {
			o := offers[run[0].Sha]
			for _, e := range run {
				o.Session = append(o.Session, e.Sha)
			}
			by := "an assistant"
			if run[0].Via() != "" {
				by = run[0].Via()
			}
			o.SessionSays = fmt.Sprintf("the %d changes %s made from %s to %s", len(run), by,
				run[len(run)-1].Time, run[0].Time)
			offers[run[0].Sha] = o
		}
		delete(runs, key)
	}
	for i, e := range entries {
		if !cn.undoable(user, listed[i], latest, ct) {
			continue
		}
		if cn.UndoneTogether([]history.LogEntry{e}, latest) && cn.putsTasksBack(user, []history.LogEntry{e}, ct) {
			offers[e.Sha] = history.UndoOffer{Undo: e.Sha}
		}
		if !e.ByAssistant() {
			continue
		}
		// A run is one store's: an undo takes back the versions of one store
		// only (UndoChangesOp refuses two).
		key := e.Author + "\x00" + e.Email + "\x00" + e.Assistant + "\x00" + string(e.Sha.Store)
		if run := runs[key]; len(run) > 0 && history.CommitTime(run[len(run)-1]).Sub(history.CommitTime(e)) > history.SessionGap {
			finish(key)
		}
		runs[key] = append(runs[key], e)
	}
	for key := range runs {
		finish(key)
	}
	return offers
}

// storesOf: the stores the entries' versions are of, each once, in the
// order of their first: those whose undo windows Changes reads.
func storesOf(entries []history.LogEntry) []storage.StoreKey {
	var keys []storage.StoreKey
	for _, e := range entries {
		if !slices.Contains(keys, e.Sha.Store) {
			keys = append(keys, e.Sha.Store)
		}
	}
	return keys
}

// undoable: user may undo e, a commit as a list has it, by what an undo
// asked directly is let through by (UndoRefusal: of all its files, among
// the latest commits, its first line as CommitOf reads it, its mark), and the tasks it names are each one they see (or
// one deleted for good): what the list knows of a conflict before
// undoneTogether, as one they don't see now isn't as the change left it.
func (cn *Content) undoable(user access.Asker, e history.LogEntry, latest history.RecentCommits, ct history.ChangedTasks) bool {
	if cn.UndoRefusal(user, e.Sha.String(), e.Sha, history.CommitWhat(e.Msg, e.CommitMark), e.CommitMark, allChanges(e), func() bool { return latest.Has(e.Sha) }) != nil {
		return false
	}
	for _, id := range e.Tasks {
		if ct.Seen[id] == nil && !ct.Gone[id] {
			return false
		}
	}
	return true
}

// putsTasksBack: user may put back each task the commits of run changed,
// as their undo asks it (TaskUndoPlan, MayUndoTask, with each task as
// the last of them left it), so that Changes offers no undo that is
// refused whatever happened since. Asked only where their task files lie
// in more than one place (a move between spaces): reading the history
// for every commit listed would cost the list a git show per task file,
// and within one place the general refusals (undoable) are what the
// list asks. A history that can't be read offers nothing.
func (cn *Content) putsTasksBack(user access.Asker, run []history.LogEntry, ct history.ChangedTasks) bool {
	files := map[storage.VersionAt][]history.FileChange{}
	var versions []storage.VersionAt
	places := map[place.Place]bool{}
	for _, e := range run {
		for _, c := range allChanges(e) {
			if owner, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
				places[cn.OwnerPlace(owner)] = true
				files[e.Sha] = append(files[e.Sha], c)
			}
		}
		if files[e.Sha] != nil {
			versions = append(versions, e.Sha)
		}
	}
	if len(places) < 2 {
		return true
	}
	plan, err := cn.TaskUndoPlan(versions, files) // each in its row's store
	if err != nil {
		return false
	}
	lists := ct.Lists
	if lists == nil {
		lists = cn.TaskLists(user)
	}
	for _, u := range plan {
		if cn.MayUndoTask(user, u, u.Left, lists) != nil {
			return false
		}
	}
	return true
}

// undoneTogether: nothing but the commits of run changed their pages since the
// oldest of them did, nor the tasks they name: a later commit that
// changed one of their task files names none of their tasks, and names
// every task it changed. A task file one of them changed without naming
// every task it changed (by hand, more than history.TaskTrailersMost) is asked
// as a page is: no later commit changed it. Nothing is asked of a list's
// registry (undoFilesAsked). Asked of the run's store's commits alone (a
// run is one store's, and its window too): a commit of another store at
// the same rel is none of its file's.
//
//zone:complex 20
func (cn *Content) UndoneTogether(run []history.LogEntry, latest history.RecentCommits) bool {
	touched := map[string]map[storage.VersionAt]bool{} // file → the run's commits that changed it
	names := map[string]bool{}                         // the tasks the run names
	asPage := map[string]bool{}                        // the task files a commit of run changed without naming all it changed
	for _, e := range run {
		for _, f := range cn.undoFilesAsked(e.Files) {
			if touched[f] == nil {
				touched[f] = map[storage.VersionAt]bool{}
			}
			touched[f][e.Sha] = true
			asPage[f] = asPage[f] || len(e.Tasks) == 0 || e.MoreTasks > 0
		}
		for _, id := range e.Tasks {
			names[id] = true
		}
	}
	for f, ours := range touched {
		since := ofOursStore(latest.Files[f], ours)
		if len(since) < len(ours) {
			return false
		}
		if _, isTasks := cn.TaskFiles.FileOwner(f); !isTasks || asPage[f] {
			for _, sha := range since[:len(ours)] {
				if !ours[sha] {
					return false
				}
			}
			continue
		}
		// A task file: other commits change other tasks in it. Those
		// after the oldest of ours, newest first until it.
		left := len(ours)
		for _, sha := range since {
			if ours[sha] {
				if left--; left == 0 {
					break
				}
				continue
			}
			m := latest.Tasks[sha]
			if len(m.Tasks) == 0 || m.MoreTasks > 0 || slices.ContainsFunc(m.Tasks, func(id string) bool { return names[id] }) {
				return false
			}
		}
		if left > 0 {
			return false
		}
	}
	return true
}

// undoFilesAsked: of files, those a later change of which UndoneTogether
// asks about: no list's registry, which a pin or a drag of a task changes
// too; the undo asks its settings one by one (TagSettingsUndoLocked).
func (cn *Content) undoFilesAsked(files []string) []string {
	return slices.DeleteFunc(slices.Clone(files), func(f string) bool { _, isLists := cn.TaskFiles.ListsOwner(f); return isLists })
}

// ofOursStore: of the versions all, those of the store of ours (a run's
// versions, all of one store), in their order.
func ofOursStore(all []storage.VersionAt, ours map[storage.VersionAt]bool) []storage.VersionAt {
	var key storage.StoreKey
	for v := range ours {
		key = v.Store
		break
	}
	return slices.DeleteFunc(slices.Clone(all), func(v storage.VersionAt) bool { return v.Store != key })
}

// wholeEntry: the commit e with all its files, as the list of all changes has it
// for user: the files a narrower list left out (those it doesn't show of
// the paths it asked git for, and those outside them) are its files too
// where user sees them, and hidden ones where not. Seen as what lies on
// disk is (CanSeePath), as an undo writes them.
func (cn *Content) wholeEntry(e history.LogEntry, user access.Asker) history.LogEntry {
	if len(e.HiddenChanges())+len(e.Outside) == 0 {
		return e
	}
	e.Files, e.Hidden = slices.Clone(e.Files), 0
	for _, c := range slices.Concat(e.HiddenChanges(), e.Outside) {
		if cn.CanSeePath(user, c.Path) {
			e.Files = append(e.Files, c.Path)
			e.Kinds += string(c.Kind)
		} else {
			e.Hidden++
		}
	}
	return e
}

// commitNamed: the commit sha names, handed in as a list door takes a
// version (Shared.Version, its spaces and case taken off), its id whole,
// and what it says it did (CommitOf); false for none.
func (cn *Content) commitNamed(sha string) (storage.VersionAt, string, bool) {
	v, ok := cn.Version(strings.ToLower(strings.TrimSpace(sha)))
	full, what, found := cn.CommitOf(v)
	return full, what, ok && found
}

// UndoneSaid: what Changes says of the undo the commits shas made (its
// parts, of an undo in several stores), UndoneSays of what they put back
// and took away, read again from each commit, which user sees all of and
// may undo in turn (undoAsked), and of what became of its other parts
// (rest, fixed words). A part user doesn't see all of or may not undo
// (one Changes only tells them of, which keeps its Step and so is among
// the shas undoneOnTop groups) is left out, the rest said all the same;
// "" where one of them is no undo, or nothing is left to say. An undo
// goes back to Changes with its shas alone, so no words of a link are
// said there.
func (cn *Content) UndoneSaid(user access.Asker, rest history.UndoRest, shas ...string) string {
	u := &history.Undone{Rest: rest}
	for _, sha := range shas {
		if !cn.undoneIn(user, sha, u) {
			return ""
		}
	}
	if len(u.Pages())+len(u.FilesBack)+len(u.FilesGone)+len(u.TasksBack)+len(u.TasksGone)+len(u.TasksReturned)+u.Settings == 0 {
		return ""
	}
	return history.UndoneSays(u)
}

// OwnUndo: the commit sha names is an undo user made themselves (or an
// assistant of theirs) alone, for Changes that can't show its list and
// says only that it was made: so an address made up tells nobody of an
// undo they didn't make. What it changed is neither read nor told. False
// too where the commit can't be read.
func (cn *Content) OwnUndo(user access.Asker, sha string) bool {
	v, h, ok := cn.HistoryOfVersion(strings.ToLower(strings.TrimSpace(sha)))
	if !ok {
		return false
	}
	c, err := h.Change(context.Background(), v.ID)
	if err != nil {
		return false
	}
	mark := history.CommitMarkOfMessage(c.Message)
	return commitwords.ChangeUndone.StartsLike(history.CommitWhat(history.Subject(c.Message), mark)) &&
		history.WrittenFor(user.Name, cn.CommitAuthor(c.Author), c.Email) && !mark.OthersWith(user.Name)
}

// undoneIn: what the undo the commit sha made put back and took away,
// added to u (UndoneSaid), nothing where user doesn't see all of it or
// may not undo it in turn; false for a commit that is no undo, or whose
// tasks can't be read.
func (cn *Content) undoneIn(user access.Asker, sha string, u *history.Undone) bool {
	v, what, ok := cn.commitNamed(sha)
	if !ok || !commitwords.ChangeUndone.StartsLike(what) {
		return false
	}
	full := string(v.ID)
	a, err := cn.UndoAsked(user, []storage.VersionAt{v})
	if err != nil {
		return true
	}
	for _, rel := range a.Files {
		took := a.How[rel][full] == 'D' // what the undo took away its changes had made
		if _, upload := a.Uploads[rel]; upload && took {
			u.FilesGone = append(u.FilesGone, rel)
		} else if upload {
			u.FilesBack = append(u.FilesBack, rel)
		} else if slug := strings.TrimSuffix(rel, ".md"); took {
			u.Gone = append(u.Gone, slug)
		} else {
			u.Back = append(u.Back, slug)
		}
	}
	return cn.undoneTasksIn(user, v, a, u)
}

// undoneTasksIn: undoneIn's tasks and settings (those user sees), of the
// undo v, read as a; false where one can't be read.
func (cn *Content) undoneTasksIn(user access.Asker, v storage.VersionAt, a *pages.UndoAsk, u *history.Undone) bool {
	lists, err := cn.TagSettingsOfCommit(v, a.Lists[v])
	if err != nil {
		return false
	}
	if len(lists) > 0 {
		u.Settings += cn.TagSettingsSeen(user, lists)
	}
	if files := a.Tasks[v]; files != nil {
		changed, err := cn.TasksOfCommit(v, files)
		if err != nil {
			return false
		}
		for _, id := range tasksyntax.SortedKeys(changed) {
			// As the undo's own plan had it: to what it put back, left
			// what it found.
			c := &tasklogic.TaskUndo{ID: id, To: changed[id].Left, Left: changed[id].To}
			switch title := c.Title().String(); {
			case c.To == nil:
				u.TasksGone = append(u.TasksGone, title)
			case c.Left == nil:
				u.TasksReturned = append(u.TasksReturned, title)
			default:
				u.TasksBack = append(u.TasksBack, title)
			}
		}
	}
	return true
}

// TasksOfChanges: the tasks the commits name, as user sees them. In
// sharing mode not one in a list that is not for sharing, nor one in no
// list (a user's Inbox), as the list switcher leaves them out
// (ListHidden).
func (cn *Content) TasksOfChanges(user access.Asker, entries []history.LogEntry, sharing bool) history.ChangedTasks {
	ids := map[string]bool{}
	for _, e := range entries {
		for _, id := range e.Tasks {
			ids[id] = true
		}
	}
	ct := history.ChangedTasks{Seen: map[string]*access.Task{}, Gone: map[string]bool{}}
	if len(ids) == 0 {
		return ct
	}
	ct.Seen, ct.Gone = cn.TasksOfIDs(user, ids)
	ct.Lists = cn.TaskLists(user)
	if sharing {
		for id, t := range ct.Seen {
			l, ok := ct.Lists[tasksyntax.TaskListRef(t, ct.Lists)]
			if ok && l.NoShare || !ok {
				delete(ct.Seen, id)
			}
		}
	}
	return ct
}

// ChangeItems: what a commit changed, each thing once: its pages by slug,
// any other file (an upload) by its path, then the tasks it names that its
// reader sees (ct), each by its title now; "Tasks" for its task files when
// it names none of them ("other tasks" beside those it names when it
// changed more than it names, or one deleted for good since). A task the
// reader doesn't see adds nothing. A part of a page's move across stores
// whose both sides its reader sees adds the other side (its Across): the
// new page, or the old name's history.
func (cn *Content) ChangeItems(e history.LogEntry, ct history.ChangedTasks) []history.ChangeItem {
	var items []history.ChangeItem
	seen := map[string]bool{}
	add := func(item history.ChangeItem) {
		if key := item.Label + "\x00" + item.Href; !seen[key] {
			seen[key] = true
			items = append(items, item)
		}
	}
	tasks := false
	for _, f := range e.Files {
		if tasksyntax.IsTaskFile(f) {
			tasks = true
			continue
		}
		item := history.ChangeItem{Label: f}
		if slug, isPage := strings.CutSuffix(f, ".md"); isPage && cn.PageNamed(slug) {
			item = history.ChangeItem{Label: slug, Href: mdtext.PathURL("diff", slug) + "/" + string(e.Sha.ID)}
		}
		add(item)
	}
	if other := cn.AcrossItem(e.Across); other.Label != "" {
		add(other)
	}
	if !tasks {
		return items
	}
	named, unnamed := 0, len(e.Tasks) == 0 || e.MoreTasks > 0
	for _, id := range e.Tasks {
		if t := ct.Seen[id]; t != nil {
			add(history.ChangeItem{Label: history.TaskLabel(t), Href: cn.TaskLink(t, tasksyntax.TaskListRef(t, ct.Lists)), Task: t.ID})
			named++
		} else if ct.Gone[id] {
			unnamed = true
		}
	}
	if named == 0 || unnamed {
		label := "Tasks"
		if named > 0 {
			label = "other tasks"
		}
		add(history.ChangeItem{Label: label, Href: "/tasks"})
	}
	return items
}

// AcrossItem: the link of a row to the other side of a page's move
// across stores (a): the new page, or the old name's history; none
// (Label "") where a is zero.
func (cn *Content) AcrossItem(a history.MovedAcross) history.ChangeItem {
	switch {
	case a.Slug == "":
		return history.ChangeItem{}
	case a.Away:
		return history.ChangeItem{Label: a.Slug, Href: mdtext.PathURL("page", a.Slug)}
	}
	return history.ChangeItem{Label: a.Slug, Href: mdtext.PathURL("history", a.Slug)}
}

// UncommittedEntries: the uncommitted files of the parts of the wiki user
// sees (UncommittedSeen; which of them they see is judged file by file by
// the caller), a page's with its slug and title; an error where the
// history couldn't say which they are (never an empty list, "all
// committed").
func (cn *Content) UncommittedEntries(user access.Asker) ([]history.UncommittedFile, error) {
	files, err := cn.UncommittedSeen(user)
	if err != nil {
		return nil, err
	}
	for i, f := range files {
		if strings.HasSuffix(f.Filepath, ".md") && !strings.HasPrefix(f.Filepath, "_assets") {
			f.Slug = strings.TrimSuffix(f.Filepath, ".md")
			// Its title from the page the store reads: not through a symlink,
			// whose target may be a page the list's reader doesn't see; its
			// name where there's none to read (a title is no secret).
			f.Title = mdtext.SlugDisplayName(f.Slug)
			if text, err := cn.ReadPage(context.Background(), f.Slug); err == nil {
				f.Title = mdtext.PageTitle(text, f.Slug)
			} else if !errors.Is(err, storage.ErrNotExist) {
				oplog.Logf("the uncommitted page %s couldn't be read: %v", f.Slug, err)
			}
			files[i] = f
		}
	}
	return files, nil
}
