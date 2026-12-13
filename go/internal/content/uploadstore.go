// Storing an upload (StoreUpload, StoreFreeUpload): its bytes landed by
// the store in one landing (landFiles), resting on what its "replace?"
// question saw (UploadSeen).

package content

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
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// StoreUpload writes an upload to a place's uploads and commits it as
// user, the commit's message ending with via (" (MCP)" for a tool's), in
// one landing (landFiles): its bytes read from src by the store, whole or
// not at all. The caller found the place user's (UploadPlace,
// TaskUploadPlace); one they don't write in (an ended space) refuses
// here, for every door (MayUpload). A wiki with no room for it refuses
// (CheckRoom). It rests on seen: a file at the name that isn't the one
// seen (one put there since, or any where seen is UploadSeen{}) refuses
// it as uploaded meanwhile (UploadedMeanwhile), nothing written. What the
// store can't look at at its name refuses it too (msgUploadUnwritable),
// never read as nothing there.
func (cn *Content) StoreUpload(user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via string, seen UploadSeen) error {
	if err := cn.MayUpload(user, owner); err != nil {
		return err
	}
	rel, ok := cn.UploadPath(owner, filename)
	if !ok {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	size, err := src.Seek(0, io.SeekEnd)
	if err != nil {
		return fmt.Errorf("an upload's size can't be told: %w", err)
	}
	// What it adds: its size, less the file's it replaces.
	added := size
	switch info, err := cn.FileStore().Stat(context.Background(), rel); {
	case errors.Is(err, storage.ErrNotExist):
	case err != nil:
		return uploadRefusal(rel, filename, err)
	default:
		added -= info.Size
	}
	if err := cn.CheckRoom(added); err != nil {
		return err
	}
	name := filename
	if !owner.Shared() {
		name = cn.keptRel(owner, filename)
	}
	body := func(w io.Writer) error { // once a try: from its start each time
		if _, err := src.Seek(0, io.SeekStart); err != nil {
			return err
		}
		_, err := io.Copy(w, src)
		return err
	}
	file := fileLand{path: filepath.Join(cn.WikiRoot(), filepath.FromSlash(rel)), body: body, size: size, at: seen.at}
	written, _, err := cn.landFiles(user, []fileLand{file}, fileWrites{}, store.Landing{User: user.Name, Message: commitwords.FileUploaded.Say(name) + via})
	if len(written) > 0 {
		cn.Added(added)
	}
	if cn.ChangedMeanwhile(err) {
		return refusal.RefuseAs(refusal.RefusedExists, msgUploadedMeanwhile, filename)
	}
	return err
}

// SeeUpload: whether a file has the name filename in the uploads of p, as
// the store has it (Files.Stat), and what a write over it rests on.
// A name UploadPath refuses is refused as a bad name; the store's error
// for a link there or on the way, a folder, or what it can't look at is
// logged and refused as StoreUpload refuses it (uploadRefusal: "can't be
// written now"), so every door answers it alike: never "not there".
func (cn *Content) SeeUpload(p place.Place, filename string) (seen UploadSeen, there bool, err error) {
	rel, ok := cn.UploadPath(p, filename)
	if !ok {
		return UploadSeen{}, false, refusal.Refuse(msgUploadBadName, filename)
	}
	info, err := cn.FileStore().Stat(context.Background(), rel)
	switch {
	case errors.Is(err, storage.ErrNotExist):
		return UploadSeen{}, false, nil
	case err != nil:
		return UploadSeen{}, false, uploadRefusal(rel, filename, err)
	}
	return UploadSeen{info.At}, true, nil
}

// UploadedMeanwhile: err is StoreUpload's for a file at the name that
// isn't the one its "replace?" question saw: nothing written; the door
// asks again.
func UploadedMeanwhile(err error) bool {
	pe, ok := refusal.RefusalOf(err)
	return ok && pe.Kind == refusal.RefusedExists
}

// uploadRefusal: the refusal of an upload to filename (at rel) for err,
// the store's answer at its name: a name no upload can have as such, else
// (a link, a folder, what can't be looked at) logged and said as one that
// can't be written now, never as a bad name.
func uploadRefusal(rel, filename string, err error) error {
	if errors.Is(err, errNoUpload) {
		return refusal.Refuse(msgUploadBadName, filename)
	}
	oplog.Logf("an upload to %s can't be written: %v", rel, err)
	return refusal.Refuse(msgUploadUnwritable, filename)
}

// StoreFreeUpload: StoreUpload of an upload that asks nobody (an
// assistant's, by its token or upload_file) at a free name
// (freeUploadName), never over a file: one put at that name meanwhile
// gets the next free name once, then refuses. The name it was stored as.
func (cn *Content) StoreFreeUpload(user access.Asker, owner place.Place, filename string, src io.ReadSeeker, via string) (string, error) {
	for try := 1; ; try++ {
		name, err := cn.freeUploadName(owner, filename)
		if err != nil {
			return "", err // SeeUpload's refusal
		}
		err = cn.StoreUpload(user, owner, name, src, via, UploadSeen{})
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
func (cn *Content) freeUploadName(owner place.Place, filename string) (string, error) {
	stem, ext := filename, pagefiles.Suffix(filename)
	stem = strings.TrimSuffix(stem, ext)
	name := filename
	for n := 2; ; n++ {
		_, there, err := cn.SeeUpload(owner, name)
		if err != nil || !there {
			return name, err
		}
		name = stem + "-" + strconv.Itoa(n) + ext
	}
}
