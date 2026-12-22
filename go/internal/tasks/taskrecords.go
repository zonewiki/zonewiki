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
// (taskRecords) and search's task docs (TaskSearchDocs): its record (Task:
// the task without what is long, its description, comments and history;
// taskRecord), the task file it is in (Path), its last activity (Edited),
// and the SHA1 of its searchable text (Sum: semantic.SHA1Hex of
// TaskSearchText, what the semantic index knows its vector by). The whole
// task is read from its file, through the task store it came from (from),
// when it is asked for (WholeTask). So a wiki's
// closed tasks of years are a few hundred bytes each in memory. Only to
// read: the records are kept and shared (TaskRecords).
type TaskRecord struct {
	Task              *access.Task
	Path, Edited, Sum string
	from              *taskfiles.Store
}

// newTaskRecord: the record of the task t (only read here), which is in the
// task file at path and owner's.
func (tk *Tasks) newTaskRecord(t *access.Task, path string, owner access.Owner) *TaskRecord {
	return &TaskRecord{Task: taskRecord(t, owner), Path: path, Edited: SharedText(LastActivity(t)), Sum: semantic.SHA1Hex(TaskSearchText(t)), from: tk.TaskFiles}
}

// FullTask: the record's whole task, read from its file (a copy); nil when
// the file no longer holds it (the next TaskRecords makes it anew).
func (r *TaskRecord) FullTask() *access.Task {
	return r.from.TaskIn(r.Path, r.Task.ID, r.Task.Owner)
}

// WholeTask: FullTask, or the record when its file no longer holds it.
func (r *TaskRecord) WholeTask() *access.Task {
	if t := r.FullTask(); t != nil {
		return t
	}
	return r.Task
}

// SharedText: text as the one string every task with that text shares (a list's
// name, a user's, a tag, a day): a record's short words are few and said
// again and again, in tens of thousands of records. Of any type of text.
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

// taskWalk: every owner's task files as one walk found them, the owners a
// folder of whose couldn't be listed, and the key of that state.
type taskWalk struct {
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
	var w taskWalk
	w.files, w.unlisted = tk.TaskFiles.FilesApart(owners)
	var b strings.Builder
	for _, f := range w.files {
		fmt.Fprintf(&b, "%s\x00%s\x00", f.Path, f.At)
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
// with the files that couldn't be opened, and the owners whose tasks
// couldn't all be read (TaskRecords), both of one walk.
func (tk *Tasks) TasksMtimes() (key string, unread []access.Owner) {
	key, _, unread = tk.readTasks()
	return key, unread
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
// month's closed ones, then the archives'; one task in two files (a write
// that stopped between them) is one record, and an old copy an open move
// took to another file none (Look; made anew where the open moves
// change: MovesWord). A folder that can't be listed or a file that can't
// be opened is left out, logged once per cause, and its owner is among
// unread: of their tasks one that is missing isn't gone, and who sees
// their place (SeesTasksAt) is not to be told there is none. What was made
// of their files is kept for when they can be read again. Only to read. Under its own
// lock (TaskRecs.Mu), taken under search's TaskDocs.Mu, TaskFiles' lock and
// seenWrite; it reads the files without the store's lock.
func (tk *Tasks) TaskRecords() (all []*TaskRecord, unread []access.Owner) {
	_, all, unread = tk.readTasks()
	return all, unread
}

// readTasks: TaskRecords, and the key of the state they are of
// (TasksMtimes). While a file can't be opened it is tried again each time,
// as its stamp doesn't say when it can be.
func (tk *Tasks) readTasks() (key string, all []*TaskRecord, unread []access.Owner) {
	walk, moves := tk.walkTasks(), tk.TaskFiles.MovesWord()
	recs := &tk.TaskRecs
	recs.Mu.Lock()
	defer recs.Mu.Unlock()
	if recs.Done && recs.key == walk.key && recs.moves == moves {
		return walk.key, recs.All, recs.unread
	}
	if recs.moves != moves { // which old copies are no one's changed: each file's records anew
		recs.Files, recs.moves = nil, moves
	}
	previous := map[string]*TaskRecord{}
	for _, r := range recs.All {
		previous[r.Task.ID] = r
	}
	files := map[string]*taskDocFile{}
	failed := maps.Clone(walk.unlisted)
	unopened := ""
	var open, closed, archived []*TaskRecord
	for _, f := range walk.files {
		kept, ok := tk.taskFileRecords(f, previous)
		if !ok {
			failed[f.Owner] = cmp.Or(failed[f.Owner], fmt.Errorf("%s couldn't be read", f.Path))
			unopened += "\x00unopened\x00" + f.Path
		}
		if kept == nil {
			continue
		}
		files[f.Path] = kept
		switch name := filepath.Base(f.Path); {
		case name == "tasks.json":
			open = append(open, kept.docs...)
		case name == "closed.json":
			closed = append(closed, kept.docs...)
		default:
			archived = append(archived, kept.docs...)
		}
	}
	for path, kept := range recs.Files {
		if files[path] == nil && failed[kept.owner] != nil {
			files[path] = kept
		}
	}
	unread = tk.unreadOwners(failed)
	recs.key, recs.All, recs.unread, recs.Files = walk.key, oneRecordEach(open, closed, archived), unread, files
	recs.Done = unopened == ""
	return walk.key + unopened, recs.All, unread
}

// unreadOwners: the owners failed has, in the task store's order; why is
// logged, once per cause (TaskRecs.said, under its Mu).
func (tk *Tasks) unreadOwners(failed map[access.Owner]error) (unread []access.Owner) {
	said := &tk.TaskRecs.said
	for _, o := range tk.TaskFiles.EveryOwner() {
		if err := failed[o]; err != nil {
			unread = append(unread, o)
			said.Failed(o.String(), "", "task files, left out of search and task chips: "+err.Error())
		} else {
			said.Answered(o.String(), "")
		}
	}
	return unread
}

// taskFileRecords: the records of the task file f: those kept while the
// file is as it was (its stamp), else made anew, from what was saved for
// an archive or from the file, each the previous record of its task where
// that is the same. Nil when the file is gone (the walk met none); not ok
// where it is there and can't be opened or read as tasks.
func (tk *Tasks) taskFileRecords(f taskfiles.File, previous map[string]*TaskRecord) (docs *taskDocFile, ok bool) {
	stamp := f.At
	if stamp == "" {
		tk.forgetArchiveDocs(f.Path)
		return nil, true
	}
	if kept := tk.TaskRecs.Files[f.Path]; kept != nil && kept.stamp == stamp {
		return kept, true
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
		if old := previous[r.Task.ID]; old != nil && old.Path == r.Path && old.Edited == r.Edited && old.Sum == r.Sum && reflect.DeepEqual(old.Task, r.Task) {
			kept.docs[i] = old
		}
	}
	return kept, true
}

// oneRecordEach: the open records sorted as the store reads them (ownerRank,
// then when made), then the closed, then the archived; a task's first
// record only.
func oneRecordEach(open, closed, archived []*TaskRecord) []*TaskRecord {
	slices.SortStableFunc(open, func(a, b *TaskRecord) int {
		return cmp.Or(cmp.Compare(ownerRank(a.Task.Owner), ownerRank(b.Task.Owner)), cmp.Compare(a.Task.CreatedAt, b.Task.CreatedAt))
	})
	seen := map[string]bool{}
	all := []*TaskRecord{}
	for _, r := range slices.Concat(open, closed, archived) {
		if !seen[r.Task.ID] {
			seen[r.Task.ID] = true
			all = append(all, r)
		}
	}
	return all
}

// ownerRank: the shared tasks before a group's and a user's own, as the
// store reads them (Store.Owners).
func ownerRank(owner access.Owner) int {
	switch {
	case owner.Shared():
		return 0
	case owner.Personal():
		return 1
	}
	return 2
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
		docs[i] = &TaskRecord{Task: taskRecord(&d.Task, owner), Path: path, Edited: SharedText(d.Edited), Sum: d.Sum, from: tk.TaskFiles}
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
		rec := *d.Task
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
