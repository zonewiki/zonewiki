// Uploads: _assets/ of the page's space (main/_assets/, a private page's
// in ~/<user>/home/_assets/, a group's in <group>/_assets/, a task's in
// _tasks/files/<id>/_assets/ of its space's folder): where a file is kept
// and under what name, and how it is written; served and saved in the browser by uploadsweb.go.

package shared

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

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
func (sh *Shared) UploadPlace(user access.Asker, page string) (place.Place, bool) {
	page = strings.Trim(page, "/")
	p := sh.PlaceOf(page)
	if page == "" {
		p = place.Everyone() // no page: the main space's, as a page outside spaces/
	} else if p.WikiGuide() {
		p = place.Everyone() // the wiki's guide keeps no uploads: its folder's, the main space's
	}
	if _, keeps := p.Uploads(); keeps && sh.Sees(p, user) {
		return p, true
	}
	return place.Place{}, false
}

// TaskUploadPlace: where a file that user uploads for the task ref names is
// kept: with that task (PlaceOfTask), when they see it. An id alone
// (place.ParseTaskRef) names the one task of it they see; where they see
// two, or can't be told that there is one, it is refused, never put with the
// first: the file would be shown to that one's readers. isNew: the request
// says that the task isn't made yet; its id is the one its dialog made up,
// which the task then gets, and the first file for it makes the folder theirs
// until then (ClaimUnsaved), which then takes their files without isNew
// too. Not found, never why: not a task's id, or a task they don't see, or
// a folder that is another's or no one's (a task deleted for good), or,
// not isNew, an id no task has: a deleted task's isn't claimed, as its
// undo would find it taken.
func (sh *Shared) TaskUploadPlace(user access.Asker, ref string, isNew bool) (place.Place, error) {
	named := place.ParseTaskRef(ref)
	if named.Copy {
		if isNew || !sh.SeesTaskCopy(user, named.ID, named.Owner) {
			return place.Place{}, refusal.RefuseAs(refusal.RefusedNotFound, msgUploadNoTask)
		}
		return place.PlaceOfTask(named.ID, named.Owner), nil
	}
	copies, unread := sh.TaskCopies(user, ref)
	own := taskmodel.UserOwner(user.Name) // where a new task's files wait
	switch {
	case len(copies) == 1 && !unread:
		return place.PlaceOfTask(ref, copies[0]), nil
	case len(copies) > 0:
		var names []string
		for _, o := range copies {
			names = append(names, place.TaskRefText(ref, o))
		}
		return place.Place{}, refusal.RefuseAs(refusal.RefusedConflict, msgUploadWhichTask, strings.Join(names, ", "))
	case unread:
		return place.Place{}, refusal.RefuseAs(refusal.RefusedConflict, msgUploadTasksUnread)
	case sh.SeesTaskCopy(user, ref, own) || isNew && place.TaskFolderRE.MatchString(ref) && sh.ClaimUnsaved(user, ref):
		return place.PlaceOfTask(ref, own), nil
	}
	return place.Place{}, refusal.RefuseAs(refusal.RefusedNotFound, msgUploadNoTask)
}

// TaskUploadName: the name by which an upload ticket keeps the task that
// TaskUploadPlace found at p by ref: that task's with its space
// (place.TaskRefText), which means it alone also when another of its id is
// there once the ticket is spent. Taken from p, never by another look at the
// tasks: one that moved since keeps the name it was chosen by, which then
// reaches none. An id whose files wait in user's own space for a new task
// (OwnUnsaved) stays ref: the task may be made in any space.
func (sh *Shared) TaskUploadName(user access.Asker, ref string, p place.Place) string {
	id := place.ParseTaskRef(ref).ID
	if p.Copy == taskmodel.UserOwner(user.Name) && sh.OwnUnsaved(user, id) {
		return ref
	}
	return place.TaskRefText(id, p.Copy)
}

// UploadFor: the place and file an address of an upload means to user
// (Access.UploadAt, in any form). A task's by its id alone, which every
// task's text has, is the file of the task of it they see; of two they see,
// the first's in EveryOwner's order that has the file (taskUploadFor). ok
// false for a task's they don't see. Whether they see any other place is
// the caller's question (Sees), as whether the file is there is.
func (sh *Shared) UploadFor(user access.Asker, urlPath string) (p place.Place, file string, ok bool) {
	if at, is := place.ParseUploadPath(urlPath); is && at.Task != "" && !place.ParseTaskRef(at.Task).Copy {
		p, file = sh.taskUploadFor(user, at.Task, at.File), at.File
	} else if p, file, ok = sh.UploadAt(urlPath); !ok {
		return place.Place{}, "", false
	}
	if p.ATasks() && !sh.Sees(p, user) {
		return place.Place{}, "", false
	}
	return p, file, true
}

// taskUploadFor: whose task's file user means by the id alone: of the tasks
// they see the first that has it, else the first; with none, the files that
// wait in their own space. Only a file that isn't there leads on to the next
// task: one that can't be looked at stays that task's, never another's.
func (sh *Shared) taskUploadFor(user access.Asker, id, file string) place.Place {
	copies, _ := sh.TaskCopies(user, id)
	if len(copies) == 0 {
		return place.PlaceOfTask(id, taskmodel.UserOwner(user.Name))
	}
	for _, o := range copies {
		p := place.PlaceOfTask(id, o)
		if _, err := sh.StatUpload(p, file); !errors.Is(err, fs.ErrNotExist) {
			return p
		}
	}
	return place.PlaceOfTask(id, copies[0])
}

// carryTaskFiles: the files of each task a write filed under another
// owner go with it, from the folder of the space it left into its new
// space's (TaskFilesFolder; for a task first filed, from its dialog's
// uploader's own space, where its files waited: ClaimUnsaved), so that
// who sees the task sees them and no one else: each upload in it a move
// (Write.From) in the write's landing (taskfiles.Store.Carry), or a copy
// and the old file's removal (carriedUpload); none MayFail, so the task
// never lands without one of its files. A folder in the way there, or a
// file in a folder's, refuses the move before it is written
// (mayCarryTaskFiles); a file of an upload's name goes beside. A folder
// whose files can't all be listed refuses the write (never "no files");
// what the store names no upload (a link, a file beside _assets) stays,
// logged. A task whose id is no folder's name (TaskFilesFolder) keeps no
// files: none go with it, logged.
func (sh *Shared) carryTaskFiles(moved []taskfiles.Moved) ([]storage.Write, []storage.Expect, error) {
	var writes []storage.Write
	var expect []storage.Expect
	files := sh.FileStore()
	for _, m := range moved {
		from := m.From
		if m.New {
			var waits bool
			if from, waits = sh.UnsavedOwner(m.ID); !waits {
				continue
			}
		}
		src, named := place.TaskFilesFolder(from, m.ID)
		dest, _ := place.TaskFilesFolder(m.To, m.ID)
		if !named {
			// An id no folder is named (stored by hand, or a snapshot's): no files are
			// kept for it (KeptFolder), and "../../x" names none of a task's.
			oplog.Logf("the task %q has an id no folder is named: no files go with it", m.ID)
			continue
		}
		if src == dest {
			continue
		}
		var stays []string
		var carryErr error
		err := files.Entries(context.Background(), storage.Under(src), func(e storage.Entry) bool {
			if name, ok := place.UploadIn(e.Rel, pagefiles.UploadFolderPart); e.Kind == storage.KindLink || !ok || !pagefiles.UploadNamed(name) {
				stays = append(stays, e.Rel)
			} else {
				var w []storage.Write
				var x []storage.Expect
				w, x, carryErr = sh.carriedUpload(e, dest+strings.TrimPrefix(e.Rel, src), writes)
				writes, expect = append(writes, w...), append(expect, x...)
			}
			return carryErr == nil
		})
		if _, ok := refusal.RefusalOf(carryErr); ok {
			return nil, nil, carryErr
		} else if err == nil {
			err = carryErr
		}
		if err != nil {
			return nil, nil, fmt.Errorf("the files of the task %s can't all be listed or looked at to go with it: %w", m.ID, err)
		}
		if len(stays) > 0 {
			oplog.Logf("the files of the task %s that are no uploads stay in %s/: %v", m.ID, src, stays)
		}
	}
	return writes, expect, nil
}

// carriedUpload: what carries the upload e to the rel to (carryTaskFiles),
// writes what carries those before it:
// a move (Write.From) within its store where no file is at to; across
// stores, which no move crosses, or where one is, a copy of its bytes at
// to (a Body, its new store's part, the first) and its removal after (its
// old store's part). Each expects it as listed (e.At), so a file changed
// since is left, never taken away, and at to what was looked at now (a
// file there since refuses the move, nothing written).
// None MayFail: a copy that fails fails its part whole, the task's
// gain with it, so the move is refused before anything is written (the
// first part: store.LandSequence) and no task lands without its files;
// a removal that fails, or whose file changed, stops the change there for
// good: the old file stays beside its copy.
// A file at to lies in the task's own folder, so it is the task's (one a
// stopped move left there, or a hand): it
// is written over where its bytes are e's (it may be in no version, which
// only a write of the change is held to before e goes), else kept beside
// under a free name (movedAside), e's bytes at to, the name the task
// links: never refused for good. Copies then within one store too: two
// moves, to's beside and e's to to, would name to twice, which a landing
// refuses (storage.NamedTwice). An error where to can't be looked at.
func (sh *Shared) carriedUpload(e storage.Entry, to string, writes []storage.Write) ([]storage.Write, []storage.Expect, error) {
	files := sh.FileStore()
	copied := storage.Write{Rel: to, Body: sh.FileBody(e.Rel), Size: e.Size}
	removed, listed := storage.Write{Rel: e.Rel}, storage.Expect{Rel: e.Rel, At: e.At}
	there, err := files.Stat(context.Background(), to)
	if errors.Is(err, storage.ErrNotExist) {
		free := []storage.Expect{{Rel: to}, listed}
		from, _, fromOK := sh.StoreOf(e.Rel)
		if into, _, intoOK := sh.StoreOf(to); from == into && fromOK == intoOK { // a rel in no store is never in one with a rel in one
			return []storage.Write{{Rel: to, From: e.Rel}}, free, nil
		}
		return []storage.Write{copied, removed}, free, nil
	} else if err != nil {
		return nil, nil, err
	}
	same, err := SameUploadBytes(files, e.Rel, to)
	if err != nil {
		return nil, nil, err
	}
	stays := storage.Expect{Rel: to, At: there.At}
	if same {
		oplog.Logf("the task's upload %s finds a file of the task there, the same bytes: written again", to)
		return []storage.Write{copied, removed}, []storage.Expect{stays, listed}, nil
	}
	aside, err := movedAside(files, to, e.Rel, writes)
	if err != nil {
		return nil, nil, err
	}
	oplog.Logf("the task's upload %s finds a file of the task there, other bytes: that one kept as %s", to, aside)
	// Bodies both, read as they are placed in this order (taskLanding.with):
	// the old bytes beside before the moving ones take their name.
	return []storage.Write{{Rel: aside, Body: sh.FileBody(to), Size: there.Size}, copied, removed}, []storage.Expect{{Rel: aside}, stays, listed}, nil
}

// FileBody: a Body (storage.Write) copying the bytes of the wiki's file
// rel, streamed, none held whole. Each try opens it in the wiki's stores
// as they are then, not as they were when the landing was planned. A
// file that can't be opened or read refuses the landing, never "nothing
// to copy".
func (sh *Shared) FileBody(rel string) func(io.Writer) error {
	return func(w io.Writer) error {
		in, err := sh.FileStore().Open(context.Background(), rel)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		_, err = io.Copy(w, in)
		return err
	}
}

// movedAside: a free name beside rel (its stem, "-2", "-3"…, its
// suffix), for an old upload kept beside the one moved there from from
// (carriedUpload): one no file has beside from either, as that file moves
// along and takes its name, and none of writes, what the move writes so
// far; an error where a name can't be looked at. Where the store lets no
// name be so long, the stem loses whole characters from its end until it
// does (asideStem), so two uploads may come to one name: hence writes.
func movedAside(files storage.Files, rel, from string, writes []storage.Write) (string, error) {
	name := path.Base(rel)
	ext := pagefiles.Suffix(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; ; {
		aside := stem + "-" + strconv.Itoa(n) + ext
		free, err := asideFree(files, aside, rel, from, writes)
		switch {
		case errors.Is(err, syscall.ENAMETOOLONG) && stem != "":
			stem, ext = asideStem(stem, ext)
		case err != nil:
			return "", err
		case free:
			return path.Dir(rel) + "/" + aside, nil
		default:
			n++
		}
	}
}

// asideStem: stem and the suffix ext of a name too long for its store,
// the stem without its last character; where that was its only one, the
// whole name without its last character and no suffix ("1. A long
// title…", whose suffix is nearly all of it).
func asideStem(stem, ext string) (string, string) {
	if _, last := utf8.DecodeLastRuneInString(stem); last < len(stem) {
		return stem[:len(stem)-last], ext
	}
	whole := stem + ext
	_, last := utf8.DecodeLastRuneInString(whole)
	return whole[:len(whole)-last], ""
}

// asideFree: no file beside rel nor beside from has the name aside, and
// none of writes puts one beside rel (movedAside); an error where that
// can't be looked at.
func asideFree(files storage.Files, aside, rel, from string, writes []storage.Write) (bool, error) {
	beside := path.Dir(rel) + "/" + aside
	for _, at := range []string{beside, path.Dir(from) + "/" + aside} {
		if _, err := files.Stat(context.Background(), at); err == nil {
			return false, nil
		} else if !errors.Is(err, storage.ErrNotExist) {
			return false, err
		}
	}
	return !slices.ContainsFunc(writes, func(w storage.Write) bool { return w.Rel == beside }), nil
}

// KeptRel: file in a place's uploads, as its path in the wiki where it is
// kept (KeptFolder: a task's in its space's folder); "" for no one's.
func (sh *Shared) KeptRel(p place.Place, file string) string {
	folder, ok := sh.KeptFolder(p)
	if !ok {
		return ""
	}
	return folder + "/" + file
}

// UploadOf: the place and name of the upload at rel (a path in the wiki,
// as git names it), as pagefiles.UploadRel makes one: a file straight in main/_assets/,
// a user's ~/<user>/home/_assets/ or a group's <group>/_assets/, by a name an upload can have. ok false for any
// other file, a task's files among them (_tasks/files/<id>/_assets/).
func (sh *Shared) UploadOf(rel string) (place.Place, string, bool) {
	name := pagefiles.BaseName(rel)
	p := sh.PlaceOf(rel)
	if _, keeps := p.Uploads(); !keeps || !pagefiles.UploadNamed(name) || pagefiles.UploadRel(p, name) != rel {
		return place.Place{}, "", false
	}
	return p, name, true
}

// MayUndoUpload: rel is an upload (UploadOf) that user may take away or
// put back, as Undo does: they see it and may upload there (UploadPlace),
// and write in its place (Writes).
func (sh *Shared) MayUndoUpload(user access.Asker, rel string) bool {
	p, _, ok := sh.UploadOf(rel)
	if !ok || !sh.Writes(p, user) || !sh.CanSeePath(user, rel) {
		return false
	}
	q, ours := sh.UploadPlace(user, rel)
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
// the wiki, is no upload; a writer lands the file as a Write, whose rel
// the store refuses through a link.
func (sh *Shared) UploadPath(p place.Place, name string) (string, bool) {
	if !pagefiles.UploadNamed(name) || sh.Settings().TasksClosed(p) {
		return "", false
	}
	rel := sh.KeptRel(p, name) // "" for a place that keeps none (KeptFolder)
	return rel, rel != ""
}

// ErrNoUpload: a name UploadPath gives no file for, as "not there" (so a
// door that answers 404 for one says nothing of whether it is).
// Open to pages, which answers it.
//
//zone:door pages
var ErrNoUpload = fmt.Errorf("no upload by that name: %w", fs.ErrNotExist)

// OpenUpload: the file name in the uploads of p (UploadPath), opened
// through the store (Files.Open: no link on the way or at its place, a
// regular file), as an fs.File whose Stat says its name, size and time
// and which seeks (a range served from it). An error wrapping
// fs.ErrNotExist where it isn't there or isn't theirs, or a folder is at
// its name (no upload either: readerError); any other error where the
// store couldn't open it (unreadable, a link on the way), never read as
// "not there".
func (sh *Shared) OpenUpload(p place.Place, name string) (fs.File, error) {
	rel, ok := sh.UploadPath(p, name)
	if !ok {
		return nil, ErrNoUpload
	}
	f, err := sh.FileStore().Open(context.Background(), rel)
	if err != nil {
		return nil, readerError(err)
	}
	return storedFile{f}, nil
}

// StatUpload: OpenUpload's file without its bytes: its name, size and
// time; its errors as OpenUpload's.
func (sh *Shared) StatUpload(p place.Place, name string) (fs.FileInfo, error) {
	rel, ok := sh.UploadPath(p, name)
	if !ok {
		return nil, ErrNoUpload
	}
	info, err := sh.FileStore().Stat(context.Background(), rel)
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
func (sh *Shared) MayUpload(user access.Asker, owner place.Place) error {
	if !sh.Writes(owner, user) {
		return refusal.RefuseSaid(refusal.RefusedReadOnly, sh.WriteRefused(user, owner))
	}
	return nil
}

// UploadSeen: what the upload request's own look saw at its name
// (SeeUpload): the stamp of the file there, the zero one for none. The
// upload rests on it (StoreUpload): a file put there or changed between that
// look and the write is not written over. The "replace?" dialog's answer
// carries no stamp: its overwrite=1 request looks again. UploadSeen{}:
// nothing is to be there.
// Open to the doors as a type they hand on.
//
//zone:door
type UploadSeen struct{ At storage.Stamp }

// SameUploadBytes: the files a and b (rels) hold the same bytes, each read
// through the store (files) a piece at a time, none held whole; an error
// where either can't be read, never "different" nor "the same" then.
// Open to pages, whose moves compare uploads by it.
//
//zone:door pages
func SameUploadBytes(files storage.Files, a, b string) (bool, error) {
	ctx := context.Background()
	fa, err := files.Open(ctx, a)
	if err != nil {
		return false, err
	}
	defer func() { _ = fa.Close() }()
	fb, err := files.Open(ctx, b)
	if err != nil {
		return false, err
	}
	defer func() { _ = fb.Close() }()
	if fa.Info().Size != fb.Info().Size {
		return false, nil
	}
	ba, bb := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		na, errA := io.ReadFull(fa, ba)
		nb, errB := io.ReadFull(fb, bb)
		if !bytes.Equal(ba[:na], bb[:nb]) {
			return false, nil
		}
		for _, err := range []error{errA, errB} {
			if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
				return false, err
			}
		}
		if errA != nil || errB != nil {
			return errA != nil && errB != nil, nil
		}
	}
}
