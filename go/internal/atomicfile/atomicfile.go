// Package atomicfile writes a file so that no reader ever sees half of it.
package atomicfile

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Write writes a temp file and renames it into place: a reader sees
// the whole old file or the whole new one, never a half-written one, and a
// killed process leaves the old one. The file keeps its permissions
// (a new one: 0666 less the umask), a link stays a link. Neither the file
// nor its folder is synced to disk: a crash of the host may leave the old
// file, an empty one, a cut one, or one of its full length with zeros
// where its text was (WriteDurable for a file where that changes who sees
// what or breaks a recovery).
func Write(path, text string) error { return WriteFrom(path, strings.NewReader(text), 0) }

// WriteOwnerOnly: Write for a file only its owner reads, whatever mode it
// had (0600): Zonewiki's own state that holds users' words (what they searched,
// what they saw, their tasks' records), which other accounts on the host
// have no business reading, as they have none reading the settings file.
func WriteOwnerOnly(path, text string) error {
	return WriteFrom(path, strings.NewReader(text), 0o600)
}

// WriteSynced: Write, the temp file synced to disk before its rename, so
// that the name never points at bytes not on disk: for a page, a draft or
// a task file written where ZONE_SYNC is on (Config.Sync). Its folder isn't
// synced: a write's Land syncs its folders once (SyncDirs).
func WriteSynced(path, text string) error {
	return writeFrom(path, strings.NewReader(text), 0, syncFile)
}

// WriteDurable: Write of text with mode mode (0: as it was, or a new
// file's; 0o600 as WriteOwnerOnly), the temp file synced to disk before its
// rename and the folder after it, so that a crash of the host leaves the
// old file or the new one whole: for a file whose old or cut copy would
// change who sees what (a space's member list, a list's owners) or what
// the wiki is (the data format, the session key). Two syncs, about 10 ms
// each on a slow disk: not for a file written at every request.
func WriteDurable(path, text string, mode os.FileMode) error {
	return writeFrom(path, strings.NewReader(text), mode, syncFileAndDir)
}

// WriteFrom: Write of what r reads, the file's mode mode (0: as it was, or
// a new file's). A read that fails leaves the file as it was.
func WriteFrom(path string, r io.Reader, mode os.FileMode) error {
	return writeFrom(path, r, mode, syncNone)
}

// WriteFromSynced: WriteFrom, the temp file synced to disk before its
// rename (WriteSynced): an upload where ZONE_SYNC is on.
func WriteFromSynced(path string, r io.Reader, mode os.FileMode) error {
	return writeFrom(path, r, mode, syncFile)
}

// CreateFrom: a new file at path with r's bytes, its mode perm less the
// umask from the temp file's creation on (0o600: no moment readable by
// others),
// never written over one that is there: the bytes go to a temp file beside
// it (TempGlob), synced to disk when synced, which is then linked under
// path; a name already there is an error (os.ErrExist), as an O_EXCL
// create's. The temp file is taken away either way, so a copy cut off (a
// kill, a crash of the host, a full disk) leaves nothing under path, at
// most a temp file (TempsIn). Returns how many bytes it wrote. Its folder
// isn't synced: a write's Land syncs it.
func CreateFrom(path string, r io.Reader, perm os.FileMode, synced bool) (int64, error) {
	s, err := stageNew(path, r, perm, synced)
	if err == nil {
		err = s.place("")
	}
	if err != nil {
		return 0, err
	}
	return s.Size, nil
}

// syncs: what of a write writeFrom syncs to disk.
type syncs int

const (
	syncNone       syncs = iota // nothing
	syncFile                    // the temp file, before its rename
	syncFileAndDir              // the temp file, and the folder after the rename
)

// writeFrom: WriteFrom, with what sync says synced to disk.
func writeFrom(path string, r io.Reader, mode os.FileMode, sync syncs) error {
	s, err := stage(path, r, mode, sync != syncNone)
	if err == nil {
		err = s.place(map[syncs]string{syncFile: "write", syncFileAndDir: "durable"}[sync]) // a synced write is a content write, a durable one the wiki's state (Fault)
	}
	if err != nil {
		return err
	}
	if sync == syncFileAndDir {
		syncDir(filepath.Dir(s.path))
	}
	return nil
}

// resolveTarget: the file WriteFrom writes for path (through a link) and its
// mode (mode, or for 0 the file's own, 0 for a new file), its folder made.
func resolveTarget(path string, mode os.FileMode) (string, os.FileMode, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil { // _tasks/ in a new wiki
		return "", 0, err
	}
	// A link (a page linked into the wiki) is written through, as
	// os.WriteFile would: the file it points at changes, the link stays.
	// A link whose file isn't there (or can't be reached) is an error: a
	// file written in its place would end the link.
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if st, lerr := os.Lstat(path); lerr == nil && st.Mode()&os.ModeSymlink != 0 {
		return "", 0, err
	}
	if mode == 0 {
		// An old file keeps its mode; a new one gets the temp file's,
		// made as os.WriteFile makes a file (0666 less the umask, so a
		// group-shared wiki stays group-writable). The target itself is
		// never made before its text is whole: a crash before the rename
		// leaves no file, not an empty one.
		if st, err := os.Stat(path); err == nil {
			mode = st.Mode().Perm()
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", 0, err
		}
	}
	return path, mode, nil
}

// syncDir: the folder's entries on disk, so the rename outlives a crash of
// the host. Done as well as it can be: the write took place with the
// rename, so a folder that can't be opened or synced (one that can't be
// listed, a filesystem that can't sync a folder) fails nothing.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = SyncFile(d)
		_ = d.Close()
	}
}

// SyncFile: a file's or folder's bytes to disk (WriteDurable's two syncs,
// WriteSynced's one, SyncDirs' and CreateFrom's); a test swaps it to see
// them, in a test that doesn't run in parallel (t.Parallel), never in
// Zonewiki's own code. Called from many goroutines at once (sideBySide), in
// no order: what a test puts here takes a lock.
var SyncFile = func(f *os.File) error { return f.Sync() }

// beforeRename: a test's failure between the temp file written and its
// rename onto the target.
var beforeRename = func(string) error { return nil }

// tempMark: what a temp file's name has after its target's, before its
// number (createTemp).
const tempMark = ".tmp-"

// TempGlob matches the names of temp files (createTemp): a dot, the
// target's name (or shortTemp), tempMark, a number. A dot file, so a
// folder's names that skip dot files (an upload's: wiki.UploadNamed) never
// take one up, and git leaves them out (wiki.ExcludeState).
const TempGlob = ".*" + tempMark + "[0-9]*"

// shortTemp: what a temp file's name has in place of its target's where
// that one is too long for the temp's name to fit in nameMax bytes
// (createTemp): such a temp names no target (tempTarget), so only TempsIn
// and the sweep at start find it, never DropTemps.
const shortTemp = "~"

// nameMax: the most bytes a file's name may have (ext4's, btrfs', XFS',
// APFS' 255).
const nameMax = 255

// createTemp: a new file beside path, named after it (TempGlob), or short
// (shortTemp) where path's name is too long for that, made with perm less
// the umask.
func createTemp(path string, perm os.FileMode) (*os.File, error) {
	dir, base := filepath.Split(path)
	if len(".")+len(base)+len(tempMark)+len("4294967295") > nameMax {
		base = shortTemp
	}
	for range 100 {
		name := fmt.Sprintf("%s.%s%s%d", dir, base, tempMark, rand.Uint32())
		f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
		if !errors.Is(err, os.ErrExist) {
			return f, err
		}
	}
	return nil, fmt.Errorf("atomicfile: no free temp name beside %s", path)
}

// DropTemps removes the temp files of writes of path that a kill or a
// crash cut off before their rename, and returns their paths: for where
// no write of path can be under way (a start, before anything writes it),
// as a temp file is never removed by the write that made it then.
func DropTemps(path string) []string {
	dir, name := filepath.Split(path)
	temps, _ := tempsIn(filepath.Clean(dir), func(target string) bool {
		// An earlier version named a dot file's temp without the added dot (target
		// "zone-format" for ".zone-format"): a kill before an upgrade
		// left it, and nothing else takes it away.
		// A short-named temp ("") is no one path's.
		return target != "" && (target == name || "."+target == name)
	})
	var dropped []string
	for _, f := range temps {
		if err := os.Remove(f); err == nil {
			dropped = append(dropped, f)
		}
	}
	return dropped
}

// TempsIn: the paths of the temp files of every file in dir (an uploads
// folder), the short-named ones too, for the caller to take away
// (DropTemps); an error is a folder read in part or not at all.
func TempsIn(dir string) ([]string, error) {
	return tempsIn(dir, func(string) bool { return true })
}

// tempsIn: the paths of the temp files (regular files only) in dir whose
// target's name of says yes.
func tempsIn(dir string, of func(target string) bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	var temps []string
	for _, e := range entries {
		if target, ok := tempTarget(e.Name()); ok && of(target) && e.Type().IsRegular() {
			temps = append(temps, filepath.Join(dir, e.Name()))
		}
	}
	return temps, err
}

// IsTemp: name is a temp file's (createTemp), in the writer's own form
// (tempTarget): for the sweep at start, which takes such a file away only
// where it is a regular file git doesn't track.
func IsTemp(name string) bool {
	_, ok := tempTarget(name)
	return ok
}

// tempTarget: the name of the file a temp file's name is written for
// (createTemp), "" for a short-named one (shortTemp), and whether name is
// a temp file's: only in the writer's own form, its number a Uint32 as %d
// writes it (no sign, no leading 0).
func tempTarget(name string) (string, bool) {
	i := strings.LastIndex(name, tempMark)
	if i < 2 || name[0] != '.' {
		return "", false
	}
	n := name[i+len(tempMark):]
	if v, err := strconv.ParseUint(n, 10, 32); err != nil || strconv.FormatUint(v, 10) != n {
		return "", false
	}
	if name[1:i] == shortTemp {
		return "", true
	}
	return name[1:i], true
}
