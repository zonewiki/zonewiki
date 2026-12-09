// Task records (docs/spec/search.md): every task as a record, the task
// without what is long, with its file, its last activity and its search
// text's sum, kept task file by task file until the file changes, and an
// archive's saved beside the index (TaskRecords). The tasks' readers
// (taskRecords, FindTasks) and search's task docs (TaskSearchDocs) are made
// of them.

package wiki

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unique"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/textsearch"
)

// same: text as the one string every task with that text shares (a list's
// name, a user's, a tag, a day): a record's short words are few and said
// again and again, in tens of thousands of records. Of any type of text
// (an owner too).
func same[T ~string](text T) T {
	var none T
	if text == none {
		return none
	}
	return unique.Make(text).Value()
}

// taskRecord: a task as a search doc keeps it: all of it but what is long
// (its description, comments, history, and keys Zonewiki doesn't know), owner's.
// t is only read (it may be the store's own: taskfiles.Look).
func taskRecord(t *access.Task, owner access.Owner) *access.Task {
	r := *t
	r.Owner = same(owner)
	r.Description, r.History, r.Comments, r.Extra = "", nil, nil, nil
	r.List, r.Assignee, r.CreatedBy, r.Importance = same(t.List), same(t.Assignee), same(t.CreatedBy), same(t.Importance)
	r.StartDate, r.DueDate, r.LastDone = same(t.StartDate), same(t.DueDate), same(t.LastDone)
	r.Followers = slices.Clone(t.Followers)
	r.Tags = nil
	for _, tag := range t.Tags {
		r.Tags = append(r.Tags, same(tag))
	}
	return &r
}

// taskSearchText: a task's searchable text: its title, description and
// comments, its tags as "#tag" words (so a page's tag pill, /search?q=<tag>,
// finds the tasks with that tag too, and the excerpt can show the match),
// and its list's name (no tag: tag: doesn't match it), so a search for
// "shop" finds what is on the shop list.
func taskSearchText(t *access.Task) string {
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

// tasksMtimes: every owner's tasks files' paths and mtimes, archives
// included, and the spaces' files as read (spaceBook.key: which tasks
// every reader of a page sees goes by the lists, tasksEveryReaderSees): a
// cache key.
func (wk *Wiki) tasksMtimes() string {
	var b strings.Builder
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		p := f.Path
		if st, err := os.Stat(p); err == nil {
			fmt.Fprintf(&b, "%s\x00%d\x00", p, st.ModTime().UnixNano())
		} else {
			fmt.Fprintf(&b, "%s\x00-\x00", p)
		}
	}
	// Zonewiki's own writes by their count too: two within one tick of the file
	// system's clock are two.
	var every []taskfiles.Place
	for _, o := range wk.TaskFiles.EveryOwner() {
		every = append(every, taskfiles.Place{Owner: o, Every: true})
	}
	spaces := ""
	if s := wk.Settings(); s != nil {
		spaces = s.Spaces().Key()
	}
	return b.String() + wk.TaskFiles.Word(taskfiles.Everyone, every) + "\x00" + spaces
}

// taskDocFile: the docs of one task file, as it was when they were made
// (stamp: its time and size).
type taskDocFile struct {
	stamp string
	docs  []*SearchDoc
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

// An archive's docs in Zonewiki's folder (.zone/index/tasks/<hash>.gob): the
// records of its tasks with their keys, as they were made from the file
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
	Key         textsearch.DocKey
	Edited, Sem string
}

// savedTaskDocsVersion: what the saved docs were made by: the keys' version
// and this file's format.
const savedTaskDocsVersion = indexKeyVersion + "/3"

// ArchiveDocsPath: the file the docs of the task archive at path are saved
// in, .zone/index/tasks/<hash of its path>.gob; "" for a path outside the
// wiki, or a wiki without a folder.
func (wk *Wiki) ArchiveDocsPath(path string) string {
	rel, ok := wk.WikiRel(path)
	if !ok || wk.Cfg.Data == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(rel))
	return wk.StatePath("index", "tasks", hex.EncodeToString(sum[:12])+".gob")
}

// archiveDocs: the docs saved for the archive at path, owner's, when they
// were made from the file as it is now (stamp).
func (wk *Wiki) archiveDocs(path string, owner access.Owner, stamp string) ([]*SearchDoc, bool) {
	file := wk.ArchiveDocsPath(path)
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
	rel, _ := wk.WikiRel(path)
	if gob.NewDecoder(bufio.NewReader(f)).Decode(&saved) != nil || saved.Version != savedTaskDocsVersion || saved.Path != rel || saved.Stamp != stamp ||
		crc32.ChecksumIEEE(saved.Docs) != saved.Sum || gob.NewDecoder(bytes.NewReader(saved.Docs)).Decode(&list) != nil {
		return nil, false
	}
	docs := make([]*SearchDoc, len(list))
	for i := range list {
		d := &list[i]
		if d.Task.ID == "" {
			return nil, false
		}
		docs[i] = newTaskDoc(taskRecord(&d.Task, owner), &taskDocInfo{path: path, edited: d.Edited, sem: d.Sem}, d.Key)
	}
	return docs, true
}

// SaveArchiveDocs keeps the docs made from the archive at path (stamp: the
// file they were made from). A failure is nothing: the next start reads the
// archive.
func (wk *Wiki) SaveArchiveDocs(path, stamp string, docs []*SearchDoc) {
	file := wk.ArchiveDocsPath(path)
	if file == "" || !wk.WriteIndexFiles {
		return
	}
	list := make([]savedTaskDoc, len(docs))
	for i, d := range docs {
		rec := *d.Task
		rec.Owner = taskmodel.SharedOwner // not kept: the folder says whose
		list[i] = savedTaskDoc{Task: rec, Key: d.Key, Edited: d.Tk.edited, Sem: d.Tk.sem}
	}
	var enc, b bytes.Buffer
	if gob.NewEncoder(&enc).Encode(list) != nil {
		return
	}
	saved := savedTaskDocs{Version: savedTaskDocsVersion, Stamp: stamp, Sum: crc32.ChecksumIEEE(enc.Bytes()), Docs: enc.Bytes()}
	saved.Path, _ = wk.WikiRel(path)
	if gob.NewEncoder(&b).Encode(saved) != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err == nil {
		_ = atomicfile.WriteOwnerOnly(file, b.String()) // private tasks' records too; archiveDocs checks it
	}
}

// forgetArchiveDocs removes what was saved for an archive that is gone.
func (wk *Wiki) forgetArchiveDocs(path string) {
	if file := wk.ArchiveDocsPath(path); file != "" && taskfiles.IsArchive(path) && wk.WriteIndexFiles {
		_ = os.Remove(file)
	}
}
