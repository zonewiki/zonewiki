// The wiki's recent commits as their reader may see them, for the Changes
// page (changesweb.go) and the MCP tool history: when, who, what, which
// pages and tasks (docs/spec/rendering.md, Changes); a page's versions the
// same way, its log across renames (GitLog), the uncommitted files; what
// a commit's trailers say (whether an assistant wrote it, which, where its
// text is from, the tasks it changed), and what a row of Changes offers
// to undo.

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
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// WikiChanges: the wiki's latest commits, newest first, as user sees them,
// for every door that lists them (Changes in the browser, the MCP tool
// history): of a commit only the files they may see (CanSeeInHistoryAt; of the
// watched changes only the pages they watch), not a
// commit that changed none of those (but history.OwnStateCommit), and its message without the names of
// what they don't see (HideNames), which are taken from all the commit's
// files, not only those the filter asked git for: a commit listed for a
// watched page may name a private one it moved there. In sharing mode a
// commit shows only when all it changed shows: its message names what it
// changed, so that too is asked of all the commit's files, also of those
// a filter's paths leave out. An error where git couldn't give the log
// (changesLog).
func (cn *Content) WikiChanges(user access.Asker, of history.ChangesOf, limit int) ([]history.LogEntry, error) {
	return cn.ChangesSeen(cn.PastSeer(user), of, limit)
}

// changesSeen: WikiChanges, of the reader of past.
func (cn *Content) ChangesSeen(past *access.PastSeer, of history.ChangesOf, limit int) ([]history.LogEntry, error) {
	user := past.Seer
	shown := cn.changesShown(past, of)
	see, keep := shown, changesKept(past, of, shown)
	var paths []string
	if of.Under != "" {
		paths = []string{of.Under + "/"}
	}
	if of.Watched {
		// Git is asked for the watched pages and folders alone, and of a
		// watched folder only its pages are listed (not its tasks' files).
		w := cn.WatchesOf(user.Name)
		if paths = w.pathspecs(of.Under); len(paths) == 0 || !cn.MayWatch(user) {
			return nil, nil
		}
		see = watchedSee(w, shown)
	}
	entries, err := cn.changesLog(of.Since, paths, limit, see, keep)
	if err != nil {
		return nil, err
	}
	splits, asks := changesSplits(past, entries, of.Watched)
	rn := cn.renamesOf(asks)
	for i := range entries {
		e := &entries[i]
		hidden := changeHiddenPaths(past, e)
		if !history.OwnStateCommit(*e) {
			e.Msg = cn.commitSaid(user, e.Sha, e.Msg, &e.CommitMark, splits[i], hidden, rn)
		}
	}
	return entries, nil
}

// changesShown: whether changesSeen shows the reader of past the file at
// path in the commit sha, as of filters it (in sharing mode no page of a
// page that isn't shared).
func (cn *Content) changesShown(past *access.PastSeer, of history.ChangesOf) func(sha, path string) bool {
	return func(sha, path string) bool {
		if !past.At(path, sha) {
			return false
		}
		slug, isPage := strings.CutSuffix(path, ".md")
		if !of.Sharing || !isPage {
			return true
		}
		return !cn.IsNoshare(slug)
	}
}

// watchedSee: of the files shown, the watched pages (w) alone.
func watchedSee(w Watched, shown func(sha, path string) bool) func(sha, path string) bool {
	return func(sha, path string) bool {
		slug, isPage := strings.CutSuffix(path, ".md")
		if _, ok := w.Covers(slug); !isPage || !ok {
			return false
		}
		return shown(sha, path)
	}
}

// changesSplits: each listed commit's files split by what the reader of
// past sees, and the commits whose renames are asked (history.AsksRenames).
func changesSplits(past *access.PastSeer, entries []history.LogEntry, watched bool) ([]history.CommitSplit, []string) {
	splits := make([]history.CommitSplit, len(entries))
	var asks []string
	for i, e := range entries {
		// What the log asked already isn't asked again: a listed file is
		// one user sees, and one the log's see didn't take is one they
		// don't, but where see asks more (the watched pages).
		known := make(map[string]bool, len(e.Files)+len(e.HiddenChanges()))
		for _, f := range e.Files {
			known[f] = true
		}
		if !watched {
			for _, c := range e.HiddenChanges() {
				known[c.Path] = false
			}
		}
		if splits[i] = splitSeen(past, e.Sha, allChanges(e), known); splits[i].AsksRenames() {
			asks = append(asks, e.Sha)
		}
	}
	return splits, asks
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
	// task's file or a list does HideNames look at the files: of any
	// other the files outside aren't asked about.
	if history.MayNameHidden(e.Msg) {
		for _, c := range e.Outside {
			if !past.At(c.Path, e.Sha) {
				hidden = append(hidden, c.Path)
			}
		}
	}
	return hidden
}

// changesKept: whether changesSeen lists a commit (changesLog's keep) to
// the reader of past, of the files it sees (shown): as of filters it.
func changesKept(past *access.PastSeer, of history.ChangesOf, shown func(sha, path string) bool) func(history.LogEntry) bool {
	return func(e history.LogEntry) bool {
		// Who made it through what and its source, as commitSaid tells
		// them: none of a commit they don't see all of.
		if (of.Assistant || of.Via != "" || of.Outside) && !seesWhole(past, e.Sha, allChanges(e)) {
			e.CommitMark = history.CommitMark{}
		}
		return of.Takes(e.Author, e.CommitMark) &&
			!(of.Sharing && (e.Hidden > 0 || slices.ContainsFunc(e.Outside, func(c history.FileChange) bool { return !shown(e.Sha, c.Path) })))
	}
}

// commitSaid: what the commit sha, its files split by what user sees of
// them (split), and whose message is msg, says to user (What a commit
// says to whom in docs/spec/rendering.md). Who sees every file of it
// reads it as written, the names in it they may not see taken out all
// the same (HideNames: with them those of unlisted, the files a list of
// the watched pages leaves out). Anyone else, and anyone of a commit
// whose files aren't known, reads Zonewiki's words alone, never its
// committer's: no subject, body, source or assistant (m is cleared),
// worked out from the files they see alone (partSaid; rn: what the
// commits of the list renamed), so what they read doesn't depend on the
// commit's shape or on what it holds where they don't see, tasks' files
// as much as pages. Every door that shows a commit's words asks it
// (WikiChanges, PageLog).
func (cn *Content) commitSaid(user access.Asker, sha, msg string, m *history.CommitMark, split history.CommitSplit, unlisted []string, rn *renames) string {
	if !split.Told() {
		return cn.HideCommitNames(user, sha, msg, unlisted)
	}
	*m = history.CommitMark{}
	return cn.partSaid(sha, split.Seen, rn)
}

// splitSeen: the commit sha's files (changes) as its reader sees them in the
// history (CanSeeInHistoryAt), but where known says already. No files at
// all: unknown, as no commit a door lists changed none.
func splitSeen(ps *access.PastSeer, sha string, changes []history.FileChange, known map[string]bool) history.CommitSplit {
	s := history.CommitSplit{Unknown: len(changes) == 0}
	for _, c := range changes {
		sees, ok := known[c.Path]
		if !ok {
			sees = ps.At(c.Path, sha)
		}
		if sees {
			s.Seen = append(s.Seen, c)
		} else {
			s.Hidden = append(s.Hidden, c)
		}
	}
	return s
}

// seesWhole: the reader of past reads the commit as written, who made it
// through what and its source too (commitSaid): they see every one of its
// files (changes; none: not known, so not seen whole).
func seesWhole(past *access.PastSeer, sha string, changes []history.FileChange) bool {
	return !splitSeen(past, sha, changes, nil).Told()
}

// partSaid: Zonewiki's words for the part of the commit sha its reader
// sees (seen), beside files they don't, a phrase for each kind
// of change, "; " between them, as git pairs a deleted file with an added
// one in the commit (a rename: rn, which Zonewiki's own moves are). A
// page renamed where they see, from and to, "Rename a to b" (more than
// one: "Move N pages and M files", pages and other files apart). A page renamed from where they see to where they
// don't, "Moved “a” out of this space"; one renamed the other way,
// "Moved in from another space"; a delete or an add git pairs with
// nothing is "Delete a", "Create b", so nothing is told of a file out of
// their sight. "Update c" of one changed; other files alike by their
// paths; "Change tasks" for tasks' files. A phrase of more than one
// names their number ("Update 3 pages"), a folder's pages moved out the
// folder. Nothing they see (a commit whose files aren't known): "Change
// files you don't see". The words are entries of Zonewiki's own commit
// wordings (go/internal/commitwords: "Update p" reads Edited in a page's
// history; a rename's reader of one end alone is told
// commitwords.PageMovedIn or commitwords.PageMovedOut),
// each name on one line.
func (cn *Content) partSaid(sha string, seen []history.FileChange, rn *renames) string {
	seenPaths := make(map[string]bool, len(seen))
	for _, c := range seen {
		seenPaths[c.Path] = true
	}
	gone, added, changed, tasks := history.SortSeen(seen)
	var moves map[string]string // old → new, as git finds them
	if len(gone) > 0 || len(added) > 0 {
		moves = rn.of(sha)
	}
	m := history.SortMoves(gone, added, moves, seenPaths)
	phrases := m.Said()
	phrases = append(phrases, history.SomeSaid(commitwords.PageDeleted, commitwords.SomeDeleted, m.Deleted)...)
	phrases = append(phrases, history.SomeSaid(commitwords.PageCreated, commitwords.SomeCreated, m.Created)...)
	phrases = append(phrases, history.SomeSaid(commitwords.PageUpdated, commitwords.SomeUpdated, changed)...)
	if tasks {
		phrases = append(phrases, commitwords.TasksChanged.Say())
	}
	if len(phrases) == 0 {
		return commitwords.NoneSeen.Say()
	}
	return strings.Join(phrases, "; ")
}

// renames: the files each of a list's commits renamed, old → new name
// (CommitsRenames), asked of git once for all the commits shas, the first
// time one is asked of (of).
type renames struct {
	cn   *Content
	shas []string
	got  map[string]map[string]string
}

// renamesOf: renames of the commits shas (those partSaid asks of:
// history.AsksRenames).
func (cn *Content) renamesOf(shas []string) *renames {
	return &renames{cn: cn, shas: shas}
}

// of: what the commit sha renamed (none for one renamesOf wasn't given).
func (r *renames) of(sha string) map[string]string {
	if r.got == nil {
		r.got = r.cn.CommitsRenames(r.shas)
	}
	return r.got[sha]
}

// PageLog: a page's versions (GitLog) user may see (CanSeeInHistoryAt):
// those since it came into its space (a page's history doesn't cross
// spaces), each saying what commitSaid says to user (in Zonewiki's words
// where they don't see all of its commit: a move's entry "Moved in from
// another space", or out of this space at the old name). An error where
// git couldn't give the log (GitLog).
func (cn *Content) PageLog(user access.Asker, path string) ([]history.GitEntry, error) {
	return cn.PageLogSeen(cn.PastSeer(user), path)
}

// pageLogSeen: PageLog, of the reader of past.
func (cn *Content) PageLogSeen(past *access.PastSeer, path string) ([]history.GitEntry, error) {
	user := past.Seer
	log, err := cn.pageLog(path, 0)
	if err != nil {
		return nil, err
	}
	var seen []pageVersion
	for _, v := range log {
		if past.At(v.Path, v.Sha) {
			seen = append(seen, v)
		}
	}
	// Every version's files and moves, from the log that listed it, for
	// what each says to user.
	splits := make([]history.CommitSplit, len(seen))
	rn := &renames{got: map[string]map[string]string{}}
	for i, v := range seen {
		if splits[i] = splitSeen(past, v.Sha, v.files, map[string]bool{v.Path: true}); splits[i].AsksRenames() && v.renames != nil {
			rn.got[v.Sha] = v.renames
		}
	}
	out := make([]history.GitEntry, len(seen))
	for i := range seen {
		e := &seen[i].GitEntry
		e.Msg = cn.commitSaid(user, e.Sha, e.Msg, &e.CommitMark, splits[i], nil, rn)
		if user.Name == store.Visitor && !history.WrittenFor(people.VisitorAuthor, e.Author, e.Email) {
			e.Author = "" // a public wiki's visitor learns no user's name
		}
		out[i] = *e
	}
	return out, nil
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
func (cn *Content) UndoOffers(user access.Asker, listed []history.LogEntry, ct history.ChangedTasks) map[string]history.UndoOffer {
	offers := map[string]history.UndoOffer{}
	if len(listed) == 0 || cn.ChangesNothing(user) || user.Name == store.Visitor {
		return offers
	}
	entries := make([]history.LogEntry, len(listed))
	for i, e := range listed {
		entries[i] = cn.wholeEntry(e, user)
	}
	latest := cn.recentCommits()
	runs := map[string][]history.LogEntry{} // who (name and address) and through what → their run of work being read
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
		key := e.Author + "\x00" + e.Email + "\x00" + e.Assistant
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

// undoable: user may undo e, a commit as a list has it, by what an undo
// asked directly is let through by (undoRefusal: of all its files, among
// the latest commits, its first line as commitOf reads it), and the tasks it names are each one they see (or
// one deleted for good): what the list knows of a conflict before
// undoneTogether, as one they don't see now isn't as the change left it.
func (cn *Content) undoable(user access.Asker, e history.LogEntry, latest history.RecentCommits, ct history.ChangedTasks) bool {
	if cn.undoRefusal(user, e.Sha, e.Sha, history.CommitWhat(e.Msg, e.CommitMark), allChanges(e), latest.Has(e.Sha)) != nil {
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
// as their undo asks it (taskUndoPlan, mayUndoTask, with each task as
// the last of them left it), so that Changes offers no undo that is
// refused whatever happened since. Asked only where their task files lie
// in more than one place (a move between spaces): reading the history
// for every commit listed would cost the list a git show per task file,
// and within one place the general refusals (undoable) are what the
// list asks. A history that can't be read offers nothing.
func (cn *Content) putsTasksBack(user access.Asker, run []history.LogEntry, ct history.ChangedTasks) bool {
	files := map[string][]history.FileChange{}
	var shas []string
	places := map[place.Place]bool{}
	for _, e := range run {
		for _, c := range allChanges(e) {
			if owner, isTasks := cn.TaskFiles.FileOwner(c.Path); isTasks {
				places[cn.OwnerPlace(owner)] = true
				files[e.Sha] = append(files[e.Sha], c)
			}
		}
		if files[e.Sha] != nil {
			shas = append(shas, e.Sha)
		}
	}
	if len(places) < 2 {
		return true
	}
	plan, err := cn.taskUndoPlan(shas, files)
	if err != nil {
		return false
	}
	lists := ct.Lists
	if lists == nil {
		lists = cn.TaskLists(user)
	}
	for _, u := range plan {
		if cn.mayUndoTask(user, u, u.Left, lists) != nil {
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
// as a page is: no later commit changed it.
func (cn *Content) UndoneTogether(run []history.LogEntry, latest history.RecentCommits) bool {
	touched := map[string]map[string]bool{} // file → the run's commits that changed it
	names := map[string]bool{}              // the tasks the run names
	asPage := map[string]bool{}             // the task files a commit of run changed without naming all it changed
	for _, e := range run {
		for _, f := range e.Files {
			if touched[f] == nil {
				touched[f] = map[string]bool{}
			}
			touched[f][e.Sha] = true
			asPage[f] = asPage[f] || len(e.Tasks) == 0 || e.MoreTasks > 0
		}
		for _, id := range e.Tasks {
			names[id] = true
		}
	}
	for f, ours := range touched {
		if len(latest.Files[f]) < len(ours) {
			return false
		}
		if _, isTasks := cn.TaskFiles.FileOwner(f); !isTasks || asPage[f] {
			for _, sha := range latest.Files[f][:len(ours)] {
				if !ours[sha] {
					return false
				}
			}
			continue
		}
		// A task file: other commits change other tasks in it. Those
		// after the oldest of ours, newest first until it.
		left := len(ours)
		for _, sha := range latest.Files[f] {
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

// UndoneSaid: what Changes says of the undo the commit sha made (UndoneSays
// of what it put back and took away), read again from the commit, which
// user sees all of and may undo in turn (undoAsked); "" for a commit that
// is no undo, or that isn't so. An undo goes back to Changes with its sha
// alone, so no words of a link are said there.
func (cn *Content) UndoneSaid(user access.Asker, sha string) string {
	full, what, ok := cn.commitOf(strings.ToLower(strings.TrimSpace(sha)))
	if !ok || !commitwords.ChangeUndone.StartsLike(what) {
		return ""
	}
	a, err := cn.UndoAsked(user, []string{full})
	if err != nil {
		return ""
	}
	u := &history.Undone{}
	for _, rel := range a.Files {
		took := a.How[rel][full] == 'D' // what the undo took away its changes had made
		if _, upload := a.uploads[rel]; upload && took {
			u.FilesGone = append(u.FilesGone, rel)
		} else if upload {
			u.FilesBack = append(u.FilesBack, rel)
		} else if slug := strings.TrimSuffix(rel, ".md"); took {
			u.Gone = append(u.Gone, slug)
		} else {
			u.Back = append(u.Back, slug)
		}
	}
	if files := a.Tasks[full]; files != nil {
		changed, err := cn.tasksOfCommit(full, files)
		if err != nil {
			return ""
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
	if len(u.Pages())+len(u.FilesBack)+len(u.FilesGone)+len(u.TasksBack)+len(u.TasksGone)+len(u.TasksReturned) == 0 {
		return ""
	}
	return history.UndoneSays(u)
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
	ct.Seen, ct.Gone = cn.tasksOfIDs(user, ids)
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
// reader doesn't see adds nothing.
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
		if slug, isPage := strings.CutSuffix(f, ".md"); isPage && cn.SafePath(slug) != "" {
			item = history.ChangeItem{Label: slug, Href: mdtext.PathURL("diff", slug) + "/" + e.Sha}
		}
		add(item)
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

// GitLog: the commits of a file, newest first, across renames; max 0: all.
// As git log --follow has them, but without it: --follow walks the whole
// history and compares every commit's files (2 s for a page at 200,000
// commits), where a log of one path asks the commit-graph's filters which
// commits touched it (0.1 s; WriteGraph in package gitrepo). So the path's
// own log is read (pageVersions: the history's Log of one name, moves
// found), and where a commit created the file by a rename (a move to it)
// the newest such commit ends what is the file's, and its history goes on under the
// old name from the commit before. A creation that is no rename (a page
// deleted and made again) goes on under the same name, as --follow does,
// and so does a rename from another place (OnePast): a page's history
// doesn't cross spaces, so in the one it entered it starts with the move
// (marked movedFrom), and what it was before is the old name's, read
// there. A page moved away and back reads its stretches in this place.
// A log the history couldn't give is an error, a missing .git too, not a
// file without commits: that is a repository with none yet.
func (cn *Content) GitLog(path string, max int) ([]history.GitEntry, error) {
	log, err := cn.pageLog(path, max)
	entries := make([]history.GitEntry, len(log))
	for i, v := range log {
		entries[i] = v.GitEntry
	}
	return entries, err
}

// pageLog: GitLog, each version with its files and moves (pageVersion).
func (cn *Content) pageLog(path string, max int) ([]pageVersion, error) {
	if !cn.Cfg.GitEnabled {
		return nil, nil
	}
	rel, ok := cn.WikiRel(path)
	if !ok {
		return nil, nil
	}
	h, err := cn.pageHistory()
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	var log []pageVersion
	before, name := "", rel
	for hops := 0; ; hops++ {
		n := 0
		if max > 0 {
			n = max - len(log)
		}
		got, err := pageVersions(ctx, h, before, name, n, cn.Zone(), cn.CommitAuthor)
		if err != nil {
			return nil, err
		}
		cut, err := cn.renameCut(ctx, h, got, name)
		if err != nil {
			return nil, err
		}
		if cut < 0 {
			return append(log, got...), nil
		}
		log = append(log, got[:cut+1]...)
		if (max > 0 && len(log) >= max) || hops == history.FollowMost {
			return log, nil
		}
		before, name = got[cut].Sha, got[cut].from
	}
}

// renameCut: of got, GitLog's versions of the file name, the newest that
// renamed another file of this place to it (cut, -1: none), its lines as
// the rename counts them, marking those that moved it in from another
// place (movedFrom); the lines of a move to name from another place or
// from name away counted as a log of name alone counts them (relLines),
// as before; an error where the history couldn't count them.
func (cn *Content) renameCut(ctx context.Context, h storage.History, got []pageVersion, name string) (cut int, err error) {
	for i := range got {
		v := &got[i]
		switch {
		case v.Created && v.from != "" && cn.OnePast(v.from, name):
			return i, nil
		case v.Created && v.from != "":
			v.MovedFrom = v.from
		case !v.away:
			continue
		}
		if v.Added, v.Deleted, err = relLines(ctx, h, v.Sha, name); err != nil {
			return -1, err
		}
	}
	return -1, nil
}

// UncommittedEntries: the uncommitted files, a page's with its slug and
// title; an error where the history couldn't say which they are (never
// an empty list, "all committed").
func (cn *Content) UncommittedEntries() ([]history.UncommittedFile, error) {
	us, err := cn.unversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})
	if err != nil {
		return nil, err
	}
	var files []history.UncommittedFile
	for _, u := range us {
		files = append(files, cn.UncommittedFileOf(u.Rel))
	}
	for i, f := range files {
		if strings.HasSuffix(f.Filepath, ".md") && !strings.HasPrefix(f.Filepath, "_assets") {
			f.Slug = strings.TrimSuffix(f.Filepath, ".md")
			// Its title from the page the store reads: not through a symlink,
			// whose target may be a page the list's reader doesn't see; its
			// name where there's none to read (a title is no secret).
			f.Title = mdtext.SlugDisplayName(f.Slug)
			if text, err := cn.readPage(context.Background(), f.Slug); err == nil {
				f.Title = mdtext.PageTitle(text, f.Slug)
			} else if !errors.Is(err, storage.ErrNotExist) {
				oplog.Logf("the uncommitted page %s couldn't be read: %v", f.Slug, err)
			}
			files[i] = f
		}
	}
	return files, nil
}
