// Uploads: _assets/ (a private page's in spaces/~/<user>/_assets/, a
// group's in spaces/<group>/_assets/, a task's in _tasks/files/<id>/_assets/
// of its space's folder): where a file is kept and under what name,
// and how it is written; served and saved in the browser by uploadsweb.go.

package wiki

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// uploadDir: where the uploads of a place are kept: _assets/ for the shared
// ones, spaces/~/<user>/_assets/ for a user's private ones and
// spaces/<group>/_assets/ for a group's, in the folder like its pages. Their
// URLs follow the spaces' names: /_assets/<file>, /spaces/~<user>/_assets/<file>,
// /spaces/<group>/_assets/<file>. "" for no one's, which keeps none
// (Place.Uploads).
func (wk *Wiki) uploadDir(p Place) string {
	if p.Shared() {
		return wk.Cfg.Uploads
	}
	folder, ok := wk.keptFolder(p)
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return filepath.Join(wk.Cfg.Data, filepath.FromSlash(folder))
}

// UploadPlace: where a file that user uploads for page is kept: with the
// page's place, in _assets/ of the main space for a page outside spaces/
// (or none, or the wiki's guide), in the folder of a personal or a made
// space for one there,
// when user is in that place (a file is seen by who sees the page it is
// for). ok false: page is in a place that isn't user's (the main space or
// a made space they aren't in, another user's private folder, one their
// assistant's connection wasn't given, no one's): the file is refused, as
// kept anywhere else it would be seen by others than whoever sent it for
// that page meant. Judged by the place alone, so a refusal says nothing of
// whether the page is there.
func (wk *Wiki) UploadPlace(user Asker, page string) (Place, bool) {
	p := wk.PlaceOf(strings.Trim(page, "/"))
	if p.WikiGuide() {
		p = place.Everyone() // the wiki's guide keeps no uploads: its folder's, the main space's
	}
	if _, keeps := p.Uploads(); keeps && wk.Sees(p, user) {
		return p, true
	}
	return Place{}, false
}

// TaskUploadPlace: where a file that user uploads for the task id is kept:
// with the task (PlaceOfTask), when the wiki has users and they see it (a new
// task's id is the one its dialog made up, which the task then gets: the
// first file for it makes the folder theirs until then, ClaimUnsaved);
// without users with the shared ones, as nothing is anyone's. ok false: not
// a task's id, or a task they don't see, or a folder that is another's or
// no one's (a task deleted for good).
func (wk *Wiki) TaskUploadPlace(user Asker, id string) (p Place, ok bool) {
	if !place.TaskFolderRE.MatchString(id) {
		return Place{}, false
	}
	if wk.Settings().Users == nil {
		return place.Everyone(), true
	}
	if !wk.seesTaskFiles(user, id) && !wk.ClaimUnsaved(user, id) {
		return Place{}, false
	}
	return place.PlaceOfTask(id), true
}

// loadUnsaved: the records, read once for a wiki's folder (unsavedFiles
// locked). A file that can't be read is no records: the folders are no
// one's.
func (wk *Wiki) loadUnsaved() {
	path := wk.StatePath("unsaved-files.json")
	if wk.unsavedFiles.by != nil && wk.unsavedFiles.path == path {
		return
	}
	wk.unsavedFiles.path, wk.unsavedFiles.by = path, map[string]pagefiles.UnsavedFile{}
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &wk.unsavedFiles.by) != nil || wk.unsavedFiles.by == nil {
			wk.unsavedFiles.by = map[string]pagefiles.UnsavedFile{}
		}
	}
}

// unsavedRecord: the record of the folder of the task id (unsavedFiles
// locked), ok false when there is none or it is too old.
func (wk *Wiki) unsavedRecord(id string) (pagefiles.UnsavedFile, bool) {
	u, ok := wk.unsavedFiles.by[id]
	if at, err := time.ParseInLocation("2006-01-02T15:04", u.At, wk.Zone()); !ok || err != nil || wk.Now().Sub(at) > pagefiles.UnsavedKept {
		return pagefiles.UnsavedFile{}, false
	}
	return u, true
}

// unsavedBy: who put the first file in the folder of the task id while no
// task had it, "" for none (also once a task was made with it).
func (wk *Wiki) unsavedBy(id string) string {
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	u, _ := wk.unsavedRecord(id)
	return u.By
}

// writeUnsaved writes the records, those too old left out (unsavedFiles
// locked).
func (wk *Wiki) writeUnsaved() error {
	for id := range wk.unsavedFiles.by {
		if _, ok := wk.unsavedRecord(id); !ok {
			delete(wk.unsavedFiles.by, id)
		}
	}
	text, err := json.MarshalIndent(wk.unsavedFiles.by, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(wk.unsavedFiles.path, string(text)+"\n", 0o600) // users' names and their tasks' ids
}

// ClaimUnsaved: user puts the first file in the folder of the task id,
// which no task has (in any case of the id: Find) and nothing is in yet
// (also as the file system spells it), and which nobody claimed: it is
// theirs from now on, until a task has the id. False for anything else: a
// task's folder (seesTaskFiles answers for it), another's, or one with
// files and no record in any space's folder (a task deleted for good, a
// record forgotten), and
// for an asker that may keep no such folder (keepsUnsaved).
func (wk *Wiki) ClaimUnsaved(user Asker, id string) bool {
	if !wk.keepsUnsaved(user) || wk.TaskFiles.Find(id) != nil {
		return false
	}
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	if _, ok := wk.unsavedRecord(id); ok {
		return false
	}
	if wk.taskFolderAnywhere(id) {
		return false
	}
	wk.unsavedFiles.by[id] = pagefiles.UnsavedFile{By: user.Name, At: wk.Now().Format("2006-01-02T15:04")}
	if err := wk.writeUnsaved(); err != nil {
		oplog.Logf("%s: %v", wk.unsavedFiles.path, err)
		delete(wk.unsavedFiles.by, id)
		return false
	}
	return true
}

// carryTaskFiles: the files of each task a write filed under another
// owner go with it, from the folder of the space it left into its new
// space's (TaskFilesFolder; for a task first filed, from its dialog's
// uploader's own space, where its files waited: ClaimUnsaved), in the
// write's commit (taskfiles.Store.Carry): copied, and taken away from where
// they were (pagefiles.MoveInto), as the paths it changed, both folders. What the
// folder it goes to has in the way refuses the move before it is written
// (mayCarryTaskFiles); one that fails all the same (a full disk) stays
// whole where it was, is said in the log, and goes at the next start
// (MendTaskFiles).
func (wk *Wiki) carryTaskFiles(moved []taskfiles.Moved) []string {
	var paths []string
	for _, m := range moved {
		from := m.From
		if by := wk.unsavedBy(m.ID); m.New && by != "" {
			from = taskmodel.UserOwner(by) // its dialog's files, in their uploader's own space
		} else if m.New {
			continue
		}
		if place.TaskFilesFolder(from, m.ID) == place.TaskFilesFolder(m.To, m.ID) {
			continue
		}
		src := filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(from, m.ID)))
		dest := filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(m.To, m.ID)))
		if st, err := os.Lstat(src); err != nil || !st.IsDir() {
			continue
		}
		if err := pagefiles.MoveInto(src, dest); err != nil {
			oplog.Logf("the files of the task %s can't go with it to %s: %v", m.ID, dest, err)
		}
		paths = append(paths, src, dest)
	}
	return paths
}

// dropUnsaved: a task has the id now: its files are its readers'.
func (wk *Wiki) dropUnsaved(id string) {
	wk.unsavedFiles.Lock()
	defer wk.unsavedFiles.Unlock()
	wk.loadUnsaved()
	if _, ok := wk.unsavedFiles.by[id]; !ok {
		return
	}
	delete(wk.unsavedFiles.by, id)
	if err := wk.writeUnsaved(); err != nil {
		oplog.Logf("%s: %v", wk.unsavedFiles.path, err)
	}
}

// keptRel: file in a place's uploads, as its path in the wiki where it is
// kept (keptFolder: a task's in its space's folder); "" for no one's.
func (wk *Wiki) keptRel(p Place, file string) string {
	folder, ok := wk.keptFolder(p)
	if !ok {
		return ""
	}
	return folder + "/" + file
}

// UploadOf: the place and name of the upload at rel (a path in the wiki,
// as git names it), as pagefiles.UploadRel makes one: a file straight in the shared
// _assets/, a user's spaces/~/<user>/_assets/ or a group's
// spaces/<group>/_assets/, by a name an upload can have. ok false for any
// other file, a task's files among them (_tasks/files/<id>/_assets/).
func (wk *Wiki) UploadOf(rel string) (Place, string, bool) {
	name := pagefiles.BaseName(rel)
	p := wk.PlaceOf(rel)
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || pagefiles.UploadRel(p, name) != rel {
		return Place{}, "", false
	}
	return p, name, true
}

// mayUndoUpload: rel is an upload (UploadOf) that user may take away or
// put back, as Undo does: they see it and may upload there (UploadPlace),
// and write in its place (Writes).
func (wk *Wiki) mayUndoUpload(user Asker, rel string) bool {
	p, _, ok := wk.UploadOf(rel)
	if !ok || !wk.Writes(p, user) || !wk.CanSeePath(user, rel) {
		return false
	}
	q, ours := wk.UploadPlace(user, rel)
	return ours && q == p
}

// UploadPath: the file name is in the uploads of p (uploadDir), and ok
// false for a name that is no file of theirs: every door to an upload asks
// here, the routes that serve one and write one, an assistant's read_file
// and upload_file, a page's files taken along when it moves (shareUploads).
// A name is one plain part: no '/' nor '\' (a folder's end on Windows,
// which would lead out of the folder), not a dot file ("..", ".git"), no
// end in '.' or ' ' (which Windows drops: pagefiles.PagePart). And the file is the
// one the name says, as a page is (SafePath): nothing on the way to it is
// a symlink, so a link made on the host, to another user's upload or out of
// the wiki, is no upload and nothing is written through it. A place that
// is no one's keeps no uploads: no name is a file of its. Nor does an
// ended space, or one whose file can't be read (TasksClosed): its files
// are served to no one, its members neither (who read its pages:
// MembershipIn), and none is written there; the refusal is the one for a
// name no file has, so it doesn't say that one is there. End's own move
// copies them before ended is written, and Restore brings them back.
func (wk *Wiki) UploadPath(p Place, name string) (string, bool) {
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || wk.Settings().TasksClosed(p) {
		return "", false
	}
	path := filepath.Join(wk.wikiRoot(), filepath.FromSlash(wk.keptRel(p, name)))
	if pagefiles.ResolvePath(path) != path {
		return "", false
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return "", false // a link that leads nowhere: a write would go through it
	}
	return path, true
}

// MayUpload: nil if user may store an upload at owner, a place the caller
// found theirs (UploadPlace, TaskUploadPlace); else why not (WriteRefused).
// Asked by StoreUpload, and by upload_file before it hands out a ticket.
func (wk *Wiki) MayUpload(user Asker, owner Place) error {
	if !wk.Writes(owner, user) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, wk.WriteRefused(user, owner))
	}
	return nil
}

// StoreUpload writes an upload to a place's uploads (uploadDir) and commits
// it as user, the commit's message ending with via (" (MCP)" for a tool's).
// The caller found the place user's (UploadPlace, TaskUploadPlace); one
// they don't write in (an ended space) refuses here, for every door
// (MayUpload). A wiki with no room for it refuses (CheckRoom).
func (wk *Wiki) StoreUpload(user Asker, owner Place, filename string, src io.ReadSeeker, via string) error {
	if err := wk.MayUpload(user, owner); err != nil {
		return err
	}
	dest, ok := wk.UploadPath(owner, filename)
	if !ok {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	wk.uploadMu.Lock()
	defer wk.uploadMu.Unlock()
	// What it adds: its size, less the file's it replaces.
	size, _ := src.Seek(0, io.SeekEnd)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if st, err := os.Stat(dest); err == nil {
		size -= st.Size()
	}
	if err := wk.CheckRoom(size); err != nil {
		return err
	}
	// Whole or not at all: a write cut off (a full disk) leaves the file
	// that was there, or none.
	if err := atomicfile.WriteFrom(dest, src, 0); err != nil {
		return err
	}
	name := filename
	if !owner.Shared() {
		name = wk.keptRel(owner, filename)
	}
	wk.Added(size)
	// Written; a commit that fails is said, as for any write (NotCommitted).
	return pagefiles.NotCommitted(wk.GitCommit(user.Name, commitwords.FileUploaded.Say(name)+via, dest))
}

// FreeUploadName: filename, or with a number before its extension
// (deck-2.pdf, deck-3.pdf …) when the place's uploads have a file of that name:
// an upload that asks nobody (an assistant's) never replaces a file.
func (wk *Wiki) FreeUploadName(owner Place, filename string) string {
	stem, ext := filename, pagefiles.Suffix(filename)
	stem = strings.TrimSuffix(stem, ext)
	name := filename
	for n := 2; pagefiles.Exists(filepath.Join(wk.uploadDir(owner), name)); n++ {
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	return name
}
