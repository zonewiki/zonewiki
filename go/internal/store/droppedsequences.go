// The changes across spaces Zonewiki 0.10 left unfinished: their records set
// aside, never finished (DropSequences).

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
)

// droppedFolder: the folder in .zone the records set aside are kept in.
const droppedFolder = "sequences-dropped"

// isDroppedKind: whether kind is one of a change across spaces, whose record
// 0.10 kept in .zone/sequences.
func isDroppedKind(kind string) bool {
	return slices.Contains([]string{SequenceMove, SequenceTasks, SequenceTag, SequenceUndo}, kind)
}

// droppedIntent: of 0.10's intent.json what the log says.
type droppedIntent struct {
	Kind  string `json:"kind"`
	User  string `json:"user"`
	At    string `json:"at"`
	Parts []struct {
		Store string `json:"store"`
		State string `json:"state"`
	} `json:"parts"`
}

// DropSequences: the start's, before anything is committed: each change
// across spaces 0.10 left open in .zone/sequences (isDroppedKind) set aside
// whole as .zone/sequences-dropped/<id>, nothing of the wiki's files touched
// (dropSequence). A space's deletion is kept, the spaces' start's to finish,
// as is a record that can't be read or set aside, which may be one, logged: it
// holds every write back. A folder without a record is removed (remove). An
// error where .zone/sequences can't be listed: never read as empty.
func (st *Store) DropSequences() error {
	entries, err := st.sequenceEntries()
	if err != nil {
		return fmt.Errorf("the records in %s can't be listed: %w", st.StatePath(sequencesFolder), err)
	}
	for e := range entries {
		switch {
		case e.err == nil:
			continue
		case errors.Is(e.err, errNoIntent):
			err = e.in.remove()
		default:
			err = st.dropUnread(e)
		}
		if err != nil {
			oplog.Logf("The record %s/%s/%s is kept: %v", people.StateDirName, sequencesFolder, e.id, err)
		}
	}
	return nil
}

// dropUnread: the record e, which isn't a space's deletion to be read, set
// aside where it is of a change across spaces (dropSequence); else why it
// can't be read.
func (st *Store) dropUnread(e sequenceEntry) error {
	b, err := os.ReadFile(filepath.Join(e.in.dir, "intent.json"))
	if err != nil {
		return err
	}
	if kind, err := intentKind(b); err != nil || !isDroppedKind(kind) {
		return e.err
	}
	return st.dropSequence(e.in, b)
}

// dropSequence: the record in of a change across spaces, its intent.json b,
// moved to .zone/sequences-dropped, durably, and one line logged before that,
// so a kill between them leaves a word of it: what it was and the files it
// doesn't note as made.
func (st *Store) dropSequence(in *sequenceIntent, b []byte) error {
	id := filepath.Base(in.dir)
	var f droppedIntent
	_ = json.Unmarshal(b, &f) // one field not as written leaves the others
	var open []string
	for i, p := range f.Parts {
		if p.State != "landed" && p.State != "written" {
			open = append(open, fmt.Sprintf("in %q %s", p.Store, droppedFiles(in.dir, i+1)))
		}
	}
	to := st.StatePath(droppedFolder, id)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) { // a rename would go over an empty folder there
		return fmt.Errorf("something is at %s already (%v)", to, err)
	}
	made := "every file noted as made"
	if len(open) > 0 {
		made = "not noted as made: " + strings.Join(open, "; ")
	}
	oplog.Logf("A change across spaces that Zonewiki 0.10 left unfinished isn't finished: a %s of %s by %s, %s. "+
		"What it moved may be in both places: delete the copy you don't want; a text in neither place is in its record, which goes to %s/%s/%s: "+
		"nothing removes that folder, so delete it by hand once you looked at both places and miss no text.",
		f.Kind, f.At, f.User, made, people.StateDirName, droppedFolder, id)
	if err := os.Rename(in.dir, to); err != nil {
		return err
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, to, in.dir); err != nil {
		oplog.Logf("%s isn't synced, so a power cut may bring the record back: %v", to, err)
	}
	return nil
}

// droppedFiles: the files part n of the record in dir writes, for the log.
func droppedFiles(dir string, n int) string {
	var f struct {
		Writes []struct {
			Rel string `json:"rel"`
		} `json:"writes"`
	}
	b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("part-%d.json", n)))
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		return "files that can't be told"
	}
	var rels []string
	for _, w := range f.Writes {
		rels = append(rels, w.Rel)
	}
	return strings.Join(rels, ", ")
}
