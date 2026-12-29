// Task records (docs/spec/search.md): every task as a record, the task
// without what is long, with its file, its last activity and its search
// text's sum, kept task file by task file until the file changes, and an
// archive's saved beside the index (TaskRecords). The tasks' readers
// (taskRecords, FindTasks) and search's task docs (TaskSearchDocs) are made
// of them.

package tasks

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unique"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/semantic"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// TaskRecord: a task as content keeps it, for the tasks' readers
// (taskRecords) and search's task docs (TaskSearchDocs): its record (task:
// the task without what is long, its description, comments and history;
// taskRecord), the task file it is in (Path), its last activity (Edited),
// and the SHA1 of its searchable text (Sum: semantic.SHA1Hex of
// TaskSearchText, what the semantic index knows its vector by). The whole
// task is read from its file, through the task store it came from (from),
// when it is asked for (WholeTask). So a wiki's
// closed tasks of years are a few hundred bytes each in memory. Only to
// read: the records are kept and shared (TaskRecords).
// Open to search, whose index reads it.
//
//zone:door search
type TaskRecord struct {
	Edited, Sum string
	task        *access.Task
	path        string
	from        *taskfiles.Store
}

// Task: the record's task, a copy (what it points to, as its tags and
// followers, is the record's own, only to read). path and task are closed,
// since FullTask reads the task of that id and owner from that file asking no
// one: outside this package nothing can set them, so a record stays at the
// task its reader was asked about (CanSeeTask), unless a whole other record is
// put in its place.
func (r *TaskRecord) Task() access.Task { return *r.task }

// Path: the task file the record is in: only this file, which knows the
// files the store names, sets it.
func (r *TaskRecord) Path() string { return r.path }

// newTaskRecord: the record of the task t (only read here), which is in the
// task file at path and owner's.
func (tk *Tasks) newTaskRecord(t *access.Task, path string, owner access.Owner) *TaskRecord {
	return &TaskRecord{task: taskRecord(t, owner), path: path, Edited: SharedText(LastActivity(t)), Sum: semantic.SHA1Hex(TaskSearchText(t)), from: tk.TaskFiles}
}

// FullTask: the record's whole task, read from its file (a copy); nil when
// the file no longer holds it (the next TaskRecords makes it anew).
func (r *TaskRecord) FullTask() *access.Task {
	return r.from.TaskIn(r.path, r.task.ID, r.task.Owner)
}

// WholeTask: FullTask, or Task when its file no longer holds it.
func (r *TaskRecord) WholeTask() *access.Task {
	if t := r.FullTask(); t != nil {
		return t
	}
	t := r.Task()
	return &t
}

// SharedText: text as the one string every task with that text shares (a list's
// name, a user's, a tag, a day): a record's short words are few and said
// again and again, in tens of thousands of records. Of any type of text.
// Open to search, whose docs hold such words too.
//
//zone:door search
func SharedText[T ~string](text T) T {
	var none T
	if text == none {
		return none
	}
	return unique.Make(text).Value()
}

// taskRecord: a task as a search doc keeps it: all of it but what is long
// (its description, comments, history, and keys Zonewiki doesn't know), owner's.
// t is only read (it may be the store's own: Store.Look).
func taskRecord(t *access.Task, owner access.Owner) *access.Task {
	r := *t
	r.Owner = owner
	r.Description, r.History, r.Comments, r.Extra = "", nil, nil, nil
	r.List, r.Assignee, r.CreatedBy, r.Importance = SharedText(t.List), SharedText(t.Assignee), SharedText(t.CreatedBy), SharedText(t.Importance)
	r.StartDate, r.DueDate, r.LastDone = SharedText(t.StartDate), SharedText(t.DueDate), SharedText(t.LastDone)
	r.Followers = slices.Clone(t.Followers)
	r.Tags = nil
	for _, tag := range t.Tags {
		r.Tags = append(r.Tags, SharedText(tag))
	}
	return &r
}

// TaskSearchText: a task's searchable text: its title, description and
// comments, its tags as "#tag" words (so a page's tag pill, /search?q=<tag>,
// finds the tasks with that tag too, and the excerpt can show the match),
// and its list's name (no tag: tag: doesn't match it), so a search for
// "shop" finds what is on the shop list.
// Open to search, whose index holds it.
//
//zone:door search
func TaskSearchText(t *access.Task) string {
	var comments, tags []string
	for _, c := range t.Comments {
		comments = append(comments, c.Text)
	}
	for _, tag := range t.Tags {
		tags = append(tags, "#"+tag)
	}
	return textsearch.StripLinkTargets(strings.TrimSpace(t.Title + " " + t.Description + " " +
		strings.Join(comments, " ") + " " + strings.Join(tags, " ") + " " + t.List))
}

// UnlistedTaskFiles: the error of Files (a folder that can't be listed)
// logged, and the retry (ErrCorrupt) said for it: what goes over every
// task file stops.
func UnlistedTaskFiles(err error) error {
	oplog.Logf("task files: %v", err)
	return taskfiles.ErrCorrupt
}

// taskWalk: every owner's task files as one walk found them, the owners
// asked, those a folder of whose couldn't be listed, and the key of that
// state.
type taskWalk struct {
	owners   []access.Owner
	files    []taskfiles.File
	unlisted map[access.Owner]error
	key      string
}

// walkTasks: the walk (taskWalk). Its key: the files' paths and stamps
// (File.At), archives included, the owners with an unlisted folder by name,
// and the spaces' files as read (spaceBook.key: which tasks every reader
// of a page sees goes by the lists, TasksEveryReaderSees). While a folder
// stays unlisted its tasks are left out alike, so the key stays too, and
// changes as the folder is listed again.
func (tk *Tasks) walkTasks() taskWalk {
	owners := tk.TaskFiles.EveryOwner()
	w := taskWalk{owners: owners}
	w.files, w.unlisted = tk.TaskFiles.FilesApart(owners)
	var b strings.Builder
	for _, f := range w.files {
		at := f.At
		if f.Link { // a word that never repeats, which would have the pages that name tasks made anew at each search
			at = "link"
		}
		fmt.Fprintf(&b, "%s\x00%s\x00", f.Path, at)
	}
	// Zonewiki's own writes by their count too: two within one tick of the file
	// system's clock are two.
	var every []taskfiles.Place
	for _, o := range owners {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
		if w.unlisted[o] != nil {
			fmt.Fprintf(&b, "unlisted\x00%s\x00", o)
		}
	}
	spaces := ""
	if s := tk.Settings(); s != nil {
		spaces = s.Spaces().Key()
	}
	w.key = b.String() + tk.TaskFiles.Word(taskfiles.Everyone, every) + "\x00" + spaces
	return w
}

// TasksMtimes: the state of every task file as a cache key (walkTasks),
// with the files that couldn't be read, and the owners a folder of whose
// couldn't be listed (TaskRecords), both of one walk.
func (tk *Tasks) TasksMtimes() (key string, unread []access.Owner) {
	read := tk.readTasks()
	return read.key, read.unlisted
}

// taskDocFile: the records of one task file, as it was when they were made
// (stamp: its File.At), and whose it is.
type taskDocFile struct {
	stamp string
	owner access.Owner
	docs  []*TaskRecord
}

// TaskRecords: every task's record, every owner's (a reader keeps those its
// user sees: CanSeeTask). Kept file by file, as of TasksMtimes: when a task
// file changes, that file's records are made anew (from what the store has
// parsed, without a copy of the tasks: Store.Look), and every other
// file's stay, unread. An archive's records are also kept in Zonewiki's
// folder (archiveDocs), so a start doesn't read the wiki's closed tasks of
// years to know them. A task that didn't change keeps its record, the same
// pointer, so search can tell what did (TaskSearchDocs). The open ones
// first, in the order they were made (as the store reads them), then this
// month's closed ones, then the archives'; one task in two of its owner's
// files (a write that stopped between them) is one record, two owners' tasks
// of one id are two (oneRecordEach), and an old copy an open move
// took to another file none (Look; made anew where the open moves
// change: MovesWord). A folder that can't be listed is left out, logged once
// per cause, and its owner is among unread: who sees their place
// (SeesTasksAt) is not to be told there is none. One file of a listed
// folder that can't be read (no tasks in it, a link or a folder in its
// place) is left out and logged by its path, and stops nobody. whole:
// neither was the case, nor was a file made since the walk; else a task
// that is missing isn't gone. What was
// made of their files is kept for when they can be read again. Only to read. Under its own
// lock (TaskRecs.Mu), taken under search's TaskDocs.Mu, TaskFiles' lock and
// seenWrite; it reads the files without the store's lock.
func (tk *Tasks) TaskRecords() (all []*TaskRecord, unread []access.Owner, whole bool) {
	read := tk.readTasks()
	return read.all, read.unlisted, len(read.unlisted)+len(read.broken)+len(read.kept) == 0
}

// tasksRead: what one look at every task file gave (readTasks): the key of
// that state and every record; the owners a folder of whose couldn't be
// listed, and those of a file that couldn't be read. kept: the records made
// of what can't be read now, as it was when it last could be, or of a file
// made since the walk, which only tell that such a task is there; known:
// they are of all of it (not after
// a start that found it so).
type tasksRead struct {
	key              string
	all, kept        []*TaskRecord
	twice            map[string][]*access.Task
	unlisted, broken []access.Owner
	known            bool
}

// readTasks: every task file looked at, and what it gave (tasksRead). While
// a file can't be read it is tried again each time, as its stamp doesn't
// say when it can be.
func (tk *Tasks) readTasks() tasksRead {
	walk, moves := tk.walkTasks(), tk.TaskFiles.MovesWord()
	recs := &tk.TaskRecs
	recs.Mu.Lock()
	defer recs.Mu.Unlock()
	if recs.Done && recs.read.key == walk.key && recs.moves == moves {
		return recs.read
	}
	if recs.moves != moves { // which old copies are no one's changed: each file's records anew
		for path, kept := range recs.Files {
			recs.Files[path] = &taskDocFile{owner: kept.owner, docs: kept.docs} // of no stamp: only kept
		}
		recs.moves = moves
	}
	files, broken := map[string]*taskDocFile{}, map[string]access.Owner{}
	var open, closed, archived []*TaskRecord
	for _, f := range walk.files {
		made, ok := tk.taskFileRecords(f)
		if !ok {
			broken[f.Path] = f.Owner
		}
		if made == nil {
			continue
		}
		files[f.Path] = made
		switch name := filepath.Base(f.Path); {
		case name == "tasks.json":
			open = append(open, made.docs...)
		case name == "closed.json":
			closed = append(closed, made.docs...)
		default:
			archived = append(archived, made.docs...)
		}
	}
	read := tasksRead{key: walk.key, all: oneRecordEach(open, closed, archived, moves == taskfiles.MovesUntold)}
	read.kept = tk.keepUnread(walk, files, broken)
	read.known = tk.knownUnread(walk, files, broken)
	read.twice = idsTwice(slices.Concat(open, closed, archived, read.kept))
	for _, path := range slices.Sorted(maps.Keys(broken)) {
		read.key += "\x00unread\x00" + path
	}
	read.unlisted, read.broken = tk.unreadOwners(walk, broken)
	recs.read, recs.Files, recs.Done = read, files, len(broken) == 0
	return read
}

// keepUnread: puts what was made of the files that can't be read now with
// files, and answers those records: of a broken file, one of an owner a
// folder of whose isn't listed, and one the walk didn't meet though it is
// there, made since (another look met it); where that can't be told (a
// folder at its path), it is broken too. Under TaskRecs.Mu.
func (tk *Tasks) keepUnread(walk taskWalk, files map[string]*taskDocFile, broken map[string]access.Owner) (kept []*TaskRecord) {
	for path, was := range tk.TaskRecs.Files {
		if files[path] != nil || !slices.Contains(walk.owners, was.owner) {
			continue
		}
		if _, is := broken[path]; !is && walk.unlisted[was.owner] == nil {
			there, err := tk.TaskFiles.Exists(path)
			if err != nil {
				broken[path] = was.owner
			} else if !there {
				continue
			}
		}
		files[path] = was
		kept = append(kept, was.docs...)
	}
	return kept
}

// knownUnread: what can't be read now was all read before, and is kept
// (keepUnread): each owner's files as last listed, and each broken one.
// Under TaskRecs.Mu.
func (tk *Tasks) knownUnread(walk taskWalk, files map[string]*taskDocFile, broken map[string]access.Owner) bool {
	recs := &tk.TaskRecs
	whole := map[access.Owner]bool{}
	for _, o := range walk.owners {
		whole[o] = walk.unlisted[o] == nil || recs.Files != nil && recs.whole[o]
	}
	for path, o := range broken {
		whole[o] = whole[o] && files[path] != nil
	}
	recs.whole = whole
	return !slices.ContainsFunc(walk.owners, func(o access.Owner) bool { return !whole[o] })
}

// unreadOwners: the owners a folder of whose isn't listed, and those of a
// broken file, in the task store's order; why is logged, once per cause
// (TaskRecs.said, under its Mu), a broken file's by its path.
func (tk *Tasks) unreadOwners(walk taskWalk, broken map[string]access.Owner) (unlisted, partly []access.Owner) {
	recs := &tk.TaskRecs
	for _, o := range walk.owners {
		if err := walk.unlisted[o]; err != nil {
			unlisted = append(unlisted, o)
			recs.said.Failed(o.String(), "", "task files, left out of search and task chips: "+err.Error())
		} else {
			recs.said.Answered(o.String(), "")
		}
	}
	for path := range recs.broken {
		if _, still := broken[path]; !still {
			recs.said.Answered(path, "")
		}
	}
	for _, path := range slices.Sorted(maps.Keys(broken)) {
		recs.said.Failed(path, "", "task file, left out of search and task chips: "+path+" can't be read as tasks")
		if o := broken[path]; !slices.Contains(partly, o) {
			partly = append(partly, o)
		}
	}
	recs.broken = broken
	return unlisted, partly
}

// taskFileRecords: the records of the task file f: those kept while the
// file is as it was (its stamp), else made anew, from what was saved for
// an archive or from the file, each the record kept of its task where
// that is the same. Nil when the file is gone (the walk met none); not ok
// where it is there and can't be opened or read as tasks.
func (tk *Tasks) taskFileRecords(f taskfiles.File) (docs *taskDocFile, ok bool) {
	stamp := f.At
	if stamp == "" {
		tk.forgetArchiveDocs(f.Path)
		return nil, true
	}
	previous := map[string]*TaskRecord{}
	if was := tk.TaskRecs.Files[f.Path]; was != nil && was.stamp == stamp {
		return was, true
	} else if was != nil {
		for _, r := range was.docs {
			previous[r.task.ID] = r
		}
	}
	kept := &taskDocFile{stamp: stamp, owner: f.Owner}
	archive := taskfiles.IsArchive(f.Path)
	if docs, ok := tk.archiveDocs(f.Path, f.Owner, stamp); archive && ok {
		kept.docs = docs
	} else {
		if !tk.TaskFiles.Look(f.Path, f.Owner, func(t *access.Task) { kept.docs = append(kept.docs, tk.newTaskRecord(t, f.Path, f.Owner)) }) {
			return nil, false
		}
		if archive {
			tk.SaveArchiveDocs(f.Path, stamp, kept.docs)
		}
	}
	for i, r := range kept.docs {
		if old := previous[r.task.ID]; old != nil && old.Edited == r.Edited && old.Sum == r.Sum && reflect.DeepEqual(old.task, r.task) {
			kept.docs[i] = old
		}
	}
	return kept, true
}

// oneRecordEach: the records, each kind's given owner by owner as the walk
// met them, in the order an update by an id looks for its task
// (ReadTasksForWriteLocked), so that who sees two of one id reads the one
// they would change: the open ones owner by owner, then when made; then the
// closed; then the archived, the newest month first. A task's first record
// only, of each owner's of an id: who may see which is asked later, and one
// hidden from its reader hides no other. While the open moves can't be told
// (untold) an id's first of all owners', as the store reads each id once then
// (onceEach): the other may be a moved task's old copy.
func oneRecordEach(open, closed, archived []*TaskRecord, untold bool) []*TaskRecord {
	at := map[access.Owner]int{} // each owner's place in the walk
	for _, r := range open {
		if _, ok := at[r.task.Owner]; !ok {
			at[r.task.Owner] = len(at)
		}
	}
	slices.SortStableFunc(open, func(a, b *TaskRecord) int {
		return cmp.Or(cmp.Compare(at[a.task.Owner], at[b.task.Owner]), cmp.Compare(a.task.CreatedAt, b.task.CreatedAt))
	})
	slices.SortStableFunc(archived, func(a, b *TaskRecord) int { return cmp.Compare(filepath.Base(b.path), filepath.Base(a.path)) })
	type ownID struct {
		owner access.Owner
		id    string
	}
	seen := map[ownID]bool{}
	all := []*TaskRecord{}
	for _, r := range slices.Concat(open, closed, archived) {
		key := ownID{r.task.Owner, r.task.ID}
		if untold {
			key.owner = access.Owner{}
		}
		if !seen[key] {
			seen[key] = true
			all = append(all, r)
		}
	}
	return all
}

// An archive's records in Zonewiki's folder (.zone/index/tasks/<hash>.gob):
// its tasks' records with their last activity and sums, as they were made from the file
// with that stamp. An archive rarely changes and a wiki has years of them:
// with these a start, and a change elsewhere, don't read them. Whose the
// tasks are is never taken from here: it is the folder the archive is in.
// Written by encoding/gob: small, and read without the work a file of
// JSON as large as the archives would be. Docs is the gob of the
// []savedTaskDoc, Sum its CRC-32: the file is written without a sync, and
// a crash can leave it of its full length with zeros where its text was,
// which gob may read without an error.
type savedTaskDocs struct {
	Version, Path, Stamp string
	Sum                  uint32
	Docs                 []byte
}

type savedTaskDoc struct {
	Task        access.Task
	Edited, Sum string
}

// savedTaskDocsVersion: this file's format, and how a record's sum is made
// (newTaskRecord): raised when either changes, so what was saved before is
// read again from the archive. (5: a task's owner as Owner's GobEncode
// writes it, since Owner is a struct; 4: the records without their
// search docs' keys; was "1/3", the keys' version and the format.)
const savedTaskDocsVersion = "5"

// ArchiveDocsPath: the file the docs of the task archive at path are saved
// in, .zone/index/tasks/<hash of its path>.gob; "" for a path outside the
// wiki, or a wiki without a folder.
func (tk *Tasks) ArchiveDocsPath(path string) string {
	rel, ok := tk.WikiRel(path)
	if !ok || tk.Cfg.Data == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rel))
	return tk.StatePath("index", "tasks", hex.EncodeToString(sum[:12])+".gob")
}

// archiveDocs: the records saved for the archive at path, owner's, when they
// were made from the file as it is now (stamp).
func (tk *Tasks) archiveDocs(path string, owner access.Owner, stamp string) ([]*TaskRecord, bool) {
	file := tk.ArchiveDocsPath(path)
	if file == "" {
		return nil, false
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var saved savedTaskDocs
	var list []savedTaskDoc
	rel, _ := tk.WikiRel(path)
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&saved) != nil || saved.Version != savedTaskDocsVersion || saved.Path != rel || saved.Stamp != stamp ||
		crc32.ChecksumIEEE(saved.Docs) != saved.Sum || gob.NewDecoder(bytes.NewReader(saved.Docs)).Decode(&list) != nil {
		return nil, false
	}
	docs := make([]*TaskRecord, len(list))
	for i := range list {
		d := &list[i]
		if d.Task.ID == "" {
			return nil, false
		}
		docs[i] = &TaskRecord{task: taskRecord(&d.Task, owner), path: path, Edited: SharedText(d.Edited), Sum: d.Sum, from: tk.TaskFiles}
	}
	return docs, true
}

// SaveArchiveDocs keeps the records made from the archive at path (stamp: the
// file they were made from). A failure is nothing: the next start reads the
// archive.
func (tk *Tasks) SaveArchiveDocs(path, stamp string, docs []*TaskRecord) {
	file := tk.ArchiveDocsPath(path)
	if file == "" || !tk.WriteIndexFiles {
		return
	}
	list := make([]savedTaskDoc, len(docs))
	for i, d := range docs {
		rec := *d.task
		rec.Owner = taskmodel.SharedOwner() // not kept: the folder says whose
		list[i] = savedTaskDoc{Task: rec, Edited: d.Edited, Sum: d.Sum}
	}
	var enc, b bytes.Buffer
	if gob.NewEncoder(&enc).Encode(list) != nil {
		return
	}
	saved := savedTaskDocs{Version: savedTaskDocsVersion, Stamp: stamp, Sum: crc32.ChecksumIEEE(enc.Bytes()), Docs: enc.Bytes()}
	saved.Path, _ = tk.WikiRel(path)
	if gob.NewEncoder(&b).Encode(saved) != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
		_ = atomicfile.WriteOwnerOnly(file, b.String()) // private tasks' records too; archiveDocs checks it
	}
}

// forgetArchiveDocs removes what was saved for an archive that is gone.
func (tk *Tasks) forgetArchiveDocs(path string) {
	if file := tk.ArchiveDocsPath(path); file != "" && taskfiles.IsArchive(path) && tk.WriteIndexFiles {
		_ = os.Remove(file)
	}
}
