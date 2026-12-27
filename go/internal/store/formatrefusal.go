// Why a wiki's folder isn't opened by its format (The data format in
// docs/spec/deployment.md): this Zonewiki serves ReposFormat alone. A wiki
// in another, or one an older Zonewiki was cut off in, is refused, nothing
// written.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// formatArchiveName: where in .zone a change to ReposFormat by an older
// Zonewiki kept the wiki as it was before: its .git, its other root entries
// and its old .zone. It stays on the disk of every wiki it changed.
const formatArchiveName = "archive/before-format-4"

// FormatRefusalIn: why neither a start nor a command (but an import into
// an empty folder) opens the wiki in dir, the one check of its format
// that they ask (the commands by Store.FormatRefusal): something an older
// Zonewiki left cut off, or a format that can't be read
// (formatUnfinishedIn); then the format: a newer Zonewiki's or an older one's refused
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
// leavings would be its own); what an older one left cut off (cutOffIn),
// whatever the format files say; a format that can't be read; the archive
// a change of format leaves beside a format below ReposFormat
// (formatArchiveLeft). The leavings are looked for before the format is
// read, so an older Zonewiki that changes the wiki meanwhile isn't missed.
func formatUnfinishedIn(dir string) (int, error) {
	cut := cutOffIn(dir)
	n, err := ReadFormatIn(dir)
	switch {
	case err == nil && n > ReposFormat:
		return 0, newerFormat(n)
	case cut != nil:
		return 0, cut
	case err != nil:
		return 0, fmt.Errorf("the wiki's format can't be read (%w)", err)
	case n < ReposFormat:
		return n, formatArchiveLeft(dir, n)
	}
	return n, nil
}

// cutOffIn: why the wiki in dir isn't opened where .zone holds what an
// older Zonewiki leaves of a step over the whole wiki that was cut off (a
// change of format's journals and stage, an adopt's journal, the journal
// of the move into spaces/): the folder may look like a new wiki's, or a
// space's place like a free one. An error too where one can't be looked
// for: never read as "none there".
func cutOffIn(dir string) error {
	for _, name := range []string{"format-journal.json", "format-stage", "format.json", "adopt.json", "spaces-move.json"} {
		path := filepath.Join(StateDirIn(dir), name)
		switch there, err := formatTrace(path); {
		case err != nil:
			return err
		case there:
			return fmt.Errorf("an older Zonewiki was cut off as it changed this wiki (%s is there): start 0.10.0 on it first", path)
		}
	}
	return nil
}

// formatTrace: whether path, something an older Zonewiki leaves, is
// there; an error where that can't be told.
func formatTrace(path string) (bool, error) {
	there, err := liesAt(path)
	if err != nil {
		return false, fmt.Errorf("%s can't be looked for, to see whether an older Zonewiki was cut off as it changed this wiki (%v)", path, err)
	}
	return there, nil
}

// liesAt: whether anything is at path, a link too; the system's error
// where that can't be told.
func liesAt(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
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
// (formatArchiveName) is there; an error where that can't be told.
func (st *Store) FormatArchiveKept() (bool, error) {
	return liesAt(filepath.Join(StateDirIn(st.Cfg.Data), filepath.FromSlash(formatArchiveName)))
}

// newerFormat: why a wiki in format n, above ReposFormat, isn't opened:
// a newer Zonewiki wrote it.
func newerFormat(n int) error {
	return newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), ReposFormat)
}

// GoUp: what the refusal of a wiki, or of an archive of one, in a format
// before ReposFormat says to do.
// Open to main for the import.
//
//zone:door main
const GoUp = "go up release by release, which works from format 3 on (Wikis of an earlier Zonewiki, in the manual)"

// runsOn08: what the refusal of a folder that may be a wiki from Zonewiki
// 0.8 or older says of it.
const runsOn08 = "this release doesn't open such a wiki, and there is no upgrade: it runs on with Zonewiki 0.8"

// NoUpgradeFrom08: runsOn08 for the refusal of the command upgrade.
//
//zone:door
func NoUpgradeFrom08() string { return runsOn08 }

// formatNotServed: why a wiki in format n, not ReposFormat, isn't
// opened: a newer Zonewiki's (newerFormat), or an older one's.
func formatNotServed(n int) error {
	switch {
	case n > ReposFormat:
		return newerFormat(n)
	case n > 0:
		return fmt.Errorf("this wiki is in format %d, and this Zonewiki opens format %d only: %s", n, ReposFormat, GoUp)
	}
	return fmt.Errorf("this wiki has no format file, and this Zonewiki opens format %d only: %s, or restore the file from a backup if it was lost", ReposFormat, GoUp)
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
