// The format's rewrite of the .zone state files for the new layout
// (design-6c section 8): the stage's hook, filled by 6c4a (the watch
// files, watch.go) and 6c4b (the rest, here).

package reformat

import (
	"io/fs"
	"time"
)

// StateOut: what State makes of the old .zone. Every file of it that
// neither Write nor Archive names, the stage copies into the new .zone
// byte for byte, so that a file the format doesn't know is kept.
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
}

// State: the new .zone for the plan pl, from old (the old .zone, read
// only; the stage hands it os.DirFS or a test fstest.MapFS),
// firstShas (each space's repo's first commit, by its key: what seen
// marks go to) and now (what a draft's age is told by). Pure: it reads
// old alone and writes nothing; the stage writes StateOut. Until 6c4
// fills it, nothing is rewritten: every file copied as it is.
func State(pl *Plan, old fs.FS, firstShas map[string]string, now time.Time) (StateOut, error) {
	return StateOut{}, nil
}
