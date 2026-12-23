// How far the format of a wiki's folder got (design-6c sections 6.3 and
// 9): the number in its format file and the step its journal says.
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
const FormatJournalName = "format-journal.json"

// The steps a journal says (FormatProgress.Journal), and FormatJournalNone where
// there is none.
const (
	FormatJournalNone   = "none"
	FormatJournalStage  = "stage"
	FormatJournalSwitch = "switch"
	FormatJournalDone   = "done"
)

// FormatProgress: the wiki's format (ReadFormatIn, 0 where there is
// none) and the step of the format's journal (FormatJournalNone where there is
// none), as zonewiki format --status --json prints them.
type FormatProgress struct {
	Format  int    `json:"format"`
	Journal string `json:"journal"`
}

// ReadFormatProgress: how far the format of the wiki in the folder dir got. An error
// where the format file or the journal can't be read, or the journal
// names no step it knows: never read as "no format there". With a journal
// the guard alone says format 4 (readFormatIn): the switch began.
func ReadFormatProgress(dir string) (FormatProgress, error) {
	step, err := readFormatJournal(dir)
	if err != nil {
		return FormatProgress{}, err
	}
	said, err := readFormatIn(dir, step != FormatJournalNone)
	if err != nil {
		return FormatProgress{}, err
	}
	return FormatProgress{Format: said.n, Journal: step}, nil
}

// readFormatJournal: the step the format's journal in dir's .zone says,
// FormatJournalNone where there is none; an error where it can't be read
// or names no step this Zonewiki knows.
func readFormatJournal(dir string) (string, error) {
	journal := filepath.Join(StateDirIn(dir), FormatJournalName)
	b, err := os.ReadFile(journal)
	if errors.Is(err, fs.ErrNotExist) {
		return FormatJournalNone, nil
	}
	if err != nil {
		return "", err
	}
	var j struct {
		Step string `json:"step"`
	}
	if err := json.Unmarshal(b, &j); err != nil {
		return "", fmt.Errorf("%s can't be read: %w", journal, err)
	}
	if !slices.Contains([]string{FormatJournalStage, FormatJournalSwitch, FormatJournalDone}, j.Step) {
		return "", fmt.Errorf("%s names no step this Zonewiki knows (%q)", journal, j.Step)
	}
	return j.Step, nil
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
// there". A format above 4 is a newer Zonewiki's, its journal too, and
// refused as such (newerFormat). Nil where none was cut off.
func FormatCutOffIn(dir string) error {
	p, err := ReadFormatProgress(dir)
	return formatCutOff(dir, p, err)
}

// formatCutOff: FormatCutOffIn of the wiki in dir by its progress p as
// read once (ReadFormatProgress, err its error).
func formatCutOff(dir string, p FormatProgress, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("how far a format of the wiki got can't be read (%w)", err)
	case p.Format > ReposFormat: // a newer Zonewiki's, its journal too: never this release's switch to finish
		return newerFormat(p.Format)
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
// commands by Store.FormatRefusal). Its format file and journal read
// once (ReadFormatProgress), so a format writing between two reads can't
// pass a folder half-switched: a format cut off in its switch, or
// progress that can't be read (formatCutOff); then the format: a newer
// Zonewiki's refused, format 3 named to zonewiki format, formats 1 and 2
// said to have no upgrade (formatNotServed); a folder without
// the file that keeps a store per space (splitWikiErrorIn: a wiki in
// ReposFormat that lost it; one in SQLite: formatNone) told to put it
// back; one that is a wiki from before the file, or holds files
// (filesWithoutFormat, as NewWikiError judges it), in formatNotServed's
// and filesWithoutFormatError's words; a
// folder that can't be looked at refused. Nil in ReposFormat, and for a
// folder that holds nothing of a wiki's (a new wiki).
func FormatRefusalIn(dir string) error {
	p, err := ReadFormatProgress(dir)
	if err := formatCutOff(dir, p, err); err != nil {
		return err
	}
	switch n := p.Format; {
	case n == ReposFormat:
		return nil
	case n != 0:
		return formatNotServed(n)
	}
	if err := splitWikiErrorIn(dir); err != nil {
		return err // a wiki in ReposFormat that lost its format file: put it back
	}
	switch old, names, err := filesWithoutFormat(dir); {
	case err != nil:
		return err
	case old:
		return formatNone(dir)
	default:
		return filesWithoutFormatError(dir, names)
	}
}

// newerFormat: why a wiki in format n, above ReposFormat, isn't opened:
// a newer Zonewiki wrote it (FormatRefusalIn, and TakeFolder's
// folderRefusal for every command).
func newerFormat(n int) error {
	return newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), ReposFormat)
}

// runsOn08: what every refusal of a wiki from Zonewiki 0.8 or older says
// of it: no way into this release is built, and the way on it has.
const runsOn08 = "this release doesn't open such a wiki, and there is no upgrade: it runs on with Zonewiki 0.8"

// NoUpgradeFrom08: runsOn08 for the commands' own texts (an import's
// refusal, the command upgrade).
func NoUpgradeFrom08() string { return runsOn08 }

// formatNotServed: why a wiki in format n, not ReposFormat, isn't
// opened: a newer Zonewiki's (newerFormat); TabsFormat, which zonewiki
// format moves (the git store's command: a build on another store,
// openStore, names the git store's build); or an older one, for which
// nothing is built (runsOn08), an archive of it neither, as an import
// refuses it.
func formatNotServed(n int) error {
	switch {
	case n > ReposFormat:
		return newerFormat(n)
	case n == TabsFormat && openStore != nil:
		return fmt.Errorf("this wiki's files are in format %d, one git repository, which this build's store doesn't read: "+
			"take a snapshot of its folder and run zonewiki format of the build with the git store, which serves it then", n)
	case n == TabsFormat:
		return fmt.Errorf("this wiki's files are in format %d; this Zonewiki keeps each space in a repository of its own (format %d). "+
			"Stop the Zonewiki that serves it, if one does, take a snapshot of its folder, then run zonewiki format (--dry-run shows what it will do) and start again",
			n, ReposFormat)
	case n > 0:
		return fmt.Errorf("this wiki's files are in format %d (%s), from Zonewiki 0.8 or older: %s. "+
			"An archive of it (zonewiki export) is no way in either: zonewiki import refuses it", n, OldFormatFileName, runsOn08)
	}
	return fmt.Errorf("this wiki has no format file, as one of Zonewiki 0.8 or older from before %s: %s. "+
		"An archive of it (zonewiki export) is no way in either: zonewiki import refuses it. If it had the file and lost it, restore it from a backup", OldFormatFileName, runsOn08)
}

// formatNone: FormatRefusalIn's words for the folder dir, served before
// and without a format file: where a store that keeps a wiki whole has
// its database there (openStore: SQLite), a wiki that lost the file,
// told to put it back; else one from before it (formatNotServed). An error
// too where the database can't be looked for.
func formatNone(dir string) error {
	if openStore == nil {
		return formatNotServed(0)
	}
	switch _, err := os.Lstat(filepath.Join(dir, DBName)); {
	case errors.Is(err, fs.ErrNotExist):
		return formatNotServed(0)
	case err != nil:
		return fmt.Errorf("%s can't be looked for in %s, to see whether the wiki there lost its %s (%v)", DBName, dir, FormatFileName, err)
	}
	return fmt.Errorf("the wiki in %s (%s) has lost its %s: put it back (%d for a wiki on a space's paths), from a backup where there is one, and start again",
		dir, DBName, FormatFileName, ReposFormat)
}

// FormatStageDirName: the stage's own folder in .zone (format-stage/,
// beside the format file), which StateKept never keeps.
const FormatStageDirName = "format-stage"

// FormatArchiveDirName: where in .zone the switch keeps the wiki as it
// was before the format, whichever format that was: its .git, its other
// root entries and its old .zone.
const FormatArchiveDirName = "archive/before-format-4"

// FormatArchiveKept: the copy of the wiki from before its change of format
// (FormatArchiveDirName) is there, or whether it is can't be told.
func (st *Store) FormatArchiveKept() bool {
	_, err := os.Lstat(filepath.Join(StateDirIn(st.Cfg.Data), filepath.FromSlash(FormatArchiveDirName)))
	return !errors.Is(err, fs.ErrNotExist)
}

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
	return fmt.Errorf("the wiki is in format %d by its format file (0: none), but %s is there, which a format leaves. If each space's folder under spaces/ is a repository of its own and the root is none, the wiki was formatted and its tombstone was lost: write 4 into %s. Otherwise, or where you can't tell, restore the whole wiki, every file of its folder, from one backup; leave the archive where it is until then, since without it a start makes a repository at the root over the spaces' own",
		n, archive, FormatFileName)
}
