// The wiki's recent commits as their reader may see them, for the Changes
// page (changesweb.go) and the MCP tool history: when, who, what, which
// pages and tasks (docs/spec/rendering.md, Changes); a page's versions the
// same way; what a commit's trailers say (whether an assistant wrote it,
// which, where its text is from, the tasks it changed), and what a row of
// Changes offers to undo.

package wiki

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
)

// AssistantMark ends the first line of a commit an assistant made (mcpMark),
// for whoever reads the history with git. It says nothing to Zonewiki: a page's
// name can end in it too ("notes (MCP)"), so what an assistant wrote is told
// by its trailer (commitMarkOf), and the mark is taken off only there.
const AssistantMark = "(MCP)"

// viaTrailerKey names the trailer every commit an assistant writes carries
// (CommitTrailers): which connection it came through, by the name its
// client gave when it was let in (grants.go), TokenVia for an MCP token.
// The name is the client's claim, and shown as one. A trailer is a line
// after the first, which no name in a commit message reaches (A name holds
// no line break in docs/spec/security.md).
const viaTrailerKey = "Assistant"

// TokenVia: what the Assistant trailer names for a write with an MCP token,
// which names no client (ClientName keeps a client from calling itself so).
const TokenVia = "MCP token"

// sourceTrailerKey names the trailer that says where an assistant's write
// has its text from, when not from its user: a web page, a mail, a file
// (the write tools' source). It is what the assistant says, and shown as
// that; what it tells a reader is that nobody here wrote these words.
const sourceTrailerKey = "Source"

// CommitTrailers: what follows the first line of an assistant's commit
// message: which connection it came through (via, a client's name; "" an
// MCP token) and where its text is from, each a line.
func CommitTrailers(via, source string) string {
	name := TokenVia
	if via != "" {
		name = ClientName(via)
	}
	lines := []string{viaTrailerKey + ": " + name}
	if source = OnOneLine(source, sourceMax); source != "" {
		lines = append(lines, sourceTrailerKey+": "+source)
	}
	return "\n\n" + strings.Join(lines, "\n")
}

// withTrailers: a commit message with these trailer lines added to the ones
// it has (Zonewiki's messages are a first line and, for an assistant's, its
// trailers: CommitTrailers), or after it.
func withTrailers(message string, lines []string) string {
	if len(lines) == 0 {
		return message
	}
	if strings.Contains(message, "\n\n") {
		return message + "\n" + strings.Join(lines, "\n")
	}
	return message + "\n\n" + strings.Join(lines, "\n")
}

// sourceMax: how long a write's source may be, in characters.
const sourceMax = 200

// OnOneLine: s on one line, without control characters, at most max characters.
func OnOneLine(s string, max int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	return tasksyntax.CutRunes(s, max, "")
}

// markFormat: a commit's Assistant and Source trailers in a git log format,
// for commitMarkOf: each value alone, on one line (the first, should a
// commit have several), with a \x1f between them.
const markFormat = "%(trailers:key=" + viaTrailerKey + ",valueonly,separator=%x20)\x1f" +
	"%(trailers:key=" + sourceTrailerKey + ",valueonly,separator=%x20)"

// CommitMark: what a commit says of an assistant's part in it, from its
// trailers alone (commitMarkOf).
type CommitMark struct {
	// Assistant: the connection an assistant wrote it through, as its
	// Assistant trailer names it (a client's name, noClientName, TokenVia);
	// "" for a commit no assistant wrote.
	Assistant string
	// Source: where its text is from, when the assistant said; "" for a
	// commit no assistant wrote.
	Source string
}

// commitMarkOf: the mark of a commit whose Assistant and Source trailers
// have these values (as markFormat gives them). The one place that decides
// whether an assistant wrote a commit: by the trailer that each of its
// writes carries (CommitTrailers), never by its message, which a page's
// name can make read like one ("Update notes (MCP)"). A commit from before
// 2026-11-20 has no such trailer when written with an MCP token, and is no
// assistant's; one made by hand says what its author wrote, as its author
// does.
func commitMarkOf(assistant, source string) CommitMark {
	if assistant = OnOneLine(assistant, ClientNameMost); assistant == "" {
		return CommitMark{}
	}
	return CommitMark{Assistant: assistant, Source: OnOneLine(source, sourceMax)}
}

// ByAssistant: an assistant wrote the commit.
func (m CommitMark) ByAssistant() bool { return m.Assistant != "" }

// Via: which assistant the commit names as its writer: its connection's
// name; "" for none (no assistant's, an MCP token's, a client that gave no
// name).
func (m CommitMark) Via() string {
	if m.Assistant == TokenVia || m.Assistant == noClientName {
		return ""
	}
	return m.Assistant
}

// Through: " through Claude" after who a commit is by, " through an
// assistant" for one that names none; "" for no assistant's.
func (m CommitMark) Through() string {
	switch {
	case !m.ByAssistant():
		return ""
	case m.Via() != "":
		return " through " + m.Via()
	}
	return " through an assistant"
}

// CommitWhat: what a commit with this first line and mark says it did, as
// the history shows it: an assistant's without AssistantMark.
func CommitWhat(subject string, m CommitMark) string {
	if !m.ByAssistant() {
		return subject
	}
	return strings.TrimSpace(strings.TrimSuffix(subject, AssistantMark))
}

// taskTrailerKey names the trailers of a commit that changed tasks, a task
// each, by its id (taskTrailers): which tasks Changes names for it, and
// whether a later commit changed one of them again (UndoOffers), without a
// task file read. The task store knows which tasks a write changed
// (taskfiles.Store.Touched); a commit names at most taskTrailersMost, and
// says how many more it changed (moreTasksTrailerKey).
const (
	taskTrailerKey      = "Task"
	moreTasksTrailerKey = "More-Tasks"
	taskTrailersMost    = 20
)

// taskTrailers: the trailer lines naming the tasks ids a commit changed:
// "Task: <id>" for each of the first taskTrailersMost whose id is one plain
// word (taskFolderRE: what Zonewiki makes, an import keeps; nothing that could
// start a line of its own), "More-Tasks: N" for the rest.
func taskTrailers(ids []string) []string {
	var lines []string
	more := 0
	for _, id := range ids {
		if len(lines) < taskTrailersMost && taskFolderRE.MatchString(id) {
			lines = append(lines, taskTrailerKey+": "+id)
		} else {
			more++
		}
	}
	if more > 0 {
		lines = append(lines, moreTasksTrailerKey+": "+strconv.Itoa(more))
	}
	return lines
}

// tasksFormat: a commit's Task trailers in a git log format, for
// taskMarkOf: their values with a comma between them, a \x1f, and its
// More-Tasks trailer's.
const tasksFormat = "%(trailers:key=" + taskTrailerKey + ",valueonly,separator=%x2C)\x1f" +
	"%(trailers:key=" + moreTasksTrailerKey + ",valueonly,separator=%x2C)"

// taskMark: which tasks a commit says it changed (its Task trailers), by
// id, and how many more it changed than it names. A commit that changed
// task files and names none is from before 2026-11-20, or a write of every
// owner's files that doesn't name them (a tag or list renamed).
type taskMark struct {
	Tasks     []string
	MoreTasks int
}

// taskMarkOf: the task mark of a commit whose Task and More-Tasks trailers
// have these values (as tasksFormat gives them).
func taskMarkOf(ids, more string) taskMark {
	var m taskMark
	for _, id := range strings.Split(ids, ",") {
		if id = strings.TrimSpace(id); taskFolderRE.MatchString(id) && !slices.Contains(m.Tasks, id) {
			m.Tasks = append(m.Tasks, id)
		}
	}
	m.MoreTasks, _ = strconv.Atoi(strings.TrimSpace(more))
	return m
}

// FromWhere: "; from https://…" after who a commit is by; "" for none.
func FromWhere(source string) string {
	if source == "" {
		return ""
	}
	return "; from " + source
}

// ChangesOf: which of the wiki's commits to list. Since a day (YYYY-MM-DD),
// Under a folder, By a user (the commit's author), Assistant: only what an
// assistant wrote; Via: only what one wrote through this connection (its
// Assistant trailer, as commitMarkOf reads it: a client's name, TokenVia,
// noClientName); Outside: only what an assistant said its text is from
// (its Source trailer); Watched: only the pages the reader watches
// (watch.go); each empty or false for all. Sharing: the browser
// is in sharing mode, which leaves out a commit that changed a page not
// for sharing.
type ChangesOf struct {
	Since, Under, By, Via       string
	Assistant, Outside, Sharing bool
	Watched                     bool
}

// takes: of says to list a commit with this author and mark (the filters
// asked of each commit as it is read: GitLogAll's keep).
func (of ChangesOf) takes(author string, m CommitMark) bool {
	return (of.By == "" || author == of.By) && (!of.Assistant || m.ByAssistant()) &&
		(of.Via == "" || m.Assistant == of.Via) && (!of.Outside || m.Source != "")
}

// WikiChanges: the wiki's latest commits, newest first, as user sees them,
// for every door that lists them (Changes in the browser, the MCP tool
// history): of a commit only the files they may see (CanSeeInHistoryAt; of the
// watched changes only the pages they watch), not a
// commit that changed none of those (but ownStateCommit), and its message without the names of
// what they don't see (HideNames), which are taken from all the commit's
// files, not only those the filter asked git for: a commit listed for a
// watched page may name a private one it moved there. In sharing mode a
// commit shows only when all it changed shows: its message names what it
// changed, so that too is asked of all the commit's files, also of those
// a filter's paths leave out. An error where git couldn't give the log
// (GitLogAll).
func (wk *Wiki) WikiChanges(user Asker, of ChangesOf, limit int) ([]LogEntry, error) {
	return wk.changesSeen(wk.pastSeer(user), of, limit)
}

// changesSeen: WikiChanges, of the reader of past.
func (wk *Wiki) changesSeen(past *pastSeer, of ChangesOf, limit int) ([]LogEntry, error) {
	user := past.user
	shown := wk.changesShown(past, of)
	see, keep := shown, changesKept(past, of, shown)
	var paths []string
	if of.Under != "" {
		paths = []string{of.Under + "/"}
	}
	if of.Watched {
		// Git is asked for the watched pages and folders alone, and of a
		// watched folder only its pages are listed (not its tasks' files).
		w := wk.WatchesOf(user.Name)
		if paths = w.pathspecs(of.Under); len(paths) == 0 || !wk.MayWatch(user) {
			return nil, nil
		}
		see = watchedSee(w, shown)
	}
	entries, err := wk.GitLogAll(of.Since, paths, limit, see, keep)
	if err != nil {
		return nil, err
	}
	splits, asks := changesSplits(past, entries, of.Watched)
	rn := wk.renamesOf(asks)
	for i := range entries {
		e := &entries[i]
		hidden := changeHiddenPaths(past, e)
		if !ownStateCommit(*e) {
			e.Msg = wk.commitSaid(user, e.Sha, e.Msg, &e.CommitMark, splits[i], hidden, rn)
		}
	}
	return entries, nil
}

// changesShown: whether changesSeen shows the reader of past the file at
// path in the commit sha, as of filters it (in sharing mode no page of a
// page that isn't shared).
func (wk *Wiki) changesShown(past *pastSeer, of ChangesOf) func(sha, path string) bool {
	return func(sha, path string) bool {
		if !past.at(path, sha) {
			return false
		}
		slug, isPage := strings.CutSuffix(path, ".md")
		if !of.Sharing || !isPage {
			return true
		}
		// One lying in private/ or groups/ now is no page of theirs: its
		// past is asked by its folder and by what it became, as SeesPast
		// asks it (pastNoshare).
		if wk.inFormerFolders(slug) {
			return !wk.pastNoshare(slug)
		}
		return !wk.IsNoshare(slug)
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
// past sees, and the commits whose renames are asked (asksRenames).
func changesSplits(past *pastSeer, entries []LogEntry, watched bool) ([]commitSplit, []string) {
	splits := make([]commitSplit, len(entries))
	var asks []string
	for i, e := range entries {
		// What the log asked already isn't asked again: a listed file is
		// one user sees, and one the log's see didn't take is one they
		// don't, but where see asks more (the watched pages).
		known := make(map[string]bool, len(e.Files)+len(e.hidden))
		for _, f := range e.Files {
			known[f] = true
		}
		if !watched {
			for _, c := range e.hidden {
				known[c.Path] = false
			}
		}
		if splits[i] = past.split(e.Sha, e.all(), known); splits[i].asksRenames() {
			asks = append(asks, e.Sha)
		}
	}
	return splits, asks
}

// changeHiddenPaths: the paths of the commit e its reader doesn't see, of
// those outside the filter's too where its message may name them.
func changeHiddenPaths(past *pastSeer, e *LogEntry) []string {
	var hidden []string
	for _, c := range e.hidden {
		hidden = append(hidden, c.Path)
	}
	// Only in a message that names a user's or a group's folder, a
	// task's file or a list does HideNames look at the files: of any
	// other the files outside aren't asked about.
	if mayNameHidden(e.Msg) {
		for _, c := range e.Outside {
			if !past.at(c.Path, e.Sha) {
				hidden = append(hidden, c.Path)
			}
		}
	}
	return hidden
}

// changesKept: whether changesSeen lists a commit (GitLogAll's keep) to
// the reader of past, of the files it sees (shown): as of filters it.
func changesKept(past *pastSeer, of ChangesOf, shown func(sha, path string) bool) func(LogEntry) bool {
	return func(e LogEntry) bool {
		// Who made it through what and its source, as commitSaid tells
		// them: none of a commit they don't see all of.
		if (of.Assistant || of.Via != "" || of.Outside) && !seesWhole(past, e.Sha, e.all()) {
			e.CommitMark = CommitMark{}
		}
		return of.takes(e.Author, e.CommitMark) &&
			!(of.Sharing && (e.Hidden > 0 || slices.ContainsFunc(e.Outside, func(c FileChange) bool { return !shown(e.Sha, c.Path) })))
	}
}

// ownStateCommit: e is Zonewiki's commit that took its own files in .zone/
// out of git (untrackState), by its subject and its files, all in .zone/,
// none of which anyone sees: Changes lists it, to everyone, in those words
// alone and with no file, no name and no mark (GitLogAll); a commit by
// hand of that subject is told the same, as it says nothing else. An
// undo refuses it (undoAsk.take: no one sees its files).
func ownStateCommit(e LogEntry) bool {
	return e.Msg == untrackMessage && len(e.Files)+len(e.Outside) == 0 && len(e.hidden) > 0 &&
		!slices.ContainsFunc(e.hidden, func(c FileChange) bool { return !strings.HasPrefix(c.Path, people.StateDirName+"/") })
}

// all: every file of e's commit, with what it did to each: those listed,
// those the log's see didn't take, and those outside its paths.
func (e LogEntry) all() []FileChange {
	out := append(slices.Clone(e.hidden), e.Outside...)
	for i, f := range e.Files {
		if i < len(e.Kinds) {
			out = append(out, FileChange{f, e.Kinds[i]})
		}
	}
	return out
}

// mayNameHidden: msg may name what a file user doesn't see holds, which
// HideNames takes out: a user's or a group's folder, or a task's file
// (namesKeptDir), or a list (listChangeHidden).
func mayNameHidden(msg string) bool {
	return namesKeptDir(msg) || strings.Contains(msg, "#")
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
func (wk *Wiki) commitSaid(user Asker, sha, msg string, m *CommitMark, split commitSplit, unlisted []string, rn *renames) string {
	if wk.Settings().Users == nil {
		return msg
	}
	if !split.told() {
		return wk.hideCommitNames(user, sha, msg, unlisted)
	}
	*m = CommitMark{}
	return wk.partSaid(sha, split.seen, rn)
}

// commitSplit: a commit's files, those its reader sees and those they
// don't (pastSeer.split); unknown: git gave none (a merge it wasn't asked of
// right, a failed call), so it is seen whole by no one.
type commitSplit struct {
	seen, hidden []FileChange
	unknown      bool
}

// split: the commit sha's files (changes) as its reader sees them in the
// history (CanSeeInHistoryAt), but where known says already. No files at
// all: unknown, as no commit a door lists changed none. A wiki without
// users: none hidden, all told as written.
func (ps *pastSeer) split(sha string, changes []FileChange, known map[string]bool) commitSplit {
	if ps.wk.Settings().Users == nil {
		return commitSplit{}
	}
	s := commitSplit{unknown: len(changes) == 0}
	for _, c := range changes {
		sees, ok := known[c.Path]
		if !ok {
			sees = ps.at(c.Path, sha)
		}
		if sees {
			s.seen = append(s.seen, c)
		} else {
			s.hidden = append(s.hidden, c)
		}
	}
	return s
}

// told: the commit is told to its reader in Zonewiki's words (commitSaid):
// they don't see a file of it, or its files aren't known.
func (s commitSplit) told() bool { return s.unknown || len(s.hidden) > 0 }

// asksRenames: partSaid asks what the commit renamed: it is told, and
// added or deleted a file its reader sees.
func (s commitSplit) asksRenames() bool {
	return s.told() && slices.ContainsFunc(s.seen, func(c FileChange) bool {
		return (c.Kind == 'A' || c.Kind == 'D') && !tasksyntax.IsTaskFile(c.Path)
	})
}

// seesWhole: the reader of past reads the commit as written, who made it
// through what and its source too (commitSaid): they see every one of its
// files (changes; none: not known, so not seen whole).
func seesWhole(past *pastSeer, sha string, changes []FileChange) bool {
	return !past.split(sha, changes, nil).told()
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
func (wk *Wiki) partSaid(sha string, seen []FileChange, rn *renames) string {
	seenPaths := make(map[string]bool, len(seen))
	for _, c := range seen {
		seenPaths[c.Path] = true
	}
	gone, added, changed, tasks := sortSeen(seen)
	var moves map[string]string // old → new, as git finds them
	if len(gone) > 0 || len(added) > 0 {
		moves = rn.of(sha)
	}
	m := sortMoves(gone, added, moves, seenPaths)
	phrases := m.said()
	phrases = append(phrases, someSaid(commitwords.PageDeleted, commitwords.SomeDeleted, m.deleted)...)
	phrases = append(phrases, someSaid(commitwords.PageCreated, commitwords.SomeCreated, m.created)...)
	phrases = append(phrases, someSaid(commitwords.PageUpdated, commitwords.SomeUpdated, changed)...)
	if tasks {
		phrases = append(phrases, commitwords.TasksChanged.Say())
	}
	if len(phrases) == 0 {
		return commitwords.NoneSeen.Say()
	}
	return strings.Join(phrases, "; ")
}

// saidIsPage: partSaid tells of the file at p as a page.
func saidIsPage(p string) bool { return strings.HasSuffix(p, ".md") && !tasksyntax.IsTaskFile(p) }

// saidName: how partSaid names the file at p: a page without its ".md", on
// one line.
func saidName(p string) string {
	if saidIsPage(p) {
		p = strings.TrimSuffix(p, ".md")
	}
	return OnOneLine(p, len(p))
}

// sortSeen: the paths of the changes seen deleted, added and otherwise
// changed, tasks' files aside (tasks: one of them changed).
func sortSeen(seen []FileChange) (gone, added, changed []string, tasks bool) {
	for _, c := range seen {
		switch {
		case tasksyntax.IsTaskFile(c.Path):
			tasks = true
		case c.Kind == 'D':
			gone = append(gone, c.Path)
		case c.Kind == 'A':
			added = append(added, c.Path)
		default:
			changed = append(changed, c.Path)
		}
	}
	return gone, added, changed, tasks
}

// partMoves: a commit's deleted and added files as partSaid tells them:
// renamed where its reader sees both ends (each phrase, movedPages of them
// pages), moved out of their sight or into it, or deleted and created.
type partMoves struct {
	renamed, deleted, created, movedOut []string
	movedPages                          int
	movedIn                             bool
}

// sortMoves: the files gone and added paired by git's renames moves (old →
// new), as the reader who sees the paths seen is told them.
func sortMoves(gone, added []string, moves map[string]string, seen map[string]bool) partMoves {
	from := map[string]string{}
	for o, n := range moves {
		from[n] = o
	}
	var m partMoves
	for _, p := range gone {
		switch n, ok := moves[p]; {
		case ok && seen[n]:
			m.renamed = append(m.renamed, commitwords.PageRenamed.Say(saidName(p), saidName(n)))
			if saidIsPage(p) {
				m.movedPages++
			}
		case saidIsPage(p) && ok: // renamed to a page they don't see
			m.movedOut = append(m.movedOut, saidName(p))
		default:
			m.deleted = append(m.deleted, p)
		}
	}
	for _, p := range added {
		switch o, ok := from[p]; {
		case ok && seen[o]:
			// told with its old name
		case saidIsPage(p) && ok: // renamed from a page they don't see
			m.movedIn = true
		default:
			m.created = append(m.created, p)
		}
	}
	return m
}

// said: the phrases of the renames and the moves out and in.
func (m partMoves) said() []string {
	var phrases []string
	switch {
	case len(m.renamed) == 1:
		phrases = append(phrases, m.renamed[0])
	case len(m.renamed) > 1:
		phrases = append(phrases, commitwords.PagesMoved.Say(movedSaid(m.movedPages, len(m.renamed)-m.movedPages)))
	}
	switch {
	case len(m.movedOut) == 1:
		phrases = append(phrases, commitwords.PageMovedOut.Say(m.movedOut[0]))
	case len(m.movedOut) > 1:
		phrases = append(phrases, commitwords.PageMovedOut.Say(commonFolder(m.movedOut)))
	}
	if m.movedIn {
		phrases = append(phrases, commitwords.PageMovedIn.Say())
	}
	return phrases
}

// someSaid: the phrase for the files at paths: one by its name, more by
// their number, "pages" or, with one not a page among them, "files".
func someSaid(one, many commitwords.Word, paths []string) []string {
	switch {
	case len(paths) == 1:
		return []string{one.Say(saidName(paths[0]))}
	case len(paths) > 1:
		what := "pages"
		if slices.ContainsFunc(paths, func(p string) bool { return !saidIsPage(p) }) {
			what = "files"
		}
		return []string{many.Say(strconv.Itoa(len(paths)), what)}
	}
	return nil
}

// renames: the files each of a list's commits renamed, old → new name,
// as git finds renames in a commit against its first parent (diff-tree
// -M, as readDeletions and wentTo read them), asked of git once for all
// the commits shas, the first time one is asked of (of).
type renames struct {
	wk   *Wiki
	shas []string
	got  map[string]map[string]string
}

// renamesOf: renames of the commits shas (those partSaid asks of:
// asksRenames).
func (wk *Wiki) renamesOf(shas []string) *renames {
	return &renames{wk: wk, shas: shas}
}

// of: what the commit sha renamed (none for one renamesOf wasn't given).
func (r *renames) of(sha string) map[string]string {
	if r.got == nil {
		r.got = map[string]map[string]string{}
		if len(r.shas) > 0 {
			out := r.wk.RunGitIn(GitTimeout, strings.Join(r.shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-M", "-r", "--name-status", "-z").Stdout
			f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
			at := ""
			for i := 0; i < len(f); i++ {
				switch p := strings.TrimSpace(f[i]); {
				case ShaRE.MatchString(p) && len(p) >= 40: // the commit
					at = p
				case strings.HasPrefix(p, "R") && i+2 < len(f) && at != "":
					if r.got[at] == nil {
						r.got[at] = map[string]string{}
					}
					r.got[at][f[i+1]] = f[i+2]
					i += 2
				default:
					i++
				}
			}
		}
	}
	return r.got[sha]
}

// commonFolder: the folder all of slugs are in, with its "/" ("" for the
// wiki's top).
func commonFolder(slugs []string) string {
	folder := slugs[0][:strings.LastIndexByte(slugs[0], '/')+1]
	for _, s := range slugs[1:] {
		for !strings.HasPrefix(s, folder) {
			folder = folder[:strings.LastIndexByte(strings.TrimSuffix(folder, "/"), '/')+1]
		}
	}
	return folder
}

// PageLog: a page's versions (GitLog) user may see (CanSeeInHistoryAt):
// those since it came into its space (a page's history doesn't cross
// spaces), each saying what commitSaid says to user (in Zonewiki's words
// where they don't see all of its commit: a move's entry "Moved in from
// another space", or out of this space at the old name); those from when
// it was in private/ or groups/, before spaces/, to who is in the place
// it became. An error where git couldn't give the log (GitLog).
func (wk *Wiki) PageLog(user Asker, path string) ([]GitEntry, error) {
	return wk.pageLogSeen(wk.pastSeer(user), path)
}

// pageLogSeen: PageLog, of the reader of past.
func (wk *Wiki) pageLogSeen(past *pastSeer, path string) ([]GitEntry, error) {
	user := past.user
	log, err := wk.GitLog(path, 0)
	if err != nil {
		return nil, err
	}
	var out []GitEntry
	for _, e := range log {
		if past.at(e.Path, e.Sha) {
			out = append(out, e)
		}
	}
	// Every commit's files, from one git, for what each says to user.
	var shas []string
	if wk.Settings().Users != nil {
		for _, e := range out {
			shas = append(shas, e.Sha)
		}
	}
	changes := wk.commitsChanges(shas)
	splits := make([]commitSplit, len(out))
	var asks []string
	for i, e := range out {
		if splits[i] = past.split(e.Sha, changes[e.Sha], map[string]bool{e.Path: true}); splits[i].asksRenames() {
			asks = append(asks, e.Sha)
		}
	}
	rn := wk.renamesOf(asks)
	for i := range out {
		e := &out[i]
		e.Msg = wk.commitSaid(user, e.Sha, e.Msg, &e.CommitMark, splits[i], nil, rn)
		if user.Name == Visitor && e.Author != people.VisitorAuthor {
			e.Author = "" // a public wiki's visitor learns no user's name
		}
	}
	return out, nil
}

// UserNames: the wiki's users by name, sorted; none without users.
func (wk *Wiki) UserNames() []string {
	var names []string
	for name := range wk.Settings().Users {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// UndoOffer: what a row of Changes offers to undo. Undo: the commit
// itself (its sha), "" when it can't be. Session: the commits of the
// assistant's run of work this one is the latest of (itself among them),
// when they can be undone together; SessionSays what that would do.
type UndoOffer struct {
	Undo        string
	Session     []string
	SessionSays string
}

// undoWindow: how far back Changes looks for whether a page was changed
// again: a commit older than the wiki's latest undoWindow is undone
// neither from there nor asked directly (undoRefusal; a page's history
// restores any version).
const undoWindow = 1000

// sessionGap: an assistant's commits no further apart are one run of work.
const sessionGap = 30 * time.Minute

// UndoOffers: for each of the commits (newest first, as user sees them)
// what Changes offers to undo, by sha. It offers what UndoChangesOp will
// most likely do, cheaply, from what the list knows (the commits' files
// and the tasks they name, ct: those user sees now); the operation checks
// again, and exactly. An undo takes a commit back whole, so each is asked
// about with all its files (wholeEntry), whatever of them the list shows: a
// list of the watched pages or of a folder offers what the list of all
// changes offers.
func (wk *Wiki) UndoOffers(user Asker, listed []LogEntry, ct ChangedTasks) map[string]UndoOffer {
	offers := map[string]UndoOffer{}
	if len(listed) == 0 || wk.ChangesNothing(user) || user.Name == Visitor {
		return offers
	}
	entries := make([]LogEntry, len(listed))
	for i, e := range listed {
		entries[i] = wk.wholeEntry(e, user)
	}
	latest := wk.LatestCommits(undoWindow)
	runs := map[string][]LogEntry{} // who and through what → their run of work being read
	finish := func(key string) {
		if run := runs[key]; len(run) > 1 && wk.undoneTogether(run, latest) && wk.putsTasksBack(user, run, ct) {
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
		if !wk.undoable(user, listed[i], latest, ct) {
			continue
		}
		if wk.undoneTogether([]LogEntry{e}, latest) && wk.putsTasksBack(user, []LogEntry{e}, ct) {
			offers[e.Sha] = UndoOffer{Undo: e.Sha}
		}
		if !e.ByAssistant() {
			continue
		}
		key := e.Author + "\x00" + e.Assistant
		if run := runs[key]; len(run) > 0 && commitTime(run[len(run)-1]).Sub(commitTime(e)) > sessionGap {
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
// the latest commits, its first line as CommitOf reads it), and the tasks it names are each one they see (or
// one deleted for good): what the list knows of a conflict before
// undoneTogether, as one they don't see now isn't as the change left it.
func (wk *Wiki) undoable(user Asker, e LogEntry, latest recentCommits, ct ChangedTasks) bool {
	if wk.undoRefusal(user, e.Sha, e.Sha, CommitWhat(e.Msg, e.CommitMark), e.all(), latest.has(e.Sha)) != nil {
		return false
	}
	for _, id := range e.Tasks {
		if ct.seen[id] == nil && !ct.gone[id] {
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
func (wk *Wiki) putsTasksBack(user Asker, run []LogEntry, ct ChangedTasks) bool {
	files := map[string][]FileChange{}
	var shas []string
	places := map[Place]bool{}
	for _, e := range run {
		for _, c := range e.all() {
			if owner, isTasks := wk.TaskFiles.FileOwner(c.Path); isTasks {
				places[wk.OwnerPlace(owner)] = true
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
	plan, err := wk.taskUndoPlan(shas, files)
	if err != nil {
		return false
	}
	lists := ct.lists
	if lists == nil {
		lists = wk.TaskLists(user)
	}
	for _, u := range plan {
		if wk.mayUndoTask(user, u, u.Left, lists) != nil {
			return false
		}
	}
	return true
}

// undoneTogether: nothing but the commits of run changed their pages since the
// oldest of them did, nor the tasks they name: a later commit that
// changed one of their task files names none of their tasks, and names
// every task it changed. A task file one of them changed without naming
// every task it changed (by hand, more than taskTrailersMost) is asked
// as a page is: no later commit changed it.
func (wk *Wiki) undoneTogether(run []LogEntry, latest recentCommits) bool {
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
		if _, isTasks := wk.TaskFiles.FileOwner(f); !isTasks || asPage[f] {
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
			m := latest.tasks[sha]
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
// disk is (CanSeePath), as an undo writes them: one in private/ or groups/
// is hidden, and one the list showed there is no page user writes
// (undoable), so such a commit is no undo's.
func (wk *Wiki) wholeEntry(e LogEntry, user Asker) LogEntry {
	if len(e.hidden)+len(e.Outside) == 0 {
		return e
	}
	e.Files, e.Hidden = slices.Clone(e.Files), 0
	for _, c := range slices.Concat(e.hidden, e.Outside) {
		if wk.CanSeePath(user, c.Path) {
			e.Files = append(e.Files, c.Path)
			e.Kinds += string(c.Kind)
		} else {
			e.Hidden++
		}
	}
	return e
}

// commitTime: when a commit was made, to the minute.
func commitTime(e LogEntry) time.Time {
	t, _ := time.Parse("2006-01-02 15:04", e.Time)
	return t
}

// undoneNames: how many of each kind UndoneSays names; the rest it counts.
const undoneNames = 3

// fewOf: names, the first undoneNames of them and how many more: an undo
// of an import takes back thousands, and the sentence goes in a redirect's
// URL (a proxy refuses a long header) and into an assistant's context.
func fewOf(names []string) string {
	if len(names) <= undoneNames {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:undoneNames], ", ") + " and " + strconv.Itoa(len(names)-undoneNames) + " more"
}

// UndoneSays: what an undo did, in a sentence.
func UndoneSays(u *undone) string {
	var parts []string
	if len(u.Back) > 0 {
		parts = append(parts, fewOf(u.Back)+" as before")
	}
	if len(u.gone) > 0 {
		parts = append(parts, fewOf(u.gone)+" deleted again")
	}
	named := func(what string, names []string, did string) {
		if len(names) > 0 {
			parts = append(parts, "the "+Plural(len(names), what)+" "+fewOf(names)+" "+did)
		}
	}
	named("file", u.filesBack, "as before")
	named("file", u.filesGone, "deleted again")
	named("task", u.tasksBack, "as before")
	named("task", u.tasksGone, "deleted again")
	named("task", u.tasksReturned, "back")
	return "Undone: " + strings.Join(parts, "; ") + "."
}

// UndoneSaid: what Changes says of the undo the commit sha made (UndoneSays
// of what it put back and took away), read again from the commit, which
// user sees all of and may undo in turn (undoAsked); "" for a commit that
// is no undo, or that isn't so. An undo goes back to Changes with its sha
// alone, so no words of a link are said there.
func (wk *Wiki) UndoneSaid(user Asker, sha string) string {
	full, what, ok := wk.CommitOf(strings.ToLower(strings.TrimSpace(sha)))
	if !ok || !commitwords.ChangeUndone.StartsLike(what) {
		return ""
	}
	a, err := wk.undoAsked(user, []string{full})
	if err != nil {
		return ""
	}
	u := &undone{}
	for _, rel := range a.files {
		took := a.how[rel][full] == 'D' // what the undo took away its changes had made
		if _, upload := a.uploads[rel]; upload && took {
			u.filesGone = append(u.filesGone, rel)
		} else if upload {
			u.filesBack = append(u.filesBack, rel)
		} else if slug := strings.TrimSuffix(rel, ".md"); took {
			u.gone = append(u.gone, slug)
		} else {
			u.Back = append(u.Back, slug)
		}
	}
	if files := a.tasks[full]; files != nil {
		changed, err := wk.tasksOfCommit(full, files)
		if err != nil {
			return ""
		}
		for _, id := range tasksyntax.SortedKeys(changed) {
			// As the undo's own plan had it: to what it put back, left
			// what it found.
			c := &tasklogic.TaskUndo{ID: id, To: changed[id].Left, Left: changed[id].To}
			switch title := c.Title().String(); {
			case c.To == nil:
				u.tasksGone = append(u.tasksGone, title)
			case c.Left == nil:
				u.tasksReturned = append(u.tasksReturned, title)
			default:
				u.tasksBack = append(u.tasksBack, title)
			}
		}
	}
	if len(u.pages())+len(u.filesBack)+len(u.filesGone)+len(u.tasksBack)+len(u.tasksGone)+len(u.tasksReturned) == 0 {
		return ""
	}
	return UndoneSays(u)
}

// ChangeItem: something a commit changed: a page (Href: what the commit
// changed on it), a task (Task: its id; Href: the task in its list), the
// tasks without a name, or another file by its path (no Href).
type ChangeItem struct{ Label, Href, Task string }

// ChangedTasks: the tasks a list of commits names (their Task trailers) as
// their reader sees them now: seen, those they see, as they are now (the
// search's records, tasksOfIDs: no task file read for them); gone, the ids
// no task has any more (deleted for good); and the lists they see, for a
// task's link. A task someone else sees is in neither: it isn't named,
// nor counted.
type ChangedTasks struct {
	seen  map[string]*Task
	gone  map[string]bool
	lists map[string]ListInfo
}

// TasksOfChanges: the tasks the commits name, as user sees them. In
// sharing mode not one in a list that is not for sharing, nor one in no
// list (with users a user's Inbox), as the list switcher leaves them out
// (ListHidden).
func (wk *Wiki) TasksOfChanges(user Asker, entries []LogEntry, sharing bool) ChangedTasks {
	ids := map[string]bool{}
	for _, e := range entries {
		for _, id := range e.Tasks {
			ids[id] = true
		}
	}
	ct := ChangedTasks{seen: map[string]*Task{}, gone: map[string]bool{}}
	if len(ids) == 0 {
		return ct
	}
	ct.seen, ct.gone = wk.tasksOfIDs(user, ids)
	ct.lists = wk.TaskLists(user)
	if sharing {
		for id, t := range ct.seen {
			l, ok := ct.lists[tasksyntax.TaskListRef(t, ct.lists)]
			if ok && l.NoShare || !ok && wk.Settings().Users != nil {
				delete(ct.seen, id)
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
func (wk *Wiki) ChangeItems(e LogEntry, ct ChangedTasks) []ChangeItem {
	var items []ChangeItem
	seen := map[string]bool{}
	add := func(item ChangeItem) {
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
		item := ChangeItem{Label: f}
		if slug, isPage := strings.CutSuffix(f, ".md"); isPage && wk.SafePath(slug) != "" {
			item = ChangeItem{Label: slug, Href: mdtext.PathURL("diff", slug) + "/" + e.Sha}
		}
		add(item)
	}
	if !tasks {
		return items
	}
	named, unnamed := 0, len(e.Tasks) == 0 || e.MoreTasks > 0
	for _, id := range e.Tasks {
		if t := ct.seen[id]; t != nil {
			add(ChangeItem{Label: taskLabel(t), Href: wk.TaskLink(t, tasksyntax.TaskListRef(t, ct.lists)), Task: t.ID})
			named++
		} else if ct.gone[id] {
			unnamed = true
		}
	}
	if named == 0 || unnamed {
		label := "Tasks"
		if named > 0 {
			label = "other tasks"
		}
		add(ChangeItem{Label: label, Href: "/tasks"})
	}
	return items
}

// taskLabel: a task as Changes names it: its title, plain and short.
func taskLabel(t *Task) string {
	if title := tasksyntax.ShortTitle(t); title != "" {
		return title
	}
	return "a task"
}
