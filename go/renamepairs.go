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
	"slices"
	"strings"
	"syscall"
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

// archives: whether rn puts its source into the caller's archive.
func (by renameCaller) archives(rn formatRename) bool {
	return strings.HasPrefix(rn.To, by.archive+"/")
}

// oldAssetsDir: the main space's uploads at the root of a wiki in format
// 3 or older.
const oldAssetsDir = "_assets"

// dropEmptyAssets: the root's _assets/, which rn has put into the archive
// already, removed where it is an empty folder: Zonewiki 0.8 and older
// make one at a start before they read the format and refuse the folder.
// False, and nothing touched, for any other rename and where it holds
// anything or is no folder.
func dropEmptyAssets(data string, rn formatRename, by renameCaller) (bool, error) {
	if rn.From != oldAssetsDir || !by.archives(rn) {
		return false, nil
	}
	p := filepath.Join(data, oldAssetsDir)
	if fi, err := os.Lstat(p); err != nil || !fi.IsDir() {
		return false, err
	}
	held, err := os.ReadDir(p)
	if err != nil {
		return false, fmt.Errorf("%s can't be listed (%w), so whether it is the empty folder an older Zonewiki makes can't be told: make it readable for Zonewiki's user (or look at what is in it and move it out of the wiki's folder), then run %s again", p, err, by.command)
	}
	if len(held) > 0 {
		return false, nil
	}
	if err := removeEmptyFolder(p); err != nil { // never what came there since
		return false, err
	}
	return true, atomicfile.SyncDirs(data, p)
}

// removeEmptyFolder: the folder p removed; an error naming p where it
// holds anything or is no folder (os.Remove would take a file).
func removeEmptyFolder(p string) error {
	err := syscall.Rmdir(p)
	for err == syscall.EINTR {
		err = syscall.Rmdir(p)
	}
	return os.NewSyscallError("rmdir "+p, err)
}

// takeRenamePair: the journal's rename i taken on as the folder has it:
// the source there and the target not, renamed (the target's folder
// made, owner-only in the caller's archive) and both folders synced; the
// source gone and the target there, done; both there, renameBothThere's;
// neither, an error naming both.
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
	case !fromThere && toThere:
		return nil
	case fromThere && toThere:
		return renameBothThere(data, rs, i, by)
	case !fromThere:
		return fmt.Errorf("neither %s nor %s is there: %s can't tell where it went", from, to, by.command)
	}
	if err := by.point("rename "+rn.From, rn.To); err != nil {
		return err
	}
	mode := fs.FileMode(0o777)
	if by.archives(rn) {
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

// renameBothThere: rename i with its source and its target both there:
// done only where the source is what a later rename put there
// (renameRefilled: the new .zone/config over the old one archived), or an
// empty _assets/ an older Zonewiki made again, which is removed
// (dropEmptyAssets). Else an error naming both and which is in the way,
// not the journal's: the source of a rename into the archive, else the
// target (the source is the stage's); never the archive's, the one whole
// original.
func renameBothThere(data string, rs []formatRename, i int, by renameCaller) error {
	if renameRefilled(data, rs, i) {
		return nil
	}
	if dropped, err := dropEmptyAssets(data, rs[i], by); dropped || err != nil {
		return err
	}
	foreign, own := filepath.Join(data, filepath.FromSlash(rs[i].From)), filepath.Join(data, filepath.FromSlash(rs[i].To))
	if !by.archives(rs[i]) {
		foreign, own = own, foreign
	}
	return fmt.Errorf("%s and %s are both there, and %s is none of %s's: look at what is in it and move it out of the wiki's folder, leave %s as it is, then run %s again",
		foreign, own, foreign, by.command, own, by.command)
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

// laterRenamePut: a later rename of rs, done, has put what is at (or in)
// the source of rename i there.
func laterRenamePut(data string, rs []formatRename, i int) bool {
	return slices.ContainsFunc(rs[i+1:], func(later formatRename) bool {
		if later.To != rs[i].From && !strings.HasPrefix(later.To, rs[i].From+"/") {
			return false
		}
		there, err := pathThere(filepath.Join(data, filepath.FromSlash(later.From)))
		return err == nil && !there
	})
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
