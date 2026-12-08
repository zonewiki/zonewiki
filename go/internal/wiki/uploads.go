// Uploads: _assets/ (a private page's in spaces/~/<user>/_assets/, a
// group's in spaces/<group>/_assets/, a task's in _tasks/files/<id>/_assets/
// of its space's folder): where a file is kept and under what name,
// and how it is written; served and saved in the browser by uploadsweb.go.

package wiki

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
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

type unsavedFile struct {
	By string `json:"by"`
	At string `json:"at"`
}

// unsavedKept: how long a folder stays its uploader's without a task.
const unsavedKept = 30 * 24 * time.Hour

// loadUnsaved: the records, read once for a wiki's folder (unsavedFiles
// locked). A file that can't be read is no records: the folders are no
// one's.
func (wk *Wiki) loadUnsaved() {
	path := wk.StatePath("unsaved-files.json")
	if wk.unsavedFiles.by != nil && wk.unsavedFiles.path == path {
		return
	}
	wk.unsavedFiles.path, wk.unsavedFiles.by = path, map[string]unsavedFile{}
	if raw, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(raw, &wk.unsavedFiles.by) != nil || wk.unsavedFiles.by == nil {
			wk.unsavedFiles.by = map[string]unsavedFile{}
		}
	}
}

// unsavedRecord: the record of the folder of the task id (unsavedFiles
// locked), ok false when there is none or it is too old.
func (wk *Wiki) unsavedRecord(id string) (unsavedFile, bool) {
	u, ok := wk.unsavedFiles.by[id]
	if at, err := time.ParseInLocation("2006-01-02T15:04", u.At, wk.Zone()); !ok || err != nil || wk.Now().Sub(at) > unsavedKept {
		return unsavedFile{}, false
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
	wk.unsavedFiles.by[id] = unsavedFile{By: user.Name, At: wk.Now().Format("2006-01-02T15:04")}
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
// they were (moveInto), as the paths it changed, both folders. What the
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
		if err := moveInto(src, dest); err != nil {
			oplog.Logf("the files of the task %s can't go with it to %s: %v", m.ID, dest, err)
		}
		paths = append(paths, src, dest)
	}
	return paths
}

// moveInto moves the files of the folder src into dest: each copied there
// first (over one of that name: while a file is in src, src's is the one
// that counts), and only once all are, taken away from src, its emptied
// folders with them; a copy that fails takes back the copies made, so the
// files stay whole where they were. A kill on the way leaves every file
// whole in src, and the next move ends it. Not a link (a symlink made on
// the host, which could lead to another's file): it stays, and is said in
// the error.
func moveInto(src, dest string) error { return moveFilesInto(src, dest, false) }

// mendInto: moveInto, but where dest has a file of that name, dest's
// stays as it is (MendTaskFiles: the task's own, which may be newer, an
// upload made after a carry was cut off): src's is copied beside it under
// the first free name (report-2.txt, report-3.txt …: mendTarget), unless
// that file already holds the same bytes, so no file is lost and each is
// committed where it lies then.
func mendInto(src, dest string) error { return moveFilesInto(src, dest, true) }

// moveFilesInto: moveInto, with mendInto's rule where keepDest.
func moveFilesInto(src, dest string, keepDest bool) error {
	if filepath.Clean(src) == filepath.Clean(dest) {
		return nil
	}
	var dirs, files, left, made []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			files = append(files, p)
		default:
			rel, _ := filepath.Rel(src, p)
			left = append(left, filepath.ToSlash(rel))
		}
		return nil
	})
	for _, p := range files {
		if err != nil {
			break
		}
		rel, _ := filepath.Rel(src, p)
		to, copies := filepath.Join(dest, rel), true
		if keepDest {
			to, copies = mendTarget(p, to)
		}
		if !copies {
			continue
		}
		_, there := os.Lstat(to)
		if err = copyFile(p, to); err == nil && there != nil {
			made = append(made, to)
		}
	}
	if err != nil {
		for _, p := range made {
			_ = os.Remove(p)
		}
		return err
	}
	for _, p := range files {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // fails where something is left
	}
	if len(left) > 0 {
		return fmt.Errorf("%s holds what is no file: %s", src, strings.Join(left, ", "))
	}
	return nil
}

// mendTarget: where mendInto copies the file p whose name in dest is to:
// to itself where nothing is there; nowhere (copies false) where a file
// there holds the same bytes; else the first name beside it (report-2.txt,
// report-3.txt …) that is free or holds those bytes (a mend cut off
// half-way copied it there already).
func mendTarget(p, to string) (string, bool) {
	ext := Suffix(filepath.Base(to))
	stem := strings.TrimSuffix(to, ext)
	for n := 1; ; n++ {
		at := to
		if n > 1 {
			at = stem + "-" + strconv.Itoa(n) + ext
		}
		st, err := os.Lstat(at)
		if err != nil {
			return at, true
		}
		if st.Mode().IsRegular() && sameBytes(p, at) {
			return at, false
		}
	}
}

// sameBytes: the files a and b hold the same bytes (false where either
// can't be read), read side by side a piece at a time, neither held whole:
// a task's files taken along, a page's uploads (uploadCopyOf).
func sameBytes(a, b string) bool {
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	if errA != nil || errB != nil || sa.Size() != sb.Size() {
		return false
	}
	fa, err := os.Open(a)
	if err != nil {
		return false
	}
	defer func() { _ = fa.Close() }()
	fb, err := os.Open(b)
	if err != nil {
		return false
	}
	defer func() { _ = fb.Close() }()
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if na != nb || !bytes.Equal(ba[:na], bb[:nb]) {
			return false
		}
		endA := errA == io.EOF || errA == io.ErrUnexpectedEOF
		endB := errB == io.EOF || errB == io.ErrUnexpectedEOF
		if errA != nil || errB != nil {
			return endA && endB
		}
	}
}

// copyFile copies the file src to dest (its folders made), over a file
// there.
func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
		return err
	}
	if st, err := os.Lstat(dest); err == nil && !st.Mode().IsRegular() {
		return fmt.Errorf("%s is there and no file", dest)
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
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

// uploadRel: file in a place's uploads, as its path in the wiki
// ("spaces/dev/_assets/a.png"), and as its address: a task's files' at the
// wiki's top whichever space keeps them (keptRel says where); "" for no
// one's, which keeps none.
func uploadRel(p Place, file string) string {
	folder, ok := p.Uploads()
	if !ok {
		return "" // no one's: it keeps no uploads
	}
	return folder + "/" + file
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
// as git names it), as uploadRel makes one: a file straight in the shared
// _assets/, a user's spaces/~/<user>/_assets/ or a group's
// spaces/<group>/_assets/, by a name an upload can have. ok false for any
// other file, a task's files among them (_tasks/files/<id>/_assets/).
func (wk *Wiki) UploadOf(rel string) (Place, string, bool) {
	name := BaseName(rel)
	p := wk.PlaceOf(rel)
	if _, keeps := p.Uploads(); !keeps || !UploadNamed(name) || uploadRel(p, name) != rel {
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

// UploadURL: the URL of file in a place's uploads, as a markdown link takes
// it: percent-encoded (mdtext.PathURL), since a space in a link's target ends the
// link and a bracket may ("My Deck (v2).pdf"); a personal space's by its
// name (/spaces/~alice/_assets/…, AddressFolder), where it is kept in
// spaces/~/alice/_assets/. "" for no one's, which keeps none.
func UploadURL(p Place, file string) string {
	if uploadRel(p, file) == "" {
		return "" // no one's: it keeps no uploads
	}
	if p.Shared() {
		return mdtext.PathURL("_assets", file)
	}
	return mdtext.PathURL(append(strings.Split(p.AddressFolder(), "/"), "_assets", file)...)
}

// EncodeUploadLinks: text with the links to uploads that are written with
// the file's name as it is, spaces and all (SpacedUploadRE), percent-encoded,
// so they are links (code aside). The text on disk stays as written.
func EncodeUploadLinks(text string) string {
	if !strings.Contains(text, "_assets/") {
		return text
	}
	masked, stash := mdtext.MaskCode(text)
	fixed := place.SpacedUploadRE.ReplaceAllStringFunc(masked, func(m string) string {
		g := place.SpacedUploadRE.FindStringSubmatch(m)
		if !strings.Contains(g[2], " ") {
			return m
		}
		target, err := url.PathUnescape(g[2]) // what is encoded already stays so
		if err != nil {
			target = g[2]
		}
		return g[1] + mdtext.PathURL(target)[1:] + g[3]
	})
	if fixed == masked {
		return text
	}
	return mdtext.UnmaskCode(fixed, stash)
}

// UploadPath: the file name is in the uploads of p (uploadDir), and ok
// false for a name that is no file of theirs: every door to an upload asks
// here, the routes that serve one and write one, an assistant's read_file
// and upload_file, a page's files taken along when it moves (shareUploads).
// A name is one plain part: no '/' nor '\' (a folder's end on Windows,
// which would lead out of the folder), not a dot file ("..", ".git"), no
// end in '.' or ' ' (which Windows drops: pagePart). And the file is the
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
	if _, keeps := p.Uploads(); !keeps || !UploadNamed(name) || wk.Settings().TasksClosed(p) {
		return "", false
	}
	path := filepath.Join(wk.wikiRoot(), filepath.FromSlash(wk.keptRel(p, name)))
	if ResolvePath(path) != path {
		return "", false
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return "", false // a link that leads nowhere: a write would go through it
	}
	return path, true
}

// MediaType is a file name's media type without parameters
// ("application/octet-stream" when unknown).
func MediaType(name string) string {
	t, _, err := mime.ParseMediaType(mime.TypeByExtension(strings.ToLower(filepath.Ext(name))))
	if err != nil || t == "" {
		return "application/octet-stream"
	}
	return t
}

// Types Go may not know without the system's mime.types (the container has
// none), so uploads of them are shown inline.
func init() {
	for ext, t := range map[string]string{
		".txt": "text/plain; charset=utf-8", ".bmp": "image/bmp", ".ico": "image/vnd.microsoft.icon",
		".tif": "image/tiff", ".tiff": "image/tiff", ".heic": "image/heic",
		".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".ogg": "audio/ogg", ".oga": "audio/ogg",
		".opus": "audio/opus", ".wav": "audio/x-wav", ".flac": "audio/flac", ".aac": "audio/aac",
		".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm", ".mov": "video/quicktime",
		".mkv": "video/x-matroska", ".ogv": "video/ogg", ".md": "text/markdown",
	} {
		_ = mime.AddExtensionType(ext, t)
	}
}

// uploadExts: the extensions of common pasted types, where the system's
// table has several (or none).
var uploadExts = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/gif": ".gif",
	"image/webp": ".webp", "image/svg+xml": ".svg", "text/plain": ".txt"}

// UploadExt is the extension for a media type (".bin" when unknown): what
// a pasted file without a name is saved as.
func UploadExt(mimeType string) string {
	t, _, _ := mime.ParseMediaType(mimeType)
	if ext, ok := uploadExts[t]; ok {
		return ext
	}
	if exts, _ := mime.ExtensionsByType(t); len(exts) > 0 {
		return exts[0]
	}
	return ".bin"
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
	wk.added(size)
	// Written; a commit that fails is said, as for any write (NotCommitted).
	return NotCommitted(wk.GitCommit(user.Name, commitwords.FileUploaded.Say(name)+via, dest))
}

// FreeUploadName: filename, or with a number before its extension
// (deck-2.pdf, deck-3.pdf …) when the place's uploads have a file of that name:
// an upload that asks nobody (an assistant's) never replaces a file.
func (wk *Wiki) FreeUploadName(owner Place, filename string) string {
	stem, ext := filename, Suffix(filename)
	stem = strings.TrimSuffix(stem, ext)
	name := filename
	for n := 2; Exists(filepath.Join(wk.uploadDir(owner), name)); n++ {
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	return name
}

// UploadName: the name an upload is kept under, from the one it came with:
// its last part, if it is a name an upload can have (UploadNamed). "" for
// none.
func UploadName(name string) string {
	if name = BaseName(strings.TrimSpace(name)); !UploadNamed(name) {
		return ""
	}
	return name
}

// UploadNamed: name is one an upload can have (UploadPath): one plain
// part, no '/' nor '\\' nor NUL, no line break or other control
// character (as a page's name: SafePath), not a dot file ("..", ".git"
// and friends), no end in '.' or ' ' and no device's name (plainPart). A ':'
// stays: screenshots are named by the time, and Zonewiki runs on no system
// that minds.
func UploadNamed(name string) bool {
	return name != "" && !strings.ContainsAny(name, "/\\\x00") && !strings.ContainsFunc(name, mdtext.BadNameRune) &&
		!strings.HasPrefix(name, ".") && plainPart(name)
}

// BaseName is a slash-separated path's last part ("" for ".").
func BaseName(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	if p == "." {
		return ""
	}
	return p
}

// Suffix is a file name's extension: "" for
// ".bashrc", "." for "name.".
func Suffix(name string) string {
	i := strings.LastIndex(name, ".")
	if i <= 0 || strings.Trim(name, ".") == "" {
		return ""
	}
	return name[i:]
}
