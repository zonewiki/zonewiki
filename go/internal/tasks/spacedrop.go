// What the tasks keep of a space beside its folder, dropped when the space
// is deleted for good (the spaces' DropSpacePlaces): its task archives'
// saved docs.

package tasks

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
)

// DropArchiveDocs: the docs saved of the task archives below the space
// key's folder (SaveArchiveDocs) deleted. A file's name says nothing of
// whose it is, so each is read for its path. One that says none is damaged
// and deleted too, whosever it was: it is made anew from the archive at the
// next look at the tasks. One that can't be read or deleted is an error and
// stays, the others looked at all the same. Without a lock: each file is
// written whole into place. The folder is synced even where nothing went:
// a run before may have failed at that.
func (tk *Tasks) DropArchiveDocs(key storage.StoreKey) error {
	dir := tk.StatePath("index", "tasks")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the task archives' search files can't be listed: %w", err)
	}
	var errs []error
	for _, e := range entries {
		if filepath.Ext(e.Name()) != ".gob" {
			continue
		}
		file := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(file)
		if err == nil || errors.Is(err, fs.ErrNotExist) { // not there: a link that leads nowhere, or gone since
			err = nil
			if rel, ok := savedDocsOf(b); !ok || strings.HasPrefix(rel, string(key)+"/") {
				err = os.Remove(file)
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, fmt.Errorf("a task archive's search file can't be read or deleted (a cache: the file may be deleted): %w", err))
		}
	}
	if err := atomicfile.SyncDirs(tk.Cfg.Data, dir); err != nil {
		errs = append(errs, fmt.Errorf("the task archives' search files can't be synced: %w", err))
	}
	return errors.Join(errs...)
}

// savedDocsOf: the rel of the archive whose docs a file with the bytes b
// holds; ok false where they don't say.
func savedDocsOf(b []byte) (rel string, ok bool) {
	var saved savedTaskDocs
	err := gob.NewDecoder(bytes.NewReader(b)).Decode(&saved)
	return saved.Path, err == nil && saved.Path != ""
}
