// What the tasks keep of a space beside its folder, dropped when the space
// is deleted for good (the spaces' DropSpacePlaces): its line of the mark
// of the task files, and its task archives' saved docs.

package tasks

import (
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

// DropTasksMark: the line of the store key taken out of the mark of the
// task files (tasksUnchecked), and the commit the mark is to follow next
// (NoteTaskCommit) forgotten; every other line as it is. A mark that can't
// be read, or has a line that isn't the mark's, is an error and stays.
// Takes the mark's own lock.
func (tk *Tasks) DropTasksMark(key storage.StoreKey) error {
	tk.tasksSetUp.Lock()
	defer tk.tasksSetUp.Unlock()
	delete(tk.tasksSetUp.commits, key)
	b, err := os.ReadFile(tk.TasksCheckedPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("the mark of the task files can't be read: %w", err)
	}
	var kept strings.Builder
	dropped := false
	for line := range strings.Lines(string(b)) {
		token, ok := strings.CutPrefix(strings.TrimSpace(line), strings.TrimSpace(tasksCheckedLine))
		v, parsed := storage.ParseVersionAt(token)
		if !ok || !parsed {
			return errors.New("the mark of the task files (tasks-checked) has a line that isn't the mark's")
		}
		if v.Store == key {
			dropped = true
			continue
		}
		kept.WriteString(line)
	}
	if !dropped {
		return nil
	}
	if err := atomicfile.WriteDurable(tk.TasksCheckedPath(), kept.String(), 0); err != nil {
		return fmt.Errorf("the mark of the task files can't be written: %w", err)
	}
	return nil
}

// DropArchiveDocs: the docs saved of the task archives below the space
// key's folder (SaveArchiveDocs) deleted. A file's name says nothing of
// whose it is, so each is read for its path; one that can't be read or
// names none is an error and stays, the others looked at all the same.
// Without a lock: each file is written whole into place.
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
		rel, err := savedDocsOf(file)
		if err == nil && strings.HasPrefix(rel, string(key)+"/") {
			err = os.Remove(file)
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("a task archive's search file can't be read or deleted (a cache: the file may be deleted): %w", err))
		}
	}
	return errors.Join(errs...)
}

// savedDocsOf: the rel of the archive whose docs the file holds.
func savedDocsOf(file string) (rel string, err error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var saved savedTaskDocs
	if err := gob.NewDecoder(f).Decode(&saved); err != nil || saved.Path == "" {
		return "", fmt.Errorf("%s doesn't say whose it is", file)
	}
	return saved.Path, nil
}
