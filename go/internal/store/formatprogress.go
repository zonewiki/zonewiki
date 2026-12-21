// How far the format of a wiki's folder got (design-6c sections 6.3 and
// 9): the number in its root .zone-format and the step its journal says.
// What zonewiki format --status prints, and what a start asks after 6e.

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// FormatJournalName: the format's journal in .zone (design-6c section 4),
// written whole at each of its steps, removed at its end.
const FormatJournalName = "format.json"

// The steps a journal says (FormatProgress.Journal), and FormatJournalNone where
// there is none.
const (
	FormatJournalNone   = "none"
	FormatJournalStage  = "stage"
	FormatJournalSwitch = "switch"
	FormatJournalDone   = "done"
)

// FormatProgress: the wiki's format (its root .zone-format, 0 where there is
// none) and the step of the format's journal (FormatJournalNone where there is
// none), as zonewiki format --status --json prints them.
type FormatProgress struct {
	Format  int    `json:"format"`
	Journal string `json:"journal"`
}

// ReadFormatProgress: how far the format of the wiki in the folder dir got. An error
// where the format file or the journal can't be read, or the journal
// names no step it knows: never read as "no format there".
func ReadFormatProgress(dir string) (FormatProgress, error) {
	n, err := ReadFormatFile(filepath.Join(dir, FormatFileName))
	if err != nil {
		return FormatProgress{}, fmt.Errorf("%s can't be read: %w", FormatFileName, err)
	}
	journal := filepath.Join(StateDirIn(dir), FormatJournalName)
	b, err := os.ReadFile(journal)
	if errors.Is(err, fs.ErrNotExist) {
		return FormatProgress{Format: n, Journal: FormatJournalNone}, nil
	}
	if err != nil {
		return FormatProgress{}, err
	}
	var j struct {
		Step string `json:"step"`
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return FormatProgress{}, fmt.Errorf("%s can't be read: %w", journal, err)
	}
	if !slices.Contains([]string{FormatJournalStage, FormatJournalSwitch, FormatJournalDone}, j.Step) {
		return FormatProgress{}, fmt.Errorf("%s names no step this Zonewiki knows (%q)", journal, j.Step)
	}
	return FormatProgress{Format: n, Journal: j.Step}, nil
}

// FormatCutOffIn: why the wiki in dir is cut off in a format's switch, which
// nothing but zonewiki format may open: its journal past the stage
// (switch, done) whatever the format file says, the tombstone (format 4)
// beside any journal, or format 4 with the stage still there and no
// journal (the journal lost: the switch removes the stage only after its
// last rename), or a format below 4 beside the archive the switch leaves
// (FormatArchiveDirName: the tombstone lost, whose start would make the
// root a repository over the spaces' own). Each says what to do. An
// error too where the format file or the journal can't be read, or the
// stage or the archive can't be looked for: never read as "no format
// there". Nil where none was cut off. First a newer Zonewiki's format
// files in .zone (newerFormatFilesError, what OtherStoreError asks
// first): its own switch cut off, whose journal has this one's name and
// steps, is worded as the newer layout, never as a switch to finish here.
func FormatCutOffIn(dir string) error {
	if err := newerFormatFilesError(StateDirIn(dir)); err != nil {
		return err
	}
	p, err := ReadFormatProgress(dir)
	switch {
	case err != nil:
		return fmt.Errorf("how far a format of the wiki got can't be read (%w)", err)
	case p.Journal == FormatJournalSwitch || p.Journal == FormatJournalDone || (p.Format >= ReposFormat && p.Journal != FormatJournalNone):
		return fmt.Errorf("a format of the wiki was cut off in its switch (format %d, its journal says %s): run zonewiki format again to finish it", p.Format, p.Journal)
	case p.Format < ReposFormat:
		return formatArchiveLeft(dir, p.Format)
	}
	stage := filepath.Join(StateDirIn(dir), FormatStageDirName)
	switch _, err := os.Lstat(stage); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked for, to see whether a format was cut off in its switch (%v)", stage, err)
	}
	return fmt.Errorf("a format of the wiki was cut off in its switch (format %d, the stage %s still there) and its journal %s is gone: without it the switch can't be finished; restore the snapshot taken before the format",
		p.Format, stage, filepath.Join(StateDirIn(dir), FormatJournalName))
}

// FormatRefusalIn: why neither a start nor a command but zonewiki format
// (and an import into an empty folder) opens the wiki in dir, the one
// check of design-6e's S3 that the start and the commands ask (the
// commands by Store.FormatRefusal): a format cut off in its switch
// (FormatCutOffIn), then the format its .zone-format says. Refused: a
// file that can't be read, a newer Zonewiki's format, format 3 (named
// to zonewiki format), formats 1 and 2 and a wiki served before the file
// (start it once with Zonewiki 0.9 first): one served before the file
// or imported from an archive of before it (wikiBeforeFormatFile), or
// either file that can't be looked for. Nil in ReposFormat, and in a
// folder with none of them (a new wiki, whose folder the start judges
// after).
func FormatRefusalIn(dir string) error {
	if err := FormatCutOffIn(dir); err != nil {
		return err
	}
	n, err := ReadFormatFile(filepath.Join(dir, FormatFileName))
	switch {
	case err != nil:
		return fmt.Errorf("%s can't be read (%v), so how the wiki's files are kept is unknown: take it back from a backup", FormatFileName, err)
	case n > ReposFormat:
		return newerFormat(n)
	case n == ReposFormat:
		return nil
	case n == TabsFormat:
		return fmt.Errorf("this wiki's files are in format %d; this Zonewiki keeps each space in a repository of its own (format %d). Back the folder up, then run zonewiki format (--dry-run shows what it will do) and start again",
			n, ReposFormat)
	case n > 0:
		return formatTooOld(n)
	}
	switch old, err := wikiBeforeFormatFile(dir); {
	case err != nil:
		return err
	case old:
		return formatTooOld(0)
	}
	return nil
}

// wikiBeforeFormatFile: whether the folder dir, without .zone-format,
// holds a wiki from before the file: one a Zonewiki served (only a
// start writes .zone/secret_key, SecretKey) or zonewiki import made
// from an archive of before it (.zone/imported, ImportedName). An error
// where either can't be looked for: never read as no wiki.
func wikiBeforeFormatFile(dir string) (bool, error) {
	for _, path := range []string{secretKeyPath(dir), filepath.Join(StateDirIn(dir), ImportedName)} {
		switch _, err := os.Lstat(path); {
		case err == nil:
			return true, nil
		case !errors.Is(err, fs.ErrNotExist):
			return false, fmt.Errorf("%s can't be looked for, to see whether the wiki is from before %s (%v)", path, FormatFileName, err)
		}
	}
	return false, nil
}

// newerFormat: why a wiki in format n, above ReposFormat, isn't opened:
// a newer Zonewiki wrote it (FormatRefusalIn, and TakeFolder's
// folderLayout for every command).
func newerFormat(n int) error {
	return newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), ReposFormat)
}

// formatTooOld: FormatRefusalIn's words for a wiki in format n, below
// TabsFormat (0: served before .zone-format), which zonewiki format
// doesn't take on: Zonewiki 0.9 takes it to TabsFormat first.
func formatTooOld(n int) error {
	return fmt.Errorf("this wiki's files are in format %d (%s; 0: none, from before the file), older than zonewiki format takes on: start it once with Zonewiki 0.9, which takes it to format %d, then run zonewiki format and start again",
		n, FormatFileName, TabsFormat)
}

// FormatStageDirName: the stage's own folder in .zone (format/), which
// StateKept never keeps.
const FormatStageDirName = "format"

// FormatArchiveDirName: where in .zone the switch keeps the wiki as it
// was in format 3 (TabsFormat): its .git, its other root entries and its
// old .zone.
const FormatArchiveDirName = "archive/format-3"

// formatArchiveLeft: for a wiki in format n, below 4, an error where the
// archive a switch leaves is there (the tombstone lost: the spaces have
// their own repositories) or can't be looked for; nil where it isn't.
func formatArchiveLeft(dir string, n int) error {
	archive := filepath.Join(StateDirIn(dir), filepath.FromSlash(FormatArchiveDirName))
	switch _, err := os.Lstat(archive); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked for, to see whether the wiki was formatted (%v)", archive, err)
	}
	return fmt.Errorf("the wiki is in format %d by its %s (0: none), but %s is there, which a format leaves. If each space's folder under spaces/ is a repository of its own and the root is none, the wiki was formatted and its tombstone was lost: write 4 into %s. Otherwise, or where you can't tell, restore the whole wiki, every file of its folder, from one backup; leave the archive where it is until then, since without it a start makes a repository at the root over the spaces' own",
		n, FormatFileName, archive, FormatFileName)
}
