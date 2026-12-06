// What a space kept of the tasks and lists that moved out of it, in its
// _tasks/movedout.json (MovedOutName), written by moves before; no move
// writes it any more, and nothing reads it but a list's rename, which
// lists its entries under the new name (movedOutRenamed).

package wiki

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// MovedOutName: the file of a space's Moved out, in its _tasks/.
const MovedOutName = "movedout.json"

// movedOut: a space's Moved out as its file keeps it.
type movedOut struct {
	Entries []*movedEntry `json:"entries"`
}

// movedEntry: what a move took out of the space, as it was then: its
// kind, the list it is listed under (List, which follows the list's
// rename) and the one it left (Left), who moved it and when, where it went
// (To, an owner as text, and ToList), a list's settings and owners, and its
// tasks as their files had them. Files: each task's files then, by their
// paths in its folder of _tasks/files/, which the space's history holds at
// Commit, the commit it was at when the move was written (the one the
// move's commit follows).
type movedEntry struct {
	ID       string              `json:"id"`
	Kind     string              `json:"kind"`
	List     string              `json:"list"`
	Left     string              `json:"left"`
	By       string              `json:"by"`
	At       string              `json:"at"`
	To       string              `json:"to"`
	ToList   string              `json:"to_list"`
	Settings map[string]string   `json:"settings,omitempty"`
	Owners   []string            `json:"owners,omitempty"`
	Files    map[string][]string `json:"files,omitempty"`
	Commit   string              `json:"commit,omitempty"`
	Tasks    json.RawMessage     `json:"tasks"`
	tasks    []*Task
}

// movedOutPath: the file of the Moved out of owner's space.
func (wk *Wiki) movedOutPath(owner Owner) string {
	return filepath.Join(wk.TaskFiles.Dir(owner), MovedOutName)
}

// readMovedOut: the Moved out kept at path, owner's: none where there is
// no file; taskfiles.ErrCorrupt where it can't be read (an entry without
// tasks, or with an item that is no task, too), so a write refuses rather
// than writing over what it keeps. Keys Zonewiki doesn't know are not
// kept: a write leaves them out.
func (wk *Wiki) readMovedOut(path string, owner Owner) (*movedOut, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &movedOut{}, nil
	}
	var m movedOut
	if err != nil || json.Unmarshal(raw, &m) != nil {
		return nil, taskfiles.ErrCorrupt
	}
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return e == nil })
	for _, e := range m.Entries {
		var items []json.RawMessage
		var ok bool
		// Every item a task: one left out (Parse leaves out what isn't an
		// object) would be written back without it.
		if e.tasks, ok = taskmodel.Parse(e.Tasks); !ok || json.Unmarshal(e.Tasks, &items) != nil || len(items) == 0 || len(e.tasks) != len(items) {
			return nil, taskfiles.ErrCorrupt
		}
		for _, t := range e.tasks {
			t.Owner = owner
		}
	}
	return &m, nil
}

// write: m at path, atomically, in wk; the file goes where nothing is
// kept. What it lists is kept for a move's check (Wiki.movedOutCounts).
func (m *movedOut) write(wk *Wiki, path string) error {
	m.Entries = slices.DeleteFunc(m.Entries, func(e *movedEntry) bool { return len(e.tasks) == 0 })
	if len(m.Entries) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	for _, e := range m.Entries {
		text, err := taskmodel.Encode(e.tasks)
		if err != nil {
			return err
		}
		e.Tasks = json.RawMessage(text)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return err
	}
	return atomicfile.Write(path, b.String())
}

// movedOutRenamed: the list old of owner is to be renamed to name: its
// Moved out with what it lists under old listed under name, for the
// rename to write (read while it plans, before anything is written: one
// that can't be read refuses it); nil when nothing was kept of the list.
func (wk *Wiki) movedOutRenamed(owner Owner, old, name string) (*movedOut, error) {
	m, err := wk.readMovedOut(wk.movedOutPath(owner), owner)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, e := range m.Entries {
		if e.List == old {
			e.List, changed = name, true
		}
	}
	if !changed {
		return nil, nil
	}
	return m, nil
}
