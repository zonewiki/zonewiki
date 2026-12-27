// Package history: what Zonewiki makes of git's answers, apart from the
// wiki: the marks and trailers of a commit (CommitMark, TaskTrailers), log
// records and entries (LogEntry), the words that tell a change (UndoneSays,
// PartMoves), last change and version labels. It asks no wiki and sees for
// no reader: which files a reader sees is the wiki's, which hands this
// package the paths and keeps the hidden ones to itself
// (LogEntry.HiddenChanges). Git itself is run by package gitrepo, asked
// by the packages gitstore, spacerepo and store.
//
// This file: a commit's mark and trailers, the facts of a change and the
// words Changes and an undo say of it (the wiki's changes.go asks them).

package history

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// AssistantMark ends the first line of a commit an assistant made (mcpMark),
// for whoever reads the history with git. It says nothing to Zonewiki: a page's
// name can end in it too ("notes (MCP)"), so what an assistant wrote is told
// by its trailer (CommitMarkOf), and the mark is taken off only there.
const AssistantMark = "(MCP)"

// ViaTrailerKey names the trailer every commit an assistant writes carries
// (CommitTrailers): which connection it came through, by the name its
// client gave when it was let in (grants.go), TokenVia for an MCP token.
// The name is the client's claim, and shown as one. A trailer is a line
// after the first, which no name in a commit message reaches (A name holds
// no line break in docs/spec/security.md).
const ViaTrailerKey = "Assistant"

// AssistantWrote: message is the commit message of an assistant's write,
// its trailer (CommitTrailers) after the first line.
func AssistantWrote(message string) bool {
	return strings.Contains(message, "\n"+ViaTrailerKey+": ")
}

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
	lines := []string{ViaTrailerKey + ": " + name}
	if source = OnOneLine(source, SourceMax); source != "" {
		lines = append(lines, sourceTrailerKey+": "+source)
	}
	return "\n\n" + strings.Join(lines, "\n")
}

// AssistantSuffix: what ends the message of a commit an assistant makes:
// " (MCP)" and its trailers (CommitTrailers).
func AssistantSuffix(via, source string) commitwords.Subject {
	return commitwords.Subject(" " + AssistantMark + CommitTrailers(via, source))
}

// PartMark: what a part of a change across stores (store.LandSequence)
// keeps of the change's whole message: where an assistant wrote it,
// AssistantMark and the Assistant trailer naming its connection, so
// that the part is still told as the assistant's; "" for any other.
// Never the summary or the Source: they say what the whole change did,
// which a reader of one store's part may not see.
func PartMark(message commitwords.Subject) commitwords.Subject {
	m := CommitMarkOfMessage(string(message))
	if !m.ByAssistant() {
		return ""
	}
	return commitwords.Subject(" " + AssistantMark + "\n\n" + ViaTrailerKey + ": " + m.Assistant)
}

// WithTrailers: a commit message with these trailer lines added to the ones
// it has (Zonewiki's messages are a first line and, for an assistant's, its
// trailers: CommitTrailers), or in a paragraph of their own after it,
// where git reads no trailers in its last paragraph (TrailersOf: a first
// line alone, or free text last).
func WithTrailers(message commitwords.Subject, lines []string) commitwords.Subject {
	if len(lines) == 0 {
		return message
	}
	sep := "\n\n"
	if len(TrailersOf(string(message))) > 0 {
		sep = "\n"
	}
	return message + commitwords.Subject(sep+strings.Join(lines, "\n"))
}

// SourceMax: how long a write's source may be, in characters, and an
// assistant's summary: a longer one is cut off there, so one of that length
// may end within a word (access's HideSourceNames).
const SourceMax = 200

// OnOneLine: s on one line, without control characters, at most max characters.
func OnOneLine(s string, max int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }), " ")
	return tasksyntax.CutRunes(s, max, "")
}

// MarkFormat: a commit's Assistant, Source, Co-authored-by, Zone-Move
// and Zone-Step trailers in a git log format, for CommitMarkOf: the
// Assistant's and the Source's values each alone, on one line (should a
// commit have several, joined by a space), the co-writers' values with a
// \x1d between them (coWriterSeparator), the two sequence keys' whole
// trailers ("key: value", so that one with an empty value is seen) with
// a \x1d between them; a \x1f between the five.
const MarkFormat = "%(trailers:key=" + ViaTrailerKey + ",valueonly,separator=%x20)\x1f" +
	"%(trailers:key=" + sourceTrailerKey + ",valueonly,separator=%x20)\x1f" +
	"%(trailers:key=" + CoWriterTrailerKey + ",valueonly,separator=%x1d)\x1f" +
	"%(trailers:key=" + MoveTrailerKey + ",separator=%x1d)\x1f" +
	"%(trailers:key=" + StepTrailerKey + ",separator=%x1d)"

// The trailers of a part of a sequence landed across stores
// (store.LandSequence), naming its id: Zone-Move on a move's (of pages,
// folders, lists, spaces, tasks), which history pairs through the move's
// pairing file; Zone-Step on a tag rename's and an undo's, which pairs
// nothing.
const (
	MoveTrailerKey = "Zone-Move"
	StepTrailerKey = "Zone-Step"
)

// sequenceIDLen: the length of a sequence's id, in hex digits.
const sequenceIDLen = 16

// CoWriterTrailerKey: the trailer naming a version's co-writer, one per
// writer of its draft other than its author, as "name <address>" (the
// address AuthorEmail's): git's own key, which git shortlog
// --group=trailer:co-authored-by and the forges read.
const CoWriterTrailerKey = "Co-authored-by"

// SpaceTrailerKey: the trailer naming the space (its key) of a space's
// repository's first commit, by Zonewiki: so that no two
// repositories share a sha.
const SpaceTrailerKey = "Zone-Space"

// coWriterSeparator: what stands between the values of a commit's
// Co-authored-by trailers in MarkFormat (and CommitMarkOfMessage).
const coWriterSeparator = "\x1d"

// CommitMark: what a commit says of an assistant's part in it, from its
// trailers alone (CommitMarkOf).
type CommitMark struct {
	// Assistant: the connection an assistant wrote it through, as its
	// Assistant trailer names it (a client's name, NoClientName, TokenVia);
	// "" for a commit no assistant wrote.
	Assistant string
	// Source: where its text is from, when the assistant said; "" for a
	// commit no assistant wrote.
	Source string
	// With: its co-writers, in the order its trailers name them, each
	// once (coWritersOf); nil for none. Never encoded as JSON: a reader
	// may not be told them (a public wiki's visitor: PageLog).
	With []string `json:"-"`
	// Move, Step: the id of the sequence whose part it is, as its
	// Zone-Move or Zone-Step trailer names it (SequenceIDOf); "" for
	// none, and where SequenceUnreadable. Never encoded as JSON: what a
	// reader is told of a move comes from its pairing, read where the id
	// is found in it.
	Move string `json:"-"`
	Step string `json:"-"`
	// SequenceUnreadable: a Zone-Move or Zone-Step trailer is there but
	// names no one id (sequenceMarkOf): a part of a sequence that can't
	// be told which, never a commit with no mark (an undo refuses it).
	SequenceUnreadable bool `json:"-"`
	// Across: where a page of a move across stores whose part it is went
	// or came from, to a reader who sees both sides (pages.CommitSaid);
	// zero for anything else. Never encoded as JSON, like Move.
	Across MovedAcross `json:"-"`
}

// MovedAcross: the other side of a page's move across stores, its name
// there (Slug): the new page, from the row of the store it left (Away),
// else the old name, from the row of the one it came to.
type MovedAcross struct {
	Slug string
	Away bool
}

// CommitMarkOf: the mark of a commit whose Assistant, Source,
// Co-authored-by, Zone-Move and Zone-Step trailers have these values (as
// MarkFormat gives them).
// The one place that decides who co-wrote a commit (coWritersOf), and
// whether an assistant wrote a commit: by the trailer that each of its
// writes carries (CommitTrailers), never by its message, which a page's
// name can make read like one ("Update notes (MCP)"). A commit from before
// 2026-11-20 has no such trailer when written with an MCP token, and is no
// assistant's; one made by hand says what its author wrote, as its author
// does.
func CommitMarkOf(assistant, source, with, move, step string) CommitMark {
	m := CommitMark{With: coWritersOf(with)}
	m.Move, m.Step, m.SequenceUnreadable = sequenceMarkOf(move, step)
	if assistant = OnOneLine(assistant, ClientNameMost); assistant != "" {
		m.Assistant, m.Source = assistant, OnOneLine(source, SourceMax)
	}
	return m
}

// coWritersOf: the co-writers the values of a commit's Co-authored-by
// trailers name (with, each value ended by coWriterSeparator but the
// last): of each value "name <address>" whose address is the one
// Zonewiki writes for the name (AuthorEmail) and whose name is a line of
// its own, the name, each once; nil for none. Another address (a forge's
// user, one typed by hand) names no co-writer of the wiki's.
func coWritersOf(with string) []string {
	var names []string
	for _, value := range strings.Split(with, coWriterSeparator) {
		before, ok := strings.CutSuffix(value, ">")
		name, address, found := strings.Cut(before, " <")
		switch {
		case !ok || !found || name == "" || OnOneLine(name, len(name)) != name || address != AuthorEmail(name):
		case !slices.Contains(names, name):
			names = append(names, name)
		}
	}
	return names
}

// SequenceIDOf: the id a Zone-Move or Zone-Step trailer's values name:
// value where it is one id, 16 lowercase hex digits as LandSequence makes
// them; "" for anything else (none, two trailers, one typed otherwise).
// The one rule of what is an id, also where one names a file
// (store.MovePairingOf).
func SequenceIDOf(value string) string {
	if len(value) != sequenceIDLen || strings.Trim(value, "0123456789abcdef") != "" {
		return ""
	}
	return value
}

// sequenceMarkOf: the sequence ids a commit's Zone-Move and Zone-Step
// trailers name (move, step: each trailer "key: value", a \x1d between
// two, as MarkFormat gives them): none where neither is there; the one
// id where exactly one trailer is there and its value is an id
// (SequenceIDOf); else unreadable, no id (two trailers, both keys, a
// value that is no id, an empty one).
func sequenceMarkOf(move, step string) (moveID, stepID string, unreadable bool) {
	switch {
	case move == "" && step == "":
		return "", "", false
	case move != "" && step != "":
		return "", "", true
	}
	trailer := move + step
	_, value, _ := strings.Cut(trailer, ":")
	id := SequenceIDOf(strings.TrimSpace(value))
	switch {
	case strings.Contains(trailer, coWriterSeparator) || id == "":
		return "", "", true
	case move != "":
		return id, "", false
	}
	return "", id, false
}

// ByAssistant: an assistant wrote the commit.
func (m CommitMark) ByAssistant() bool { return m.Assistant != "" }

// WrittenBy: who wrote a version, as its readers are told, in one
// wording on every door: by, its author as the door words them with
// their assistant ("alice", "alice through Claude"; "" for Zonewiki's
// own), then its co-writers (CommitMark.With): "alice through Claude and
// bob", "alice, bob and carol"; author (the name as git has it) is left
// out of with, and a name named twice is named once; "" for no one. A
// version is one commit, so every row of it names every co-writer of it,
// also one who wrote only another of its files (a landing of drafts of
// several sets of writers: shared.KeepPendingPages makes one version per
// set).
func WrittenBy(by, author string, with []string) string {
	return by + CoWriters(by, author, with)
}

// CoWriters: what WrittenBy says after by: " and bob", ", bob and carol"
// ("bob and carol" where by is ""); for a door that shows by apart
// (Changes, whose assistant is a chip).
func CoWriters(by, author string, with []string) string {
	var names []string
	for _, n := range with {
		if n != "" && n != author && n != by && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return ""
	}
	last := names[len(names)-1]
	if by != "" {
		names = append([]string{by}, names...)
	}
	if len(names) == 1 {
		return last
	}
	all := strings.Join(names[:len(names)-1], ", ") + " and " + last
	return strings.TrimPrefix(all, by)
}

// Writers: who wrote e, as its row in a page's history says it: its
// author through their assistant, then its co-writers (WrittenBy).
func (e GitEntry) Writers() string {
	return WrittenBy(strings.TrimSpace(e.Author+e.Through()), e.Author, e.With)
}

// OthersWith: whether the version m marks has a co-writer other than
// name: no one's own alone, so not one's own doing (shared.OwnChange)
// nor one's own to undo at once.
func (m CommitMark) OthersWith(name string) bool {
	return slices.ContainsFunc(m.With, func(w string) bool { return w != name })
}

// Via: which assistant the commit names as its writer: its connection's
// name; "" for none (no assistant's, an MCP token's, a client that gave no
// name).
func (m CommitMark) Via() string {
	if m.Assistant == TokenVia || m.Assistant == NoClientName {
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
// each, by its id (TaskTrailers): which tasks Changes names for it, and
// whether a later commit changed one of them again (UndoOffers), without a
// task file read. The task store knows which tasks a write changed
// (taskfiles.Store.Touched); a commit names at most TaskTrailersMost, and
// says how many more it changed (moreTasksTrailerKey).
const (
	taskTrailerKey      = "Task"
	moreTasksTrailerKey = "More-Tasks"
	TaskTrailersMost    = 20
)

// TaskTrailers: the trailer lines naming the tasks ids a commit changed:
// "Task: <id>" for each of the first TaskTrailersMost whose id is one plain
// word (place.TaskFolderRE: what Zonewiki makes, an import keeps; nothing that could
// start a line of its own), "More-Tasks: N" for the rest.
func TaskTrailers(ids []string) []string {
	var lines []string
	more := 0
	for _, id := range ids {
		if len(lines) < TaskTrailersMost && place.TaskFolderRE.MatchString(id) {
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

// TasksFormat: a commit's Task trailers in a git log format, for
// TaskMarkOf: their values with a comma between them, a \x1f, and its
// More-Tasks trailer's.
const TasksFormat = "%(trailers:key=" + taskTrailerKey + ",valueonly,separator=%x2C)\x1f" +
	"%(trailers:key=" + moreTasksTrailerKey + ",valueonly,separator=%x2C)"

// TaskMark: which tasks a commit says it changed (its Task trailers), by
// id, and how many more it changed than it names. A commit that changed
// task files and names none is from before 2026-11-20, or a write of every
// owner's files that doesn't name them (a list renamed); a tag's rename
// names each task it changed.
type TaskMark struct {
	Tasks     []string
	MoreTasks int
}

// TaskMarkOf: the task mark of a commit whose Task and More-Tasks trailers
// have these values (as TasksFormat gives them).
func TaskMarkOf(ids, more string) TaskMark {
	var m TaskMark
	for _, id := range strings.Split(ids, ",") {
		if id = strings.TrimSpace(id); place.TaskFolderRE.MatchString(id) && !slices.Contains(m.Tasks, id) {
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
// Under a folder, By a user (the commit's author or a co-writer of it), Assistant: only what an
// assistant wrote; Via: only what one wrote through this connection (its
// Assistant trailer, as CommitMarkOf reads it: a client's name, TokenVia,
// NoClientName); Outside: only what an assistant said its text is from
// (its Source trailer); Watched: only the pages the reader watches
// (watchfile.go); each empty or false for all. Sharing: the browser
// is in sharing mode, which leaves out a commit that changed a page not
// for sharing.
type ChangesOf struct {
	Since, Under, By, Via       string
	Assistant, Outside, Sharing bool
	Watched                     bool
}

// Takes: of says to list a commit with this author and mark (the filters
// asked of each commit as it is read: the wiki's changesLog's keep); By
// takes a version its user wrote or co-wrote (CommitMark.With), as its
// row names them; but asked with Assistant or Via, the author alone,
// whom the assistant acted for (WrittenBy).
func (of ChangesOf) Takes(author string, m CommitMark) bool {
	coWrote := !of.Assistant && of.Via == "" && slices.Contains(m.With, of.By)
	return (of.By == "" || author == of.By || coWrote) && (!of.Assistant || m.ByAssistant()) &&
		(of.Via == "" || m.Assistant == of.Via) && (!of.Outside || m.Source != "")
}

// CommitSplit: a commit's files, those its reader sees and those they
// don't (PastSeer.split); unknown: git gave none (a merge it wasn't asked of
// right, a failed call), so it is seen whole by no one. AsWritten: made by
// hand, in a store its reader reads whole (pages.AsWritten): they read its
// message and source untouched, whatever file of it no one is shown.
type CommitSplit struct {
	Seen, Hidden []FileChange
	Unknown      bool
	AsWritten    bool
}

// Told: the commit is told to its reader in Zonewiki's words (CommitSaid):
// they don't see a file of it and it isn't theirs as written, or its files
// aren't known.
func (s CommitSplit) Told() bool { return s.Unknown || len(s.Hidden) > 0 && !s.AsWritten }

// AsksRenames: partSaid asks what the commit renamed: it is told, and
// added or deleted a file its reader sees.
func (s CommitSplit) AsksRenames() bool {
	return s.Told() && slices.ContainsFunc(s.Seen, func(c FileChange) bool {
		return (c.Kind == 'A' || c.Kind == 'D') && !tasksyntax.IsTaskFile(c.Path)
	})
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

// SortSeen: the paths of the changes seen deleted, added and otherwise
// changed, tasks' files aside (tasks: one of them changed).
func SortSeen(seen []FileChange) (gone, added, changed []string, tasks bool) {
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

// PartMoves: a commit's deleted and added files as partSaid tells them:
// renamed where its reader sees both ends (each phrase, movedPages of them
// pages), moved out of their sight or into it, or deleted and created.
type PartMoves struct {
	renamed, Deleted, Created, movedOut []string
	movedPages                          int
	movedIn                             bool
}

// SortMoves: the files gone and added paired by git's renames moves (old →
// new), as the reader who sees the paths seen is told them.
func SortMoves(gone, added []string, moves map[string]string, seen map[string]bool) PartMoves {
	from := map[string]string{}
	for o, n := range moves {
		from[n] = o
	}
	var m PartMoves
	for _, p := range gone {
		switch n, ok := moves[p]; {
		case ok && seen[n]:
			m.renamed = append(m.renamed, commitwords.PageRenamed.Words(saidName(p), saidName(n)))
			if saidIsPage(p) {
				m.movedPages++
			}
		case saidIsPage(p) && ok: // renamed to a page they don't see
			m.movedOut = append(m.movedOut, saidName(p))
		default:
			m.Deleted = append(m.Deleted, p)
		}
	}
	for _, p := range added {
		switch o, ok := from[p]; {
		case ok && seen[o]:
			// told with its old name
		case saidIsPage(p) && ok: // renamed from a page they don't see
			m.movedIn = true
		default:
			m.Created = append(m.Created, p)
		}
	}
	return m
}

// Said: the phrases of the renames and the moves out and in.
func (m PartMoves) Said() []string {
	var phrases []string
	switch {
	case len(m.renamed) == 1:
		phrases = append(phrases, m.renamed[0])
	case len(m.renamed) > 1:
		phrases = append(phrases, commitwords.PagesMoved.Words(MovedSaid(m.movedPages, len(m.renamed)-m.movedPages)))
	}
	switch {
	case len(m.movedOut) == 1:
		phrases = append(phrases, commitwords.PageMovedOut.Words(m.movedOut[0]))
	case len(m.movedOut) > 1:
		phrases = append(phrases, commitwords.PageMovedOut.Words(commonFolder(m.movedOut)))
	}
	if m.movedIn {
		phrases = append(phrases, commitwords.PageMovedIn.Words())
	}
	return phrases
}

// SomeSaid: the phrase for the files at paths: one by its name, more by
// their number, "pages" or, with one not a page among them, "files".
func SomeSaid(one, many commitwords.Word, paths []string) []string {
	switch {
	case len(paths) == 1:
		return []string{one.Words(saidName(paths[0]))}
	case len(paths) > 1:
		what := "pages"
		if slices.ContainsFunc(paths, func(p string) bool { return !saidIsPage(p) }) {
			what = "files"
		}
		return []string{many.Words(strconv.Itoa(len(paths)), what)}
	}
	return nil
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

// UndoOffer: what a row of Changes offers to undo. Undo: the commit
// itself (its version, printed whole: no page names its store), zero when
// it can't be. Session: the commits of the
// assistant's run of work this one is the latest of (itself among them),
// when they can be undone together; SessionSays what that would do.
type UndoOffer struct {
	Undo        storage.VersionAt
	Session     []storage.VersionAt
	SessionSays string
}

// UndoWindow: how far back Changes looks for whether a page was changed
// again: a commit older than the wiki's latest UndoWindow is undone
// neither from there nor asked directly (UndoRefusal; a page's history
// restores any version).
const UndoWindow = 1000

// SessionGap: an assistant's commits no further apart are one run of work.
const SessionGap = 30 * time.Minute

// CommitTime: when a commit was made, to the minute.
func CommitTime(e LogEntry) time.Time {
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

// SettingsCount: n settings that name a tag, in words that name none.
func SettingsCount(n int) string {
	return strconv.Itoa(n) + " " + Plural(n, "filter tab") + " or " + Plural(n, "setting") + " for new tasks"
}

// UndoneSays: what an undo did, in a sentence.
func UndoneSays(u *Undone) string {
	var parts []string
	if len(u.Back) > 0 {
		parts = append(parts, fewOf(u.Back)+" as before")
	}
	if len(u.Gone) > 0 {
		parts = append(parts, fewOf(u.Gone)+" deleted again")
	}
	named := func(what string, names []string, did string) {
		if len(names) > 0 {
			parts = append(parts, "the "+Plural(len(names), what)+" "+fewOf(names)+" "+did)
		}
	}
	named("file", u.FilesBack, "as before")
	named("file", u.FilesGone, "deleted again")
	named("task", u.TasksBack, "as before")
	named("task", u.TasksGone, "deleted again")
	named("task", u.TasksReturned, "back")
	if u.Settings > 0 {
		parts = append(parts, SettingsCount(u.Settings)+" as before")
	}
	said := "Undone: " + strings.Join(parts, "; ") + "."
	if u.Rest == UndoRestLeft && len(u.Left) > 0 {
		return said + " Not undone, as a file in another space changed meanwhile: " + fewOf(u.Left) + "."
	}
	said = strings.TrimSpace(said + " " + UndoRestSays(u.Rest))
	if u.Rest == UndoRestUnsure && len(u.Left) > 0 {
		said += " Not undone: " + fewOf(u.Left) + "."
	}
	return said
}

// UndoRestSays: what became of an undo's parts not made, in a sentence that
// names nothing; "" for none.
func UndoRestSays(rest UndoRest) string {
	switch rest {
	case UndoRestLeft:
		return "A change in another space was left as it was, as a file there changed meanwhile."
	case UndoRestUnsure:
		return "What it wrote in another space isn't committed and may not be safely on the disk: check it there."
	case UndoRestUnfinished:
		return "Its part in another space isn't finished yet: Zonewiki finishes it at its next start."
	}
	return ""
}

// UndoRest: what became of an undo's parts in other stores that weren't
// made (Undone's Rest): left as a file there changed meanwhile, or as what
// it wrote there isn't known to be there for good, or still
// to be finished at the next start (pending, or written and not
// committed); "" where every part was made. Its value is what Changes'
// address carries (undo_rest), so the web says it in fixed words.
type UndoRest string

// UndoRestLeft: a part was left as a file there changed meanwhile; the
// start won't finish it, so its changes are still to be undone.
const UndoRestLeft UndoRest = "left"

// UndoRestUnsure: a part was written, but isn't known to be there for good
// (storage.ErrUnsure), nor committed: the start won't finish it, and what
// was to be taken away after it is left.
const UndoRestUnsure UndoRest = "unsure"

// UndoRestUnfinished: a part is pending, or written and not committed;
// the next start finishes it.
const UndoRestUnfinished UndoRest = "unfinished"

// UndoRestNamed: rest as an address names it (undo_rest); "" for
// anything but a known one.
func UndoRestNamed(rest string) UndoRest {
	if r := UndoRest(rest); r == UndoRestLeft || r == UndoRestUnsure || r == UndoRestUnfinished {
		return r
	}
	return ""
}

// ChangeItem: something a commit changed: a page (Href: what the commit
// changed on it), a task (Task: its id; Href: the task in its list), the
// tasks without a name, or another file by its path (no Href).
type ChangeItem struct{ Label, Href, Task string }

// ChangedTasks: the tasks a list of commits names (their Task trailers) as
// their reader sees them now: seen, those they see, as they are now (the
// search's records, TasksOfIDs: no task file read for them); gone, the ids
// no task has any more (deleted for good); and the lists they see, for a
// task's link. A task someone else sees is in neither: it isn't named,
// nor counted.
type ChangedTasks struct {
	Seen  map[string]*taskmodel.Task
	Gone  map[string]bool
	Lists map[string]tasksyntax.ListInfo
}

// TaskLabel: a task as Changes names it: its title, plain and short.
func TaskLabel(t *taskmodel.Task) string {
	if title := tasksyntax.ShortTitle(t); title != "" {
		return title
	}
	return "a task"
}

// ClientName: the name a client gave, as Zonewiki shows it: one line, short.
// None, or what an MCP token's commits name (TokenVia), is NoClientName:
// a client can't make its changes read as a token's.
func ClientName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}), " ")
	if utf8.RuneCountInString(name) > ClientNameMost {
		name = string([]rune(name)[:ClientNameMost])
	}
	if name == "" || strings.EqualFold(name, TokenVia) {
		return NoClientName
	}
	return name
}

// ClientNameMost: how long a client's name may be, in characters.
const ClientNameMost = 80

// NoClientName: what a client that gave no name is called.
const NoClientName = "An MCP client"

// Undone: what an undo did: the pages put back as they were (their text
// before the changes, a deleted page brought back) and those taken away
// (made by the changes), by slug; the uploads likewise, by their paths in
// the wiki; and the tasks put back as they were, taken away and brought
// back, each by its title in quotes (tasklogic.TaskUndo.Title); and how
// many filter tabs and settings for new tasks have a tag's name back. Sha: the undo's
// commit (Land's sha) in its store, zero where none was made; of an undo
// in several stores, its first part's. Rest: where its parts in other
// stores weren't all made, what becomes of them (UndoRest); Left: the
// pages, uploads and tasks of the parts left, which the lists before
// leave out, by name ("the task" and its title for a task). Written: the
// files it wrote that its user sees, from the wiki's folder; none where a
// commit is read back as an undo (Changes).
type Undone struct {
	Sha                                 storage.VersionAt
	Written                             []string
	Rest                                UndoRest
	Left                                []string
	Back, Gone                          []string
	FilesBack, FilesGone                []string
	TasksBack, TasksGone, TasksReturned []string
	Settings                            int
}

// Pages: the pages the undo put back and took away, by slug.
func (u *Undone) Pages() []string { return append(slices.Clone(u.Back), u.Gone...) }
