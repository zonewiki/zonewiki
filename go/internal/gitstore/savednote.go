// The saved note: .git/zonewiki-saved of a store's repository, a line for
// each landing that makes a version (JSON), written before git commits: the
// files as they lie and the branch's id; then one that closes it: the id
// of the commit made and its parent, or that none was.
// For the repair of a history a power cut broke, at a start alone: read by
// SavedLines, and removed (DropSaved) once what it names is committed.

package gitstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

const (
	savedNoteName = "zonewiki-saved"
	savedNoteMax  = 256 << 10        // over it the note is renamed to .old before a line is added
	savedNoteKept = 10 * time.Minute // but never over an .old whose last line is younger
	savedEndMax   = 256              // bytes: more than a line that closes a landing has, two ids of SHA-256 in it
)

// SavedLine: one landing of the saved note.
type SavedLine struct {
	At    int64                `json:"at"`             // unix seconds
	Head  string               `json:"head,omitempty"` // the branch's id before the landing; Made's parent, as git named it, where Made is known; "" where it couldn't be told
	Files map[string]*[2]int64 `json:"files"`          // rel in the repository -> its mtime (ns) and size; nil: not there
	// Closed: how the landing ended is noted: the commit Made, or none
	// ("": nothing to commit, or a commit git didn't name in full). Not
	// closed: not known, a commit may have been made (a crash took it).
	Closed bool   `json:"-"`
	Made   string `json:"-"`
	There  bool   `json:"-"` // Made is in HEAD's history (LookForMade)
}

// savedEnd: the note's second kind of line, closing the landing's before
// it. Made is there in each, "" for none; Parent is Made's, "" for the
// repository's first commit, parentUnknown where git didn't say.
type savedEnd struct {
	Made   *string `json:"made"`
	Parent string  `json:"parent,omitempty"`
}

// parentUnknown: in place of the id of a commit's parent, where git made
// the commit and couldn't say it: no way back leads past such a commit.
const parentUnknown = "unknown"

// savedNote: the note while a landing is under way, its line written. Nil:
// the landing has none (not synced, no git, no .git folder), and each
// method does nothing.
type savedNote struct {
	path string
	was  int64 // its size before the line
	// wrote: the open file that wrote the line, till syncWith syncs by it:
	// Linux tells each open file of a failed write once, so one opened
	// later may hear nothing of an error the background's sync was told of.
	wrote  *os.File
	unsure *atomic.Bool // Options.NoteUnsure
}

// sureOf: err, a sync's of the saved note, remembered in unsure
// (Options.NoteUnsure) where it is one.
func sureOf(unsure *atomic.Bool, err error) error {
	if err != nil && unsure != nil {
		unsure.Store(true)
	}
	return err
}

// mendNote: the note at path written anew, synced, where a sync of it
// failed (unsure): the system may count what it couldn't write as written,
// so no later sync of that file tells whether it is on disk. Under the
// commit lock, as a line added meanwhile would be lost. Its folder is synced
// after the rename: without it a power cut could bring the old file back.
// Where it fails unsure stays.
func mendNote(path string, unsure *atomic.Bool) error {
	if unsure == nil || !unsure.Swap(false) { // before it is read: a failure from here on counts anew
		return nil
	}
	size, _, err := noteFile(path)
	if notThere(err) || err == nil && size == 0 {
		return nil
	}
	var b []byte
	if err == nil {
		b, err = os.ReadFile(path)
	}
	if err == nil {
		err = atomicfile.WriteFromSynced(path, bytes.NewReader(b), 0o600)
	}
	if err == nil {
		dir := filepath.Dir(path)
		err = atomicfile.SyncDirs(dir, dir)
	}
	if err != nil {
		return sureOf(unsure, fmt.Errorf("the saved note not written anew after a failed sync: %w", err))
	}
	return nil
}

// noteSaved: the line of a landing of rels added to root's note, not
// synced yet, under the commit lock. The note is nil where there is none
// to keep; with an error it may hold a part of the line (cutBack). Where the
// line before it is open (lastLineOpen) the repository is synced whole first
// (syncKept): only the last open line's commit can be told after a power cut
// (gitrepo's ownCommit), so that one is to be on disk before it is the last
// no more. Where that fails there is no line, and no commit. The line is made
// after all that, which may take long: the start goes by its time and head.
func noteSaved(o *Options, root string, rels []string) (*savedNote, error) {
	if !o.Sync || o.Git == nil || len(rels) == 0 {
		return nil, nil
	}
	gitDir := filepath.Join(root, ".git")
	for _, dir := range []string{gitDir, filepath.Join(gitDir, "objects")} {
		switch st, err := os.Lstat(dir); {
		case notThere(err) || err == nil && !st.IsDir():
			return nil, nil
		case err != nil:
			return nil, err
		}
	}
	n := &savedNote{path: filepath.Join(gitDir, savedNoteName), unsure: o.NoteUnsure}
	if lastLineOpen(n.path) {
		if err := o.syncKept(); err != nil {
			return nil, fmt.Errorf("its last line isn't closed: %w", err)
		}
	}
	if err := mendNote(n.path, n.unsure); err != nil {
		return nil, err
	}
	was, err := savedNoteSize(n.path, n.unsure)
	if err != nil {
		return nil, err
	}
	n.was = was
	line, err := json.Marshal(SavedLine{At: time.Now().Unix(), Head: headID(gitDir), Files: filesAsTheyLie(root, rels)})
	if err != nil {
		return nil, err
	}
	n.wrote, err = n.add(line)
	return n, err
}

// savedNoteSize: the size of the note at path, 0 where there is none, also
// after it was renamed to .old for its size.
func savedNoteSize(path string, unsure *atomic.Bool) (int64, error) {
	size, _, err := noteFile(path)
	if err != nil || size <= savedNoteMax {
		return size, err
	}
	_, last, err := noteFile(path + ".old")
	if err != nil {
		return 0, err
	}
	if time.Since(last) < savedNoteKept { // one in the future too
		return size, nil
	}
	if err := sureOf(unsure, atomicfile.SyncFiles(filepath.Dir(path), path)); err != nil {
		return 0, err
	}
	return 0, os.Rename(path, path+".old")
}

// lastLineOpen: whether the note at path doesn't end with a line that closes
// a landing: its writer was killed, or couldn't write it, and may have made a
// commit that no line names. So is an end cut short, and a note that can't be
// read; not one that isn't there, or is empty. Only the note's end is read,
// however long it is.
func lastLineOpen(path string) bool {
	size, _, err := noteFile(path)
	if err != nil || size == 0 {
		return err != nil
	}
	f, err := os.Open(path)
	if err != nil {
		return true
	}
	defer f.Close()
	b := make([]byte, min(size, savedEndMax))
	if _, err := f.ReadAt(b, size-int64(len(b))); err != nil {
		return true
	}
	b = bytes.TrimSuffix(b, []byte("\n"))
	var end savedEnd
	return json.Unmarshal(b[bytes.LastIndexByte(b, '\n')+1:], &end) != nil || end.Made == nil
}

// noteFile: the size and mtime of the note's file at path, zero where it
// isn't there; an error for what is no regular file.
func noteFile(path string) (int64, time.Time, error) {
	switch st, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return 0, time.Time{}, nil
	case err != nil:
		return 0, time.Time{}, err
	case !st.Mode().IsRegular():
		return 0, time.Time{}, fmt.Errorf("%s is no file", path)
	default:
		return st.Size(), st.ModTime(), nil
	}
}

// add: line at the note's end, in one write; on a line of its own, also
// after one a crash cut short. The file is handed back open, nil with an
// error.
func (n *savedNote) add(line []byte) (*os.File, error) {
	f, err := os.OpenFile(n.path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	if err := addLine(f, line); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

// addLine: add's write to the note open as f.
func addLine(f *os.File, line []byte) error {
	st, err := f.Stat()
	if err != nil {
		return err
	}
	line = append(line, '\n')
	if st.Size() > 0 {
		last := make([]byte, 1)
		if _, err := f.ReadAt(last, st.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	_, err = f.Write(line)
	return err
}

// syncWith: files, the folders of paths under root and the note synced side
// by side (atomicfile.SyncDirsAndFiles), .git with them: nothing else puts
// the note's name on the disk. The note's by the file that wrote its line,
// which is closed.
func (n *savedNote) syncWith(root string, files, paths []string) error {
	if n == nil {
		return atomicfile.SyncDirsAndFiles(root, files, paths...)
	}
	noted := make(chan error, 1)
	go func() { noted <- sureOf(n.unsure, errors.Join(atomicfile.SyncFile(n.wrote), n.wrote.Close())) }()
	err := atomicfile.SyncDirsAndFiles(root, files, append(paths, filepath.Dir(n.path))...)
	return errors.Join(err, <-noted)
}

// SyncSaved: the saved note of the store in root synced as it is, the line
// that closed the last landing too, which that left unsynced: in the
// background once a line was closed (NoteClosed), without the commit lock:
// a landing may add a line meanwhile, or rename the note after it was
// looked at (fs.ErrNotExist). Nothing where there is no note, or an empty
// one. A failure is remembered in unsure (Options.NoteUnsure); a success
// takes back none, as it says nothing of what failed before (mendNote).
func SyncSaved(root string, unsure *atomic.Bool) error {
	path := filepath.Join(root, ".git", savedNoteName)
	size, _, err := noteFile(path)
	if notThere(err) || err == nil && size == 0 {
		return nil
	}
	if err == nil {
		err = atomicfile.SyncDirsAndFiles(filepath.Dir(path), []string{path})
	}
	if err == nil {
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		err = sureOf(unsure, err)
	}
	return fmt.Errorf("the saved note not synced: %w", err)
}

// close: the landing's line closed: the commit d and its parent, or that
// none was made; whether it is. Not synced (NoteClosed), and a failure
// passed over: the line stands, not closed.
func (n *savedNote) close(d storage.Landed) bool {
	if n == nil {
		return false
	}
	made, parent := "", ""
	if fullID(d.Version) {
		made, parent = string(d.Version), string(d.Parent)
	}
	line, err := json.Marshal(savedEnd{&made, parent})
	if err != nil {
		return false
	}
	f, err := n.add(line)
	return err == nil && f.Close() == nil
}

// cutBack: the landing's line taken out again, on disk: its writer is told
// that it isn't saved, and no commit is known to be made of it.
func (n *savedNote) cutBack() error {
	if n == nil {
		return nil
	}
	size, _, err := noteFile(n.path)
	if err == nil && size == n.was { // nothing of it was written
		return nil
	}
	var f *os.File
	if err == nil {
		f, err = os.OpenFile(n.path, os.O_WRONLY, 0)
	}
	if err == nil {
		err = errors.Join(f.Truncate(n.was), sureOf(n.unsure, atomicfile.SyncFile(f)), f.Close())
	}
	if err != nil {
		return fmt.Errorf("the saved note not cut back: %w", err)
	}
	return nil
}

// filesAsTheyLie: rels' files under root as a SavedLine has them. Left out:
// a folder, a link, one that can't be looked at, and a name that isn't
// UTF-8, which JSON would change.
func filesAsTheyLie(root string, rels []string) map[string]*[2]int64 {
	files := make(map[string]*[2]int64, len(rels))
	for _, rel := range rels {
		if !utf8.ValidString(rel) {
			continue
		}
		switch st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); {
		case notThere(err):
			files[rel] = nil
		case err == nil && st.Mode().IsRegular():
			files[rel] = &[2]int64{st.ModTime().UnixNano(), st.Size()}
		}
	}
	return files
}

// headID: the id HEAD is at in gitDir (gitrepo.HeadID), "" where that
// isn't told.
func headID(gitDir string) string {
	_, id := gitrepo.HeadID(gitDir)
	return id
}

// SavedLines: the saved note of the store in root, the oldest first (its
// .old, then itself), each as the line after it closed it. A line that
// doesn't parse (a crash's half one, zeros) is skipped, and what closes it
// closes no other. None without a note; one that is there and can't be
// read is an error, never "no note".
func SavedLines(root string) ([]SavedLine, error) {
	var lines []SavedLine
	path := filepath.Join(root, ".git", savedNoteName)
	for _, p := range []string{path + ".old", path} {
		b, err := os.ReadFile(p)
		if err != nil && !notThere(err) {
			return nil, fmt.Errorf("the saved note: %w", err)
		}
		lines = append(lines, parseSaved(b)...)
	}
	return lines, nil
}

// LookForMade: each of lines whose commit is in the history of git's HEAD
// marked so (There), by one git call. An error where git can't say.
func LookForMade(git Git, lines []SavedLine) error {
	there, err := lineOf("HEAD", func(args ...string) (gitrepo.Result, error) { return git.RunGit(args...), nil })
	if err != nil {
		return err
	}
	for i := range lines {
		lines[i].There = there[lines[i].Made]
	}
	return nil
}

// LeftBehind: the commits lines name that neither HEAD nor any ref of root's
// repository leads to, the oldest first: a cut left the branch at an older
// one, or somebody took them off it. Git is asked only where the lines don't
// lead from HEAD to the first one by themselves; an error where it can't say,
// as where a ref is broken: that one may have had them.
func LeftBehind(git Git, root string, lines []SavedLine) (ids []string, err error) {
	at, leads := headID(filepath.Join(root, ".git")), true
	for _, l := range slices.Backward(lines) {
		if l.Made != "" {
			leads, at = leads && l.Made == at, l.Head
		}
	}
	if leads {
		return nil, nil
	}
	on, err := lineOf("HEAD", func(args ...string) (gitrepo.Result, error) { return git.RunGit(append(args, "--all")...), nil })
	if err != nil {
		return nil, err
	}
	for _, l := range lines {
		if l.Made != "" && !on[l.Made] {
			ids = append(ids, l.Made)
		}
	}
	return ids, nil
}

// LieAsSaved: the files of root's lines that lie as the note says, by their
// rels, and whether they are gone: one there as any of its lines has it (a
// save cut short leaves its line, not its text), one not there where the
// last line that counts has it so (removalLost). A line whose commit is There
// tells nothing: no cut took anything of it. Anything else at a rel (changed
// since, a folder, a link) is left out; unseen: those that can't be looked at.
func LieAsSaved(root string, lines []SavedLine) (lie map[string]bool, unseen []string) {
	files := map[string][]noted{}
	for _, l := range lines {
		for rel, as := range l.Files {
			files[rel] = append(files[rel], noted{as, !l.There, l.Closed})
		}
	}
	lie = map[string]bool{}
	for rel, was := range files {
		if !slices.ContainsFunc(was, func(n noted) bool { return n.lost }) {
			continue
		}
		switch st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); {
		case notThere(err):
			if removalLost(was) {
				lie[rel] = true
			}
		case err != nil:
			unseen = append(unseen, rel)
		case st.Mode().IsRegular() && slices.ContainsFunc(was, func(n noted) bool {
			return n.lost && n.as != nil && *n.as == [2]int64{st.ModTime().UnixNano(), st.Size()}
		}):
			lie[rel] = false
		}
	}
	return lie, unseen
}

// noted: a file as one line of the note has it (SavedLine), lost where that
// line's commit isn't There.
type noted struct {
	as           *[2]int64
	lost, closed bool
}

// removalLost: whether the lines of a file that isn't there, the oldest
// first, say that a landing took it away whose commit is lost: the last one
// does, but for those after it that aren't Closed and have the file there, as
// a cut may have taken their text. A closed one's was on disk before its
// commit, so somebody removed the file since.
func removalLost(was []noted) bool {
	for _, n := range slices.Backward(was) {
		if n.as == nil || n.closed {
			return n.as == nil && n.lost
		}
	}
	return false
}

// DropSaved: the saved note of the store in root removed, its .old too, and
// the temp file of a rewrite a crash cut off (mendNote), once its commits
// are on disk.
func DropSaved(root string) error {
	path := filepath.Join(root, ".git", savedNoteName)
	atomicfile.DropTemps(path)
	for _, p := range []string{path + ".old", path} {
		if err := os.Remove(p); err != nil && !notThere(err) {
			return fmt.Errorf("the saved note not removed: %w", err)
		}
	}
	return nil
}

// parseSaved: the lines of one file of the note.
func parseSaved(b []byte) []SavedLine {
	var lines []SavedLine
	open := false // the line before is a landing's own
	for text := range bytes.Lines(b) {
		if len(bytes.TrimSpace(text)) == 0 {
			continue
		}
		var line SavedLine
		var end savedEnd
		if err := errors.Join(json.Unmarshal(text, &line), json.Unmarshal(text, &end)); err != nil {
			open = false
			continue
		}
		if line.Files != nil {
			lines, open = append(lines, line), true
			continue
		}
		if open && end.Made != nil && (*end.Made == "" || fullID(storage.Version(*end.Made))) {
			last := &lines[len(lines)-1]
			last.Closed, last.Made = true, *end.Made
			if last.Made != "" {
				last.Head = strings.TrimPrefix(end.Parent, parentUnknown)
			}
		}
		open = false
	}
	return lines
}
