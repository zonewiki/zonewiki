// Adopt's journal, .zone/adopt.json (design-8 section 3): written whole
// at each step, read whole; one that can't be read is an error, never
// "no adopt there" (check F3).

package adopt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// JournalName: adopt's journal in .zone.
const JournalName = store.AdoptJournalName

// The steps a journal says: the stage (A2-A9, the folder untouched) and
// the switch (A10 on, finished by a rerun).
const (
	JournalStage  = store.AdoptStepStage
	JournalSwitch = store.AdoptStepSwitch
)

// journalVersion: the journal's layout; a journal of another is an error.
const journalVersion = 1

// Journal: what an adopt keeps between its steps: the store key and the
// folder, the stage's number (.zone/adopt/<n>), the step, the date of
// Zonewiki's commit (set once, so a second stage makes the same sha),
// the branch and its head as staged, Zonewiki's commit on top, the
// space's entries and title, where the folder goes in the archive, and
// whether A13 began (Listed: the key goes on .zone/repos, then the
// space's file), which a rerun takes as its own writing, not a taker's.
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
	Listed  bool     `json:"listed,omitempty"`
	Version int      `json:"version"`
}

// lockName: adopt's lock in .zone.
const lockName = "adopt.lock"

// JournalPath: the journal of the wiki whose folder is data.
func JournalPath(data string) string { return stateFile(data, JournalName) }

// LockPath: adopt's lock of the wiki whose folder is data, which the
// command holds (store.LockFileNow) from its first check to its end, so
// that one adopt runs at a time and only it writes the journal.
func LockPath(data string) string { return stateFile(data, lockName) }

// stageName: the folder in .zone of adopt's stages, one a number.
const stageName = "adopt"

// StageDir: the stage n of the wiki whose folder is data
// (.zone/adopt/<n>): the skeleton and the staged repository.
func StageDir(data string, n int) string {
	return stateFile(data, filepath.Join(stageName, strconv.Itoa(n)))
}

// NextStage: the number of a stage that isn't there: one more than the
// highest of .zone/adopt (1 where there is none), so a stage left by a
// run whose journal is gone is never taken on. An error where the
// folder can't be read.
func NextStage(data string) (int, error) {
	es, err := os.ReadDir(stateFile(data, stageName))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	n := 0
	for _, e := range es {
		if i, err := strconv.Atoi(e.Name()); err == nil && i > n {
			n = i
		}
	}
	return n + 1, nil
}

// stateFile: adopt's file name in the .zone of the wiki whose folder is
// data.
func stateFile(data, name string) string { return filepath.Join(store.StateDirIn(data), name) }

// ReadJournal: the journal of the wiki at data, and whether there is
// one. Only a missing file is none; one that can't be read, isn't the
// journal's JSON whole, is of another version or lacks what its step
// needs is an error.
func ReadJournal(data string) (Journal, bool, error) {
	path := JournalPath(data)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Journal{}, false, nil
	}
	if err != nil {
		return Journal{}, false, err
	}
	if !info.Mode().IsRegular() {
		return Journal{}, false, fmt.Errorf("%s is no file Zonewiki wrote (%v)", path, info.Mode().Type())
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Journal{}, false, err
	}
	var j Journal
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&j); err != nil {
		return Journal{}, false, fmt.Errorf("%s can't be read: %w", path, err)
	}
	if _, err := dec.Token(); err != io.EOF {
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
// Zonewiki knows, or lacks or misspells what a rerun acts on: the key
// (and the folder, the same) as a store's, the stage, the date, the
// branch, and switchComplete's.
func (j Journal) complete() error {
	switch {
	case j.Version != journalVersion:
		return fmt.Errorf("the journal is of version %d, this Zonewiki knows %d", j.Version, journalVersion)
	case !slices.Contains([]string{JournalStage, JournalSwitch}, j.Step):
		return fmt.Errorf("the journal names no step this Zonewiki knows (%q)", j.Step)
	case !storeKey(j.Key) || j.Folder != j.Key:
		return fmt.Errorf("the journal names no store's key and folder (%q, %q)", j.Key, j.Folder)
	case j.N <= 0 || j.At <= 0 || !branchName(j.Branch):
		return fmt.Errorf("the journal lacks its stage, date or branch")
	}
	return j.switchComplete()
}

// switchComplete: complete's checks of what A6 and A10 add: the head
// and commit where given, and once j switches, as full shas; the
// archive, which only a switch has, as its own (ArchivePath of its key
// and date), never another adopt's entry.
func (j Journal) switchComplete() error {
	switching := j.Step == JournalSwitch
	switch {
	case switching && (j.Head == "" || j.Adopted == ""):
		return fmt.Errorf("the journal switches without its head or commit")
	case j.Head != "" && !objectID(j.Head) || j.Adopted != "" && !objectID(j.Adopted):
		return fmt.Errorf("the journal's head or commit is no sha (%q, %q)", j.Head, j.Adopted)
	case switching && j.Archive != ArchivePath(j.Key, j.At):
		return fmt.Errorf("the journal's archive is not %s (%q)", ArchivePath(j.Key, j.At), j.Archive)
	case !switching && j.Archive != "":
		return fmt.Errorf("the journal names an archive (%q) before its switch", j.Archive)
	case !switching && j.Listed:
		return fmt.Errorf("the journal says its key is listed before its switch")
	}
	return nil
}

// archiveDir: where adopt puts a folder it replaced, relative to the
// wiki's folder (design-8 section 3, A10).
const archiveDir = people.StateDirName + "/archive/adopted"

// ArchivePath: where an adopt of key whose journal is dated at puts the
// folder it replaces, relative to the wiki's folder in slash form: one
// entry of archiveDir, the key's slashes as dashes, the date after it
// (design-8 A10).
func ArchivePath(key string, at int64) string {
	return archiveDir + "/" + strings.ReplaceAll(key, "/", "-") + "-" + strconv.FormatInt(at, 10)
}

// storeKey: whether key is a store's key under SpaceStores, read as
// place reads one (main, a space, ~/<user>/<private space>).
func storeKey(key string) bool {
	k, inner, ok := place.StoreOf(place.SpaceStores, key+"/x")
	return ok && k == key && inner == "x"
}
