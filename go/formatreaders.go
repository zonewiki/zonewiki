// The format's readers check (step 6e): each file whose readers the
// format would change (reformat's ReadersChanged), read against the
// settings the stage wrote, before the stage is removed or switched to;
// in the summary and its --json (readers, readers_changed), and the exit
// it gives a dry run, or the stop it gives a real one.
package main

import (
	"cmp"
	"fmt"
	"strings"

	"zonewiki/internal/store"
)

// The readers check's answers, as --json's readers says them.
const (
	formatReadersSame    = "same"
	formatReadersChanged = "changed"
	formatReadersUnknown = "unknown" // can't be told, or not checked: never read as the same
)

// formatReadersChange: a file whose readers a format would change, as
// --json says it: its path in the old head, where it would go ("" where
// no space keeps it) and who reads it now and who would there (users
// A–Z, then store.Visitor).
type formatReadersChange struct {
	Path   string   `json:"path"`
	Moved  string   `json:"moved"`
	Before []string `json:"before"`
	After  []string `json:"after"`
}

// checkReaders: after the stage, every file whose readers the format
// would change, who would read it read from the settings the stage wrote
// (its state/, as the switch puts it in .zone): r.readers same or
// changed (r.readersChanged the files), or unknown where it can't be
// told (why on stderr), never read as the same.
func (r *formatRun) checkReaders() {
	r.readers, r.readersChanged = formatReadersUnknown, nil
	if r.plan == nil {
		fmt.Fprintln(r.stderr, "zonewiki format: the readers can't be checked: there is no plan")
		return
	}
	after, err := store.SettingsAt(r.stageDir("state"))
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the readers can't be checked: the stage's settings can't be read (%v)\n", err)
		return
	}
	changed, err := r.plan.ReadersChanged(r.rels, after)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the readers can't be checked: %v\n", err)
		return
	}
	r.readers = formatReadersSame
	for _, c := range changed {
		r.readersChanged = append(r.readersChanged, formatReadersChange{c.Rel, c.Moved, c.Before, c.After})
		r.readers = formatReadersChanged
	}
}

// readersExit: a dry run's exit by the readers check: 0 where they stay,
// refused (a line on stderr, refused: readers) where they would change,
// failed where it can't be told.
func (r *formatRun) readersExit() int {
	switch r.readers {
	case formatReadersSame:
		return 0
	case formatReadersChanged:
		fmt.Fprintf(r.stderr, "refused: readers: %d files would change readers: each is a line of the summary\n", len(r.readersChanged))
		return formatExitRefused
	}
	return formatExitFailed
}

// readersStop: a real run's stop before the switch where the readers
// check didn't find them the same; nil where it did.
func (r *formatRun) readersStop() error {
	switch r.readers {
	case formatReadersSame:
		return nil
	case formatReadersChanged:
		return formatStop("readers", "%d files would change readers: each is a line of the summary; the switch isn't begun", len(r.readersChanged))
	}
	return formatStop("readers", "who would read the files after the switch can't be told: the switch isn't begun")
}

// readersWords: the end of a dry run's first line, by the readers check.
func (r *formatRun) readersWords() string {
	switch r.readers {
	case formatReadersSame:
		return "nothing refuses"
	case formatReadersChanged:
		return fmt.Sprintf("readers would change for %d files", len(r.readersChanged))
	}
	return "the readers can't be checked"
}

// sayReaders: each file whose readers would change, a line each below
// the summary, as text: the first formatShownMax, the rest counted.
func (r *formatRun) sayReaders() {
	for i, c := range r.readersChanged {
		if i == formatShownMax {
			fmt.Fprintf(r.stdout, "  and %d more files whose readers would change\n", len(r.readersChanged)-i)
			return
		}
		fmt.Fprintf(r.stdout, "  readers would change: %s -> %s: %s now, %s after\n", c.Path, cmp.Or(c.Moved, "(no space keeps it)"),
			formatReadersSaid(c.Before), formatReadersSaid(c.After))
	}
}

// formatReadersSaid: readers as a line says them, a visitor as such.
func formatReadersSaid(readers []string) string {
	if len(readers) == 0 {
		return "no one"
	}
	said := make([]string, len(readers))
	for i, name := range readers {
		said[i] = name
		if name == store.Visitor {
			said[i] = "a visitor"
		}
	}
	return strings.Join(said, ", ")
}
