// The format's rewrite of the .zone state files for the new layout
// (design-6c section 8): the stage's hook, filled by 6c4a (the watch
// files, watch.go) and 6c4b (the rest, here).

package reformat

import (
	"io/fs"
	"path"
	"strings"
	"time"
)

// StateOut: what State makes of the old .zone. Every file of it that
// neither Write nor Archive names, the stage copies into the new .zone
// byte for byte, so that a file the format doesn't know is kept. But
// the stage itself skips, and never copies nor archives, what is its own
// or rebuilt: format/ (the stage's own folder, which would copy into
// itself), format.json, archive/, the lock files (*.lock) and index/
// (removed and rebuilt after the switch, design-6c section 8 and P10).
// State never names these.
type StateOut struct {
	// Write: the files of the new .zone that State makes (re-keyed,
	// rewritten, new), by their names relative to .zone, slash-separated.
	// One of the same name as an old file replaces it.
	Write map[string][]byte
	// Archive: the old .zone's files and folders (names relative to it)
	// that go to the archive alone, not into the new .zone: an orphan's
	// draft, aside/<n>, tmp/, imports/, a file Write replaced under
	// another name.
	Archive []string
	// Report: what the summary says of the state files.
	Report StateReport
}

// StateReport: what State tells the run's summary (design-6c section 9).
type StateReport struct {
	WatchesDropped int // watch entries dropped: of a folder spanning spaces, or an orphan's
	// WatchesDroppedBy: WatchesDropped by whose watch file they were in,
	// so that an admin can tell whom; nil where none was dropped.
	WatchesDroppedBy map[string]int
}

// StateIn: what State reads. A later input is a new field, so that
// what the stage calls stays as it is.
type StateIn struct {
	Plan *Plan
	// Old: the old .zone, read only; the stage hands it os.DirFS, a
	// test fstest.MapFS.
	Old fs.FS
	// FirstShas: each space's repo's first commit, by its key: what
	// seen marks and tasks-checked lines go to.
	FirstShas map[string]string
	// Now: what a draft's age is told by.
	Now time.Time
	// OldHead: the sha of the old repo's head the plan was made from:
	// what the old tasks-checked mark must vouch for.
	OldHead string
	// LeftoversTouchedTasks: whether P1's leftover commit changed a task
	// file; then no tasks-checked line is written (the first start
	// checks them all).
	LeftoversTouchedTasks bool
}

// State: the new .zone for in.Plan from in.Old. Pure: it reads Old
// alone and writes nothing; the stage writes StateOut. The watch files
// are re-keyed (watchFiles); until 6c4b fills the rest, every other file
// is copied as it is. An error names the file that can't be carried
// over, and the run stops on it.
func State(in StateIn) (StateOut, error) {
	var out StateOut
	watches, dropped, err := watchFiles(in)
	if err != nil {
		return StateOut{}, err
	}
	out.Write, out.Report.WatchesDroppedBy = watches, dropped
	for _, n := range dropped {
		out.Report.WatchesDropped += n
	}
	return out, nil
}

// StageDirName: the stage's own folder in .zone (format/), which
// StateKept never keeps.
const StageDirName = "format"

// StateKept: the old .zone's entry name (relative to it, slash-separated;
// a folder where dir) is one the stage carries over (copies, or State
// writes or archives): not the stage's own or rebuilt ones of StateOut's
// list: the stage's folder, the journal, archive/, index/ and the lock
// files at the top of .zone.
func StateKept(name string, dir bool) bool {
	top, _, _ := strings.Cut(name, "/")
	switch {
	case top == StageDirName || top == "archive" || top == "index" || name == JournalName:
		return false
	case !dir && name == top && path.Ext(name) == ".lock":
		return false
	}
	return true
}
