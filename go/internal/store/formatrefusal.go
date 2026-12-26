// Why a wiki's folder isn't opened by its format (The data format in
// docs/spec/deployment.md): this Zonewiki serves ReposFormat alone.
// Zonewiki 0.9 was the last whose zonewiki format took a wiki there, so
// one in an older format, or one whose change 0.9 began and didn't
// finish, is refused, nothing written, and sent to 0.9.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// What Zonewiki 0.9's zonewiki format keeps in .zone while it changes a
// wiki: its journal, from its first step to its last, and the stage, the
// new layout it puts together, gone after its last rename. Read here only
// to refuse a change that didn't finish (formatUnfinishedIn).
const (
	formatJournalName = "format-journal.json"
	formatStageName   = "format-stage"
)

// formatArchiveName: where in .zone that change kept the wiki as it was
// before: its .git, its other root entries and its old .zone. It stays on
// the disk of every wiki it changed.
const formatArchiveName = "archive/before-format-4"

// FormatRefusalIn: why neither a start nor a command (but an import into
// an empty folder) opens the wiki in dir, the one check of its format
// that they ask (the commands by Store.FormatRefusal): a change of format
// not finished, or a format that can't be read (formatUnfinishedIn); then
// the format: a newer Zonewiki's or an older one's refused
// (formatNotServed); a folder without the file that keeps a store per
// space (splitWikiErrorIn: a wiki in ReposFormat that lost it; one in
// SQLite: formatNone) told to put it back; one that is a wiki from before
// the file, or holds files (filesWithoutFormat, as NewWikiError judges
// it), in formatNotServed's and filesWithoutFormatError's words; a folder
// that can't be looked at refused. Nil in ReposFormat, and for a folder
// that holds nothing of a wiki's (a new wiki).
//
//zone:door
func FormatRefusalIn(dir string) error {
	n, err := formatUnfinishedIn(dir)
	switch {
	case err != nil:
		return err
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

// formatUnfinishedIn: the format of the wiki in dir (ReadFormatIn, 0: no
// file), or why it isn't known to be whole: a newer Zonewiki's (whose
// journal would be its own); a change of format begun and not finished,
// by its journal, whatever it and the format files say (0.9 reads them),
// or by its stage; the archive a change leaves beside a format below
// ReposFormat (formatArchiveLeft); a format that can't be read. An error
// too where the journal, the stage or the archive can't be looked for:
// never read as "none there". The journal is looked for before the format
// is read, so a 0.9 that changes the wiki meanwhile isn't missed.
func formatUnfinishedIn(dir string) (int, error) {
	journal := filepath.Join(StateDirIn(dir), formatJournalName)
	begun, err := formatTrace(journal)
	if err != nil {
		return 0, err
	}
	n, err := ReadFormatIn(dir)
	switch {
	case err == nil && n > ReposFormat:
		return 0, newerFormat(n)
	case begun:
		return 0, formatUnfinished(journal)
	case err != nil:
		return 0, fmt.Errorf("the wiki's format can't be read (%w)", err)
	}
	stage := filepath.Join(StateDirIn(dir), formatStageName)
	switch staged, err := formatTrace(stage); {
	case err != nil:
		return 0, err
	case staged && n == ReposFormat: // the stage goes after the last rename, the journal after it: without the journal 0.9 can't finish either
		return 0, fmt.Errorf("a change of the wiki to format %d began and didn't finish (%s is there), and its journal %s is gone, "+
			"without which it can't be finished: restore the snapshot taken before it", ReposFormat, stage, journal)
	case staged:
		return 0, formatUnfinished(stage)
	case n < ReposFormat:
		return n, formatArchiveLeft(dir, n)
	}
	return n, nil
}

// formatUnfinished: formatUnfinishedIn's words for a change of format of
// which trace is there.
func formatUnfinished(trace string) error {
	return fmt.Errorf("a change of the wiki to format %d began and didn't finish (%s is there): "+
		"finish it with Zonewiki 0.9's zonewiki format, then start this Zonewiki", ReposFormat, trace)
}

// formatTrace: whether path, something a change of format leaves, is
// there; an error where that can't be told.
func formatTrace(path string) (bool, error) {
	switch _, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s can't be looked for, to see whether a change of the wiki's format didn't finish (%v)", path, err)
	}
	return true, nil
}

// formatArchiveLeft: for a wiki in format n, below ReposFormat, an error
// where the archive a change of format leaves is there (its format file
// lost: the spaces have their own repositories) or can't be looked for;
// nil where it isn't.
func formatArchiveLeft(dir string, n int) error {
	archive := filepath.Join(StateDirIn(dir), filepath.FromSlash(formatArchiveName))
	if there, err := formatTrace(archive); !there {
		return err
	}
	return fmt.Errorf("the wiki is in format %d by its format file (0: none), but %s is there, which its change to format %d left. If each space's folder is a repository of its own and the root is none, the wiki was changed and its format file was lost: write %d into %s. Otherwise, or where you can't tell, restore the whole wiki, every file of its folder, from one backup; leave the archive where it is until then, since without it a start makes a repository at the root over the spaces' own",
		n, archive, ReposFormat, ReposFormat, FormatFileName)
}

// FormatArchiveKept: the copy of the wiki from before its change of format
// (formatArchiveName) is there, or whether it is can't be told.
func (st *Store) FormatArchiveKept() bool {
	there, err := formatTrace(filepath.Join(StateDirIn(st.Cfg.Data), filepath.FromSlash(formatArchiveName)))
	return there || err != nil
}

// newerFormat: why a wiki in format n, above ReposFormat, isn't opened:
// a newer Zonewiki wrote it.
func newerFormat(n int) error {
	return newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), ReposFormat)
}

// runsOn08: what every refusal of a wiki from Zonewiki 0.8 or older says
// of it: 0.9's zonewiki format took none of them either.
const runsOn08 = "this release doesn't open such a wiki, and there is no upgrade: it runs on with Zonewiki 0.8"

// NoUpgradeFrom08: runsOn08 for the commands' own texts (an import's
// refusal, the command upgrade).
//
//zone:door
func NoUpgradeFrom08() string { return runsOn08 }

// formatNotServed: why a wiki in format n, not ReposFormat, isn't
// opened: a newer Zonewiki's (newerFormat); TabsFormat, which Zonewiki
// 0.9 changes; or an older one, for which nothing was built (runsOn08),
// an archive of it neither, as an import refuses it.
func formatNotServed(n int) error {
	switch {
	case n > ReposFormat:
		return newerFormat(n)
	case n == TabsFormat:
		return fmt.Errorf("this wiki's files are in format %d, and this Zonewiki serves format %d only: "+
			"stop the Zonewiki that serves it, if one does, take a snapshot of its folder and run Zonewiki 0.9's zonewiki format on it first", n, ReposFormat)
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
