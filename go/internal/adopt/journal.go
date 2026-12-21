// Adopt's journal, .zone/adopt.json (design-8 section 3): written whole
// at each step, read whole; one that can't be read is an error, never
// "no adopt there" (check F3).

package adopt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"zonewiki/internal/atomicfile"
	"zonewiki/internal/store"
)

// JournalName: adopt's journal in .zone.
const JournalName = "adopt.json"

// The steps a journal says: the stage (A2-A9, the folder untouched) and
// the switch (A10 on, finished by a rerun).
const (
	JournalStage  = "stage"
	JournalSwitch = "switch"
)

// journalVersion: the journal's layout; a journal of another is an error.
const journalVersion = 1

// Journal: what an adopt keeps between its steps: the store key and the
// folder, the stage's number (.zone/adopt/<n>), the step, the date of
// Zonewiki's commit (set once, so a second stage makes the same sha),
// the branch and its head as staged, Zonewiki's commit on top, the
// space's entries and title, and where the folder goes in the archive.
type Journal struct {
	Key     string   `json:"key"`
	Folder  string   `json:"folder"`
	N       int      `json:"n"`
	Step    string   `json:"step"`
	At      int64    `json:"at"`
	Branch  string   `json:"branch"`
	Head    string   `json:"head"`
	Adopted string   `json:"adopted"`
	Entries []string `json:"entries"`
	Title   string   `json:"title"`
	Archive string   `json:"archive"`
	Version int      `json:"version"`
}

// JournalPath: the journal of the wiki whose folder is data.
func JournalPath(data string) string { return filepath.Join(store.StateDirIn(data), JournalName) }

// ReadJournal: the journal of the wiki at data, and whether there is
// one. Only a missing file is none; one that can't be read, isn't the
// journal's JSON whole, is of another version or lacks what its step
// needs is an error.
func ReadJournal(data string) (Journal, bool, error) {
	path := JournalPath(data)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Journal{}, false, nil
	}
	if err != nil {
		return Journal{}, false, err
	}
	var j Journal
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil {
		return Journal{}, false, fmt.Errorf("%s can't be read: %w", path, err)
	}
	if dec.More() {
		return Journal{}, false, fmt.Errorf("%s can't be read: more than one journal in it", path)
	}
	if err := j.complete(); err != nil {
		return Journal{}, false, fmt.Errorf("%s can't be read: %w", path, err)
	}
	return j, true, nil
}

// WriteJournal: j as the journal of the wiki at data, of this version,
// whole and synced (atomicfile.WriteDurable); refused where ReadJournal
// would refuse it.
func WriteJournal(data string, j Journal) error {
	j.Version = journalVersion
	if err := j.complete(); err != nil {
		return err
	}
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(JournalPath(data), string(b)+"\n", 0o600)
}

// complete: an error where j is of another version, names no step this
// Zonewiki knows, or lacks the key, folder, stage, date or, once it
// switches, the archive.
func (j Journal) complete() error {
	switch {
	case j.Version != journalVersion:
		return fmt.Errorf("the journal is of version %d, this Zonewiki knows %d", j.Version, journalVersion)
	case !slices.Contains([]string{JournalStage, JournalSwitch}, j.Step):
		return fmt.Errorf("the journal names no step this Zonewiki knows (%q)", j.Step)
	case j.Key == "" || j.Folder == "" || j.N <= 0 || j.At <= 0:
		return fmt.Errorf("the journal lacks its key, folder, stage or date")
	case j.Step == JournalSwitch && (j.Archive == "" || j.Head == "" || j.Adopted == ""):
		return fmt.Errorf("the journal switches without its archive, head or commit")
	}
	return nil
}
