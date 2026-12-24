// The saved note: .git/zonewiki-saved of a store's repository, a line for
// each landing that makes a version (JSON), written before git commits: the
// files as they lie and the branch's id; then one that closes it: the id
// of the commit made and its parent, or that none was.
// For the repair of a history a power cut broke, which isn't there yet:
// nothing but SavedLines reads it.

package gitstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
)

const (
	savedNoteName = "zonewiki-saved"
	savedNoteMax  = 256 << 10        // over it the note is renamed to .old before a line is added
	savedNoteKept = 10 * time.Minute // but never over an .old whose last line is younger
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
}

// savedEnd: the note's second kind of line, closing the landing's before
// it. Made is there in each, "" for none; Parent is Made's, "" for the
// repository's first commit or where git didn't say.
type savedEnd struct {
	Made   *string `json:"made"`
	Parent string  `json:"parent,omitempty"`
}

// savedNote: the note while a landing is under way, its line written. Nil:
// the landing has none (not synced, no git, no .git folder), and each
// method does nothing.
type savedNote struct {
	path string
	was  int64 // its size before the line
}

// noteSaved: the line of a landing of rels added to root's note, not
// synced yet, under the commit lock. The note is nil where there is none
// to keep; with an error it may hold a part of the line (cutBack).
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
	line, err := json.Marshal(SavedLine{At: time.Now().Unix(), Head: headID(gitDir), Files: filesAsTheyLie(root, rels)})
	if err != nil {
		return nil, err
	}
	n := &savedNote{path: filepath.Join(gitDir, savedNoteName)}
	if n.was, err = savedNoteSize(n.path); err != nil {
		return nil, err
	}
	return n, n.add(line)
}

// savedNoteSize: the size of the note at path, 0 where there is none, also
// after it was renamed to .old for its size.
func savedNoteSize(path string) (int64, error) {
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
	if err := atomicfile.SyncFiles(filepath.Dir(path), path); err != nil {
		return 0, err
	}
	return 0, os.Rename(path, path+".old")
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
// after one a crash cut short.
func (n *savedNote) add(line []byte) (err error) {
	f, err := os.OpenFile(n.path, os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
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

// syncWith: the folders of paths under root (atomicfile.SyncDirs) and the
// note synced side by side, .git with them where the note was empty: its
// name may be new.
func (n *savedNote) syncWith(root string, paths []string) error {
	if n == nil {
		return atomicfile.SyncDirs(root, paths...)
	}
	if n.was == 0 {
		paths = append(paths, filepath.Dir(n.path))
	}
	return atomicfile.SyncDirsAndFile(root, n.path, paths...)
}

// close: the landing's line closed: the commit d and its parent, or that
// none was made. Not synced, and a failure passed over: the line stands,
// not closed.
func (n *savedNote) close(d storage.Landed) {
	if n == nil {
		return
	}
	made, parent := "", ""
	if fullID(d.Version) {
		made, parent = string(d.Version), string(d.Parent)
	}
	if line, err := json.Marshal(savedEnd{&made, parent}); err == nil {
		_ = n.add(line)
	}
}

// cutBack: the landing's line taken out again, on disk: its writer is told
// that it isn't saved.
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
		err = errors.Join(f.Truncate(n.was), atomicfile.SyncFile(f), f.Close())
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

// headID: the id HEAD is at in gitDir, read from git's files without a
// process: HEAD itself (detached), its branch's file, or its line in
// packed-refs. "" where that isn't told: no commit yet, a file that can't
// be read or is torn, reftable.
func headID(gitDir string) string {
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return ""
	}
	id := strings.TrimSpace(string(head))
	if ref, ok := strings.CutPrefix(id, "ref:"); ok {
		ref = strings.TrimSpace(ref)
		if !strings.HasPrefix(ref, "refs/") {
			return ""
		}
		loose, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref)))
		if id = strings.TrimSpace(string(loose)); notThere(err) {
			id = packedID(gitDir, ref)
		}
	}
	if !fullID(storage.Version(id)) {
		return ""
	}
	return id
}

// packedID: ref's id in gitDir's packed-refs, "" where it has none.
func packedID(gitDir, ref string) string {
	packed, _ := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	for line := range strings.Lines(string(packed)) {
		if id, name, _ := strings.Cut(strings.TrimSpace(line), " "); name == ref {
			return id
		}
	}
	return ""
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
				last.Head = end.Parent
			}
		}
		open = false
	}
	return lines
}
