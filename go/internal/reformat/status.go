// How far the format of a wiki's folder got (design-6c sections 6.3 and
// 9): the number in its root .zone-format and the step its journal says.
// What zonewiki format --status prints, and what a start asks after 6e.

package reformat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"zonewiki/internal/store"
)

// JournalName: the format's journal in .zone (design-6c section 4),
// written whole at each of its steps, removed at its end.
const JournalName = "format.json"

// The steps a journal says (Progress.Journal), and JournalNone where
// there is none.
const (
	JournalNone   = "none"
	JournalStage  = "stage"
	JournalSwitch = "switch"
	JournalDone   = "done"
)

// Progress: the wiki's format (its root .zone-format, 0 where there is
// none) and the step of the format's journal (JournalNone where there is
// none), as zonewiki format --status --json prints them.
type Progress struct {
	Format  int    `json:"format"`
	Journal string `json:"journal"`
}

// Status: how far the format of the wiki in the folder dir got. An error
// where the format file or the journal can't be read, or the journal
// names no step it knows: never read as "no format there".
func Status(dir string) (Progress, error) {
	n, err := store.ReadFormatFile(filepath.Join(dir, store.FormatFileName))
	if err != nil {
		return Progress{}, fmt.Errorf("%s can't be read: %w", store.FormatFileName, err)
	}
	journal := filepath.Join(store.StateDirIn(dir), JournalName)
	b, err := os.ReadFile(journal)
	if errors.Is(err, fs.ErrNotExist) {
		return Progress{Format: n, Journal: JournalNone}, nil
	}
	if err != nil {
		return Progress{}, err
	}
	var j struct {
		Step string `json:"step"`
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return Progress{}, fmt.Errorf("%s can't be read: %w", journal, err)
	}
	if !slices.Contains([]string{JournalStage, JournalSwitch, JournalDone}, j.Step) {
		return Progress{}, fmt.Errorf("%s names no step this Zonewiki knows (%q)", journal, j.Step)
	}
	return Progress{Format: n, Journal: j.Step}, nil
}
