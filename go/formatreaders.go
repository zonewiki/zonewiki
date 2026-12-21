// The format's dry run's readers check (step 6e): each file whose readers
// the format would change (reformat's ReadersChanged), in the summary and
// its --json (readers_changed), and the exit it gives a dry run.
package main

import (
	"cmp"
	"fmt"
	"strings"

	"zonewiki/internal/store"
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

// checkReaders: on a dry run (result), every file whose readers the
// format would change into s; r.readersExit set where any would
// (formatExitRefused) or where who reads them can't be told
// (formatExitFailed, why on stderr), never read as the same.
func (r *formatRun) checkReaders(s *formatSummary, result string) {
	if result != "dry-run" {
		return
	}
	if r.plan == nil {
		fmt.Fprintln(r.stderr, "zonewiki format: the readers can't be checked: there is no plan")
		r.readersExit = formatExitFailed
		return
	}
	changed, err := r.plan.ReadersChanged(r.rels)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the readers can't be checked: %v\n", err)
		r.readersExit = formatExitFailed
		return
	}
	for _, c := range changed {
		s.ReadersChanged = append(s.ReadersChanged, formatReadersChange{c.Rel, c.Moved, c.Before, c.After})
	}
	if len(changed) > 0 {
		r.readersExit = formatExitRefused
	}
}

// sayReaders: each file whose readers would change, a line each below
// the summary, as text.
func (r *formatRun) sayReaders(s formatSummary) {
	for _, c := range s.ReadersChanged {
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

// readersExited: the dry run's exit code (code) unless it was 0 and the
// readers check failed it (checkReaders).
func (r *formatRun) readersExited(code int) int {
	if code == 0 {
		return r.readersExit
	}
	return code
}
