// What the rest of Zonewiki reads of zonewiki space adopt's journal
// (.zone/adopt.json, written and read whole by internal/adopt): the key
// of an adopt cut off in its switch, which no maker of a space may take
// (check F2), as the format's cut-off switch is read here too
// (FormatCutOffIn).

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// AdoptJournalName: adopt's journal in .zone (adopt.JournalPath).
const AdoptJournalName = "adopt.json"

// AdoptLockPath: adopt's lock of the wiki whose folder is data, which the
// command holds (LockFileNow) from its first check to its end, so that one
// adopt runs at a time and only it writes the journal; the start takes it
// to finish a cut-off one (finishTemps), a format to run beside none.
func AdoptLockPath(data string) string { return filepath.Join(StateDirIn(data), "adopt.lock") }

// The steps adopt's journal says (adopt.Journal's Step): its stage, the
// folder untouched, and its switch, finished by a rerun.
const (
	AdoptStepStage  = "stage"
	AdoptStepSwitch = "switch"
)

// AdoptCutOffIn: why neither a start nor a command opens the wiki in dir
// where adopt's journal is there, whatever it says: Zonewiki 0.9.0 left it
// in an adopt cut off, whose folder may lie whole in the archive alone, so
// nothing may be made, written or deleted at its key until it is finished.
// Nil where none is there; an error too where it can't be looked for,
// never "none" then.
func AdoptCutOffIn(dir string) error {
	path := filepath.Join(StateDirIn(dir), AdoptJournalName)
	switch _, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked for (%v), to see whether an adopt was cut off: make it readable", path, err)
	}
	return fmt.Errorf("an adopt by Zonewiki 0.9.0 was cut off (%s is there, its \"key\" names the space): nothing opens the wiki until it is finished. "+
		"The best way: run zonewiki space adopt with that key again, with Zonewiki 0.9.0, then start this one. "+
		"By hand: An adopt 0.9.0 left, in docs/spec/deployment.md", path)
}

// AdoptSwitchKey: the store key of the adopt whose journal in the wiki's
// folder says it is in its switch: until a rerun finishes it, the
// key's folder may lie in the archive with Zonewiki's repository not yet
// in its place, so every maker of a space counts that key as taken. ""
// where there is no journal or it is in its stage; an error where it
// can't be read or says no key or a step of no adopt's, never "" then.
func (st *Store) AdoptSwitchKey() (string, error) { return adoptSwitchKeyIn(st.dataDir()) }

// adoptSwitchKeyIn: AdoptSwitchKey of the wiki whose folder is data.
func adoptSwitchKeyIn(data string) (string, error) {
	path := filepath.Join(StateDirIn(data), AdoptJournalName)
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	var j struct{ Key, Step string }
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	switch {
	case err != nil:
		return "", fmt.Errorf("adopt's journal %s can't be read (%v), so whose folder an adopt may have moved away can't be told", path, err)
	case j.Key != "" && j.Step == AdoptStepStage:
		return "", nil
	case j.Key != "" && j.Step == AdoptStepSwitch:
		return j.Key, nil
	}
	return "", fmt.Errorf("adopt's journal %s names no key and step of an adopt, so whose folder an adopt may have moved away can't be told", path)
}

// RepoListed: the store key is on the list of the repositories Zonewiki
// made in the wiki's folder (ListRepos); an error where the list can't
// be read, never "not listed" then.
func (st *Store) RepoListed(key string) (bool, error) {
	list, err := readReposList(st.dataDir())
	if err != nil {
		return false, err
	}
	_, listed := list[key]
	return listed, nil
}

// StoreRepoThere: the store key's folder in the wiki's folder holds a
// repository (history.HasGitDir); an error where its .git can't be
// looked at, never "none" then.
func (st *Store) StoreRepoThere(key string) (bool, error) {
	return history.HasGitDir(filepath.Join(st.dataDir(), filepath.FromSlash(place.StoreFolder(key))))
}
