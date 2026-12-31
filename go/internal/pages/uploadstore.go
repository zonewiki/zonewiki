// Storing an upload (StoreUpload, StoreFreeUpload): its bytes landed by
// the store in one landing (LandFiles), resting on what its "replace?"
// question saw (UploadSeen).

package pages

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// StoreUpload writes an upload to a place's uploads and commits it as
// user, the commit's message ending with via (" (MCP)" for a tool's), in
// one landing (LandFiles): its bytes read from src by the store, whole or
// not at all. The caller found the place user's (UploadPlace,
// TaskUploadPlace); one they don't write in (an ended space) refuses
// here, for every door (MayUpload). A wiki with no room for it refuses
// (CheckRoom). It rests on seen: a file at the name that isn't the one
// seen (one put there since, or any where seen is UploadSeen{}) refuses
// it as uploaded meanwhile (UploadedMeanwhile), nothing written. What the
// file seen holds uncommitted (put there or changed by hand, or left by a
// commit that failed) is committed first, so its bytes stay in the history;
// one git takes nothing of is refused (replaceRefused), nothing written, and
// so where the look or that commit fails. What the
// store can't look at at its name refuses it too (MsgUploadUnwritable),
// never read as nothing there. An upload to a task waits for a move or a
// delete of the task and is asked again after it (holdTaskUploads).
func (pg *Pages) StoreUpload(ph shared.PagesHeld, user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via commitwords.Subject, seen shared.UploadSeen) error {
	if err := pg.CheckHeld(ph, "StoreUpload"); err != nil {
		return err
	}
	release, err := pg.holdTaskUploads(user, owner)
	if err != nil {
		return err
	}
	defer release()
	return pg.landUpload(ph, user, owner, filename, src, via, seen)
}

// holdTaskUploads: for a task's place (PlaceOfTask), the task files' lock
// taken, until release: a task's move, which takes its files along, and
// its delete hold it from their read to their commit, so the task stays in
// the space the upload lands in. The door chose that space before it waited
// (TaskUploadPlace), so whether user sees the task there is asked again here:
// no more (moved to any other space, deleted, in a file that can't be read)
// refuses as not found, the lock let go. The file never follows the task,
// whose new space may be a wider one than it was sent to, nor goes to
// another task of the id. Any other place: nothing
// taken, as the page lock the caller holds keeps it. The lock order's: the
// page lock, then this, then the store's.
func (pg *Pages) holdTaskUploads(user access.Asker, owner place.Place) (release func(), err error) {
	if !owner.ATasks() {
		return func() {}, nil
	}
	pg.TaskFiles.Lock()
	if !pg.Sees(owner, user) {
		pg.TaskFiles.Unlock()
		return nil, refusal.RefuseAs(refusal.RefusedNotFound, msgUploadTaskGone)
	}
	return pg.TaskFiles.Unlock, nil
}

// landUpload: StoreUpload, its place held (holdTaskUploads).
func (pg *Pages) landUpload(ph shared.PagesHeld, user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via commitwords.Subject, seen shared.UploadSeen) error {
	if err := pg.MayUpload(user, owner); err != nil {
		return err
	}
	rel, ok := pg.UploadPath(owner, filename)
	if !ok {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("an upload's size can't be told: %w", err)
	}
	name := filename
	if !owner.Shared() {
		name = pg.KeptRel(owner, filename)
	}
	path := filepath.Join(pg.WikiRoot(), filepath.FromSlash(rel))
	// What it adds: its size, less the file's it replaces.
	added := size
	var before shared.FileWrites
	switch info, err := pg.FileStore().Stat(context.Background(), rel); {
	case errors.Is(err, storage.ErrNotExist):
	case err != nil:
		return uploadRefusal(rel, filename, err)
	default:
		added -= info.Size
		if info.At == seen.At { // else the landing refuses: not the file seen
			before.First = func() error {
				if _, err := pg.keepHeld(ph, rel, path, name); err != nil {
					return uploadRefusal(rel, filename, err)
				}
				return nil
			}
		}
	}
	if err := pg.CheckRoom(added); err != nil {
		return err
	}
	body := func(w io.Writer) error { // once a try: from its start each time
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return err
		}
		_, err := io.Copy(w, src)
		return err
	}
	file := shared.FileLand{Path: path, Body: body, Size: size, At: seen.At}
	written, _, err := pg.LandFiles(ph, []shared.FileLand{file}, before, store.Landing{User: user.Name, Message: commitwords.FileUploaded.Say(name) + via, Restores: !seen.At.IsZero()})
	if len(written) > 0 {
		pg.Added(added)
	}
	if pg.ChangedMeanwhile(err) {
		return refusal.RefuseAs(refusal.RefusedExists, msgUploadedMeanwhile, filename)
	}
	return replaceRefused(pg.IgnoredSaid(user, err))
}

// replaceRefused: err, of an upload over a file git takes nothing of
// (IgnoredSaid's), with what its user can do; any other as it is.
func replaceRefused(err error) error {
	if !errors.Is(err, access.ErrIgnored) {
		return err
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgUploadOverIgnored, err.Error())
}

// SeeUpload: whether a file has the name filename in the uploads of p, as
// the store has it (Files.Stat), and what a write over it rests on.
// A name UploadPath refuses is refused as a bad name; the store's error
// for a link there or on the way, a folder, or what it can't look at is
// logged and refused as StoreUpload refuses it (uploadRefusal: "can't be
// written now"), so every door answers it alike: never "not there".
func (pg *Pages) SeeUpload(p place.Place, filename string) (seen shared.UploadSeen, there bool, err error) {
	rel, ok := pg.UploadPath(p, filename)
	if !ok {
		return shared.UploadSeen{}, false, refusal.Refuse(msgUploadBadName, filename)
	}
	info, err := pg.FileStore().Stat(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return shared.UploadSeen{}, false, nil
	case err != nil:
		return shared.UploadSeen{}, false, uploadRefusal(rel, filename, err)
	}
	return shared.UploadSeen{At: info.At}, true, nil
}

// UploadedMeanwhile: err is StoreUpload's for a file at the name that
// isn't the one its "replace?" question saw: nothing written; the door
// asks again.
// Open to the doors as a pure function of an error.
//
//zone:door
func UploadedMeanwhile(err error) bool {
	pe, ok := refusal.RefusalOf(err)
	return ok && pe.Kind == refusal.RefusedExists
}

// uploadRefusal: the refusal of an upload to filename (at rel) for err,
// the store's answer at its name: a name no upload can have as such, else
// (a link, a folder, what can't be looked at) logged and said as one that
// can't be written now, never as a bad name; a closed store in the words
// every write there gets (pagefiles.StoreAway).
func uploadRefusal(rel, filename string, err error) error {
	if errors.Is(err, shared.ErrNoUpload) {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	oplog.Logf("an upload to %s can't be written: %v", rel, err)
	if errors.Is(err, storage.ErrStoreAway) {
		return pagefiles.StoreAway(err)
	}
	return refusal.Refuse(msgUploadUnwritable, filename)
}

// StoreFreeUpload: StoreUpload of an upload that asks nobody (an
// assistant's, by its token or upload_file) at a free name
// (FreeUploadName), never over a file: one put at that name meanwhile
// gets the next free name once, then refuses. A task's is looked for and
// landed under one hold (holdTaskUploads). The name it was stored as.
func (pg *Pages) StoreFreeUpload(ph shared.PagesHeld, user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via commitwords.Subject) (string, error) {
	if err := pg.CheckHeld(ph, "StoreFreeUpload"); err != nil {
		return "", err
	}
	release, err := pg.holdTaskUploads(user, owner)
	if err != nil {
		return "", err
	}
	defer release()
	for try := 1; ; try++ {
		name, err := pg.freeUploadName(owner, filename)
		if err != nil {
			return "", err // SeeUpload's refusal
		}
		err = pg.landUpload(ph, user, owner, name, src, via, shared.UploadSeen{})
		if try == 2 || !UploadedMeanwhile(err) {
			return name, err
		}
	}
}

// freeUploadName: filename, or with a number before its extension
// (deck-2.pdf, deck-3.pdf …) when the place's uploads have a file of that
// name (SeeUpload): an upload that asks nobody (an assistant's) never
// replaces a file. A name the store can't look at is SeeUpload's
// refusal, never "free".
func (pg *Pages) freeUploadName(owner place.Place, filename string) (string, error) {
	stem, ext := filename, pagefiles.Suffix(filename)
	stem = strings.TrimSuffix(stem, ext)
	name := filename
	for n := 2; ; n++ {
		_, there, err := pg.SeeUpload(owner, name)
		if err != nil || !there {
			return name, err
		}
		name = stem + "-" + strconv.Itoa(n) + ext
	}
}
