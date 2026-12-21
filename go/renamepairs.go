// The rename-pair resume: one journalled rename taken on as the folder
// has it, whichever command's journal lists it (the format's switch; the
// adopt's).
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
)

// renameCaller: what the command taking a journal's renames on brings:
// its archive (the folder, from the data folder in slash form, whose
// renames' targets get owner-only folders: the old tree may be private),
// its name for the refusals ("the format"), and its fault-point callback.
type renameCaller struct {
	archive string
	command string
	point   func(step, at string) error
}

// takeRenamePair: the journal's rename i taken on as the folder has it:
// the source there and the target not, renamed (the target's folder
// made, owner-only in the caller's archive) and both folders synced; the
// source gone and the target there, done. Both there is done only where
// the source is what a later rename put there (renameRefilled: the new
// .zone/config over the old one archived); else, and where neither is
// there, an error naming both: something not the journal's is in the way.
func takeRenamePair(data string, rs []formatRename, i int, by renameCaller) error {
	rn := rs[i]
	from, to := filepath.Join(data, filepath.FromSlash(rn.From)), filepath.Join(data, filepath.FromSlash(rn.To))
	fromThere, err := pathThere(from)
	if err != nil {
		return err
	}
	toThere, err := pathThere(to)
	if err != nil {
		return err
	}
	switch {
	case !fromThere && toThere, fromThere && toThere && renameRefilled(data, rs, i):
		return nil
	case fromThere && toThere:
		return fmt.Errorf("%s and %s are both there, and %s is none of %s's: move it away, then run %s again", from, to, to, by.command, by.command)
	case !fromThere:
		return fmt.Errorf("neither %s nor %s is there: %s can't tell where it went", from, to, by.command)
	}
	if err := by.point("rename "+rn.From, rn.To); err != nil {
		return err
	}
	mode := fs.FileMode(0o777)
	if strings.HasPrefix(rn.To, by.archive+"/") {
		mode = 0o700
	}
	if err := os.MkdirAll(filepath.Dir(to), mode); err != nil {
		return err
	}
	if err := by.point("rename "+rn.From+" (its folder made)", filepath.Dir(rn.To)); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return atomicfile.SyncDirs(data, from, to)
}

// renameRefilled: the source of rename i is what a later rename of rs
// put there (its target, or a folder above it), that rename done: its
// source gone; or, that rename not yet done, folders alone that its
// MkdirAll made above its target before a kill (madeFoldersOnly).
// Renames run in order, so rename i was done before it.
func renameRefilled(data string, rs []formatRename, i int) bool {
	for _, later := range rs[i+1:] {
		if later.To != rs[i].From && !strings.HasPrefix(later.To, rs[i].From+"/") {
			continue
		}
		there, err := pathThere(filepath.Join(data, filepath.FromSlash(later.From)))
		if err == nil && there && later.To != rs[i].From {
			return madeFoldersOnly(filepath.Join(data, filepath.FromSlash(rs[i].From)))
		}
		return err == nil && !there
	}
	return false
}

// madeFoldersOnly: p is a folder holding nothing but folders (none of
// the wiki's files, nothing a rename moved): what MkdirAll made. False
// where that can't be told.
func madeFoldersOnly(p string) bool {
	err := filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			return fs.ErrExist
		}
		return err
	})
	return err == nil
}

// pathThere: whether p is there (Lstat: a link is, whatever it points
// at); an error where that can't be told.
func pathThere(p string) (bool, error) {
	_, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}
