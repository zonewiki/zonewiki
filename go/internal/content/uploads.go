// Uploads: _assets/ (a private page's in spaces/~/<user>/_assets/, a
// group's in spaces/<group>/_assets/, a task's in _tasks/files/<id>/_assets/
// of its space's folder): where a file is kept and under what name,
// and how it is written; served and saved in the browser by uploadsweb.go.

package content

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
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
// with the task (PlaceOfTask), when the wiki has users and they see it (a new
// task's id is the one its dialog made up, which the task then gets: the
// first file for it makes the folder theirs until then, ClaimUnsaved);
// without users with the shared ones, as nothing is anyone's. ok false: not
// a task's id, or a task they don't see, or a folder that is another's or
// no one's (a task deleted for good).
func (cn *Content) TaskUploadPlace(user access.Asker, id string) (p place.Place, ok bool) {
	if !place.TaskFolderRE.MatchString(id) {
		return place.Place{}, false
	}
	if cn.Settings().Users == nil {
		return place.Everyone(), true
	}
	if !cn.SeesTaskFiles(user, id) && !cn.ClaimUnsaved(user, id) {
		return place.Place{}, false
	}
	return place.PlaceOfTask(id), true
}

// CarryTaskFiles: the files of each task a write filed under another
// owner go with it, from the folder of the space it left into its new
// space's (TaskFilesFolder; for a task first filed, from its dialog's
// uploader's own space, where its files waited: ClaimUnsaved), in the
// write's commit (taskfiles.Store.Carry): copied, and taken away from where
// they were (pagefiles.MoveInto), as the paths it changed, both folders. What the
// folder it goes to has in the way refuses the move before it is written
// (MayCarryTaskFiles); one that fails all the same (a full disk) stays
// whole where it was, is said in the log, and goes at the next start
// (MendTaskFiles).
func (cn *Content) CarryTaskFiles(moved []taskfiles.Moved) []string {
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
func (cn *Content) UploadPath(p place.Place, name string) (string, bool) {
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || cn.Settings().TasksClosed(p) {
		return "", false
	}
	path := filepath.Join(cn.WikiRoot(), filepath.FromSlash(cn.keptRel(p, name)))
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
	dest, ok := cn.UploadPath(owner, filename)
	if !ok {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	cn.UploadMu.Lock()
	defer cn.UploadMu.Unlock()
	// What it adds: its size, less the file's it replaces.
	size, _ := src.Seek(0, io.SeekEnd)
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if st, err := os.Stat(dest); err == nil {
		size -= st.Size()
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
	_, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.FileUploaded.Say(name) + via, Paths: []string{dest}})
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
