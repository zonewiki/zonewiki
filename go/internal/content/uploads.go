// Uploads: _assets/ (a private page's in spaces/~/<user>/_assets/, a
// group's in spaces/<group>/_assets/, a task's in _tasks/files/<id>/_assets/
// of its space's folder): where a file is kept and under what name,
// and how it is written; served and saved in the browser by uploadsweb.go.

package content

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// uploadDir: where the uploads of a place are kept: _assets/ for the shared
// ones, spaces/~/<user>/_assets/ for a user's private ones and
// spaces/<group>/_assets/ for a group's, in the folder like its pages. Their
// URLs follow the spaces' names: /_assets/<file>, /spaces/~<user>/_assets/<file>,
// /spaces/<group>/_assets/<file>. "" for no one's, which keeps none
// (Place.Uploads).
func (cn *Content) uploadDir(p place.Place) string {
	if p.Shared() {
		return cn.Cfg.Uploads
	}
	folder, ok := cn.KeptFolder(p)
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(folder))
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
func (cn *Content) UploadPlace(user access.Asker, page string) (place.Place, bool) {
	p := cn.PlaceOf(strings.Trim(page, "/"))
	if p.WikiGuide() {
		p = place.Everyone() // the wiki's guide keeps no uploads: its folder's, the main space's
	}
	if _, keeps := p.Uploads(); keeps && cn.Sees(p, user) {
		return p, true
	}
	return place.Place{}, false
}

// TaskUploadPlace: where a file that user uploads for the task id is kept:
// with the task (PlaceOfTask), when they see it (a new task's id is the
// one its dialog made up, which the task then gets: the first file for it
// makes the folder theirs until then, ClaimUnsaved). ok false: not
// a task's id, or a task they don't see, or a folder that is another's or
// no one's (a task deleted for good).
func (cn *Content) TaskUploadPlace(user access.Asker, id string) (p place.Place, ok bool) {
	if !place.TaskFolderRE.MatchString(id) {
		return place.Place{}, false
	}
	if !cn.SeesTaskFiles(user, id) && !cn.ClaimUnsaved(user, id) {
		return place.Place{}, false
	}
	return place.PlaceOfTask(id), true
}

// carryTaskFiles: the files of each task a write filed under another
// owner go with it, from the folder of the space it left into its new
// space's (TaskFilesFolder; for a task first filed, from its dialog's
// uploader's own space, where its files waited: ClaimUnsaved), in the
// write's commit (taskfiles.Store.Carry): copied, and taken away from where
// they were (pagefiles.MoveInto), as the paths it changed, both folders. What the
// folder it goes to has in the way refuses the move before it is written
// (MayCarryTaskFiles); one that fails all the same (a full disk) stays
// whole where it was, is said in the log, and goes at the next start
// (MendTaskFiles).
func (cn *Content) carryTaskFiles(moved []taskfiles.Moved) []string {
	var paths []string
	for _, m := range moved {
		from := m.From
		if by := cn.UnsavedBy(m.ID); m.New && by != "" {
			from = taskmodel.UserOwner(by) // its dialog's files, in their uploader's own space
		} else if m.New {
			continue
		}
		if place.TaskFilesFolder(from, m.ID) == place.TaskFilesFolder(m.To, m.ID) {
			continue
		}
		src := filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(from, m.ID)))
		dest := filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.TaskFilesFolder(m.To, m.ID)))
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

// keptRel: file in a place's uploads, as its path in the wiki where it is
// kept (KeptFolder: a task's in its space's folder); "" for no one's.
func (cn *Content) keptRel(p place.Place, file string) string {
	folder, ok := cn.KeptFolder(p)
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
func (cn *Content) UploadOf(rel string) (place.Place, string, bool) {
	name := pagefiles.BaseName(rel)
	p := cn.PlaceOf(rel)
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || pagefiles.UploadRel(p, name) != rel {
		return place.Place{}, "", false
	}
	return p, name, true
}

// mayUndoUpload: rel is an upload (UploadOf) that user may take away or
// put back, as Undo does: they see it and may upload there (UploadPlace),
// and write in its place (Writes).
func (cn *Content) mayUndoUpload(user access.Asker, rel string) bool {
	p, _, ok := cn.UploadOf(rel)
	if !ok || !cn.Writes(p, user) || !cn.CanSeePath(user, rel) {
		return false
	}
	q, ours := cn.UploadPlace(user, rel)
	return ours && q == p
}

// UploadPath: the rel (the path from the wiki's top) of the file name in
// the uploads of p, and ok false for a name that is no file of theirs:
// every door to an upload asks here, the routes that serve one and write
// one, an assistant's read_file and upload_file, a page's files taken
// along when it moves (PlanUploads). A name is one plain part: no '/' nor
// '\' (a folder's end on Windows, which would lead out of the folder), not
// a dot file ("..", ".git"), no end in '.' or ' ' (which Windows drops:
// pagefiles.PagePart). A place that is no one's keeps no uploads: no name
// is a file of its. Nor does an ended space, or one whose file can't be
// read (TasksClosed): its files are served to no one, its members neither
// (who read its pages: MembershipIn), and none is written there; the
// refusal is the one for a name no file has, so it doesn't say that one is
// there. End's own move copies them before ended is written, and Restore
// brings them back. It reads no disk: the file is read through the store
// (OpenUpload, StatUpload), which takes no link on the way to it or at its
// place, so a link made on the host, to another user's upload or out of
// the wiki, is no upload; a writer by path asks writableUploadPath.
func (cn *Content) UploadPath(p place.Place, name string) (string, bool) {
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || cn.Settings().TasksClosed(p) {
		return "", false
	}
	rel := cn.keptRel(p, name)
	return rel, rel != ""
}

// errNoUpload: a name UploadPath gives no file for, as "not there" (so a
// door that answers 404 for one says nothing of whether it is).
var errNoUpload = fmt.Errorf("no upload by that name: %w", fs.ErrNotExist)

// OpenUpload: the file name in the uploads of p (UploadPath), opened
// through the store (Files.Open: no link on the way or at its place, a
// regular file), as an fs.File whose Stat says its name, size and time
// and which seeks (a range served from it). An error wrapping
// fs.ErrNotExist where it isn't there or isn't theirs, or a folder is at
// its name (no upload either: readerError); any other error where the
// store couldn't open it (unreadable, a link on the way), never read as
// "not there".
func (cn *Content) OpenUpload(p place.Place, name string) (fs.File, error) {
	rel, ok := cn.UploadPath(p, name)
	if !ok {
		return nil, errNoUpload
	}
	f, err := cn.FileStore().Open(context.Background(), rel)
	if err != nil {
		return nil, readerError(err)
	}
	return storedFile{f}, nil
}

// StatUpload: OpenUpload's file without its bytes: its name, size and
// time; its errors as OpenUpload's.
func (cn *Content) StatUpload(p place.Place, name string) (fs.FileInfo, error) {
	rel, ok := cn.UploadPath(p, name)
	if !ok {
		return nil, errNoUpload
	}
	info, err := cn.FileStore().Stat(context.Background(), rel)
	if err != nil {
		return nil, readerError(err)
	}
	return storedInfo{info}, nil
}

// readerError: the store's error for an upload a reader asked for, a
// folder at its name (syscall.EISDIR) as one not there too: no upload,
// and nothing a reader gets through; any other error as it is.
func readerError(err error) error {
	if errors.Is(err, syscall.EISDIR) {
		return fmt.Errorf("%w: %w", err, fs.ErrNotExist)
	}
	return err
}

// writableUploadPath: where on disk a writer that still writes by path
// (an upload, an import's file, a move's copy, an undo's) puts the file
// name in the uploads of p, and what is there now (nil: nothing), asked of
// the store (Files.Stat), which holds the link rules: a link on the way or
// at its place, a folder, or anything it couldn't look at is an error, so
// nothing is written through a link into another's folder. errNoUpload for
// a name UploadPath refuses. Until each writer lands its file as a Write
// (B6.2b2, B6.1d1).
func (cn *Content) writableUploadPath(p place.Place, name string) (string, *storage.FileInfo, error) {
	rel, ok := cn.UploadPath(p, name)
	if !ok {
		return "", nil, errNoUpload
	}
	path := filepath.Join(cn.WikiRoot(), filepath.FromSlash(rel))
	info, err := cn.FileStore().Stat(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return path, nil, nil
	case err != nil:
		return "", nil, err
	}
	return path, &info, nil
}

// storedFile: a file the store opened (storage.File), as an fs.File
// (Stat: storedInfo).
type storedFile struct{ storage.File }

// Stat: the file as it was opened.
func (f storedFile) Stat() (fs.FileInfo, error) { return storedInfo{f.Info()}, nil }

// storedInfo: a file's facts from the store (storage.FileInfo), as an
// fs.FileInfo: a regular file, read-only.
type storedInfo struct{ info storage.FileInfo }

// Name: the file's name, the last part of its rel.
func (i storedInfo) Name() string { return pagefiles.BaseName(i.info.Rel) }

// Size: its bytes.
func (i storedInfo) Size() int64 { return i.info.Size }

// Mode: a regular file's (the store opens no other).
func (i storedInfo) Mode() fs.FileMode { return 0o444 }

// ModTime: its time shown.
func (i storedInfo) ModTime() time.Time { return i.info.Modified }

// IsDir: false, never a folder.
func (i storedInfo) IsDir() bool { return false }

// Sys: nothing of the disk's.
func (i storedInfo) Sys() any { return nil }

// MayUpload: nil if user may store an upload at owner, a place the caller
// found theirs (UploadPlace, TaskUploadPlace); else why not (WriteRefused).
// Asked by StoreUpload, and by upload_file before it hands out a ticket.
func (cn *Content) MayUpload(user access.Asker, owner place.Place) error {
	if !cn.Writes(owner, user) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, cn.WriteRefused(user, owner))
	}
	return nil
}

// StoreUpload writes an upload to a place's uploads (uploadDir) and commits
// it as user, the commit's message ending with via (" (MCP)" for a tool's).
// The caller found the place user's (UploadPlace, TaskUploadPlace); one
// they don't write in (an ended space) refuses here, for every door
// (MayUpload). A wiki with no room for it refuses (CheckRoom).
func (cn *Content) StoreUpload(user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via string) error {
	if err := cn.MayUpload(user, owner); err != nil {
		return err
	}
	if _, ok := cn.UploadPath(owner, filename); !ok {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	cn.UploadMu.Lock()
	defer cn.UploadMu.Unlock()
	dest, have, err := cn.writableUploadPath(owner, filename)
	if err != nil {
		oplog.Logf("an upload to %s can't be written: %v", cn.keptRel(owner, filename), err)
		return refusal.Refuse(msgUploadBadName, filename) // a link there, or what can't be looked at
	}
	// What it adds: its size, less the file's it replaces.
	size, _ := src.Seek(0, io.SeekEnd)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if have != nil {
		size -= have.Size
	}
	if err := cn.CheckRoom(size); err != nil {
		return err
	}
	// Whole or not at all: a write cut off (a full disk) leaves the file
	// that was there, or none; its bytes on disk before its rename where
	// ZONE_SYNC is on.
	write := atomicfile.WriteFrom
	if cn.Cfg.Sync {
		write = atomicfile.WriteFromSynced
	}
	if err := write(dest, src, 0); err != nil {
		return err
	}
	name := filename
	if !owner.Shared() {
		name = cn.keptRel(owner, filename)
	}
	cn.Added(size)
	// Written; a commit that fails is said, as for any write (NotCommitted).
	_, err = cn.Land(store.Landing{User: user.Name, Message: commitwords.FileUploaded.Say(name) + via, Paths: []string{dest}})
	return pagefiles.NotCommitted(err)
}

// FreeUploadName: filename, or with a number before its extension
// (deck-2.pdf, deck-3.pdf …) when the place's uploads have a file of that name:
// an upload that asks nobody (an assistant's) never replaces a file.
func (cn *Content) FreeUploadName(owner place.Place, filename string) string {
	stem, ext := filename, pagefiles.Suffix(filename)
	stem = strings.TrimSuffix(stem, ext)
	name := filename
	for n := 2; pagefiles.Exists(filepath.Join(cn.uploadDir(owner), name)); n++ {
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	return name
}
