// The format of the wiki's files, in .zone-format at its root (The data
// format in docs/spec/deployment.md).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
)

// SpacesFormat: the format in which, with users, a user's and a group's
// pages are in spaces/: the naming at a start writes it (nameWiki), as
// Zonewiki 0.8's move into spaces/ did, and the step to TabsFormat follows
// it in the same start. The checks of a named wiki ask for it (>=).
const SpacesFormat = 2

// TabsFormat: the format in which every task view's tabs are its
// source's, as data: a view's tab names, WIP limits and the tab it opens
// on are in its tabs and its view, not in labels and limit (the step to
// format 3, StepToTabs in go/internal/tasks/tabstep.go).
const TabsFormat = 3

// WikiFormat: the format of the wiki's files this Zonewiki reads and writes. A
// change to what Zonewiki keeps in git that an older Zonewiki would misread raises
// it, with a step at start that takes a wiki of the format before over and
// writes the new number in that step's own commit (WriteWikiFormat): so a
// revert of the commit takes back both, and a Zonewiki that knows only an
// older format refuses the wiki instead of misreading it (CheckWikiFormat).
// Format 1 is the first; 2 (SpacesFormat): with users, a user's and a
// group's pages are in spaces/, not in private/ and groups/ (Zonewiki 0.8
// moved them); 3 (TabsFormat): the views' tabs are data; 4 (ReposFormat):
// each space is a repository of its own. A start serves format 4 alone
// and refuses the others (FormatRefusalIn); zonewiki format takes a wiki
// in format 3 there.
const WikiFormat = ReposFormat

// ReposFormat: the format in which each space is its own repository at
// the wiki's root under its key (place.SpaceStores), as zonewiki format
// (go/format.go, design-6c) leaves a wiki and a new wiki's start writes
// it (StartFolder).
const ReposFormat = 4

// FirstFormat: the format a wiki not named yet is noted as when it is new
// (NoteFormat): no step has anything to do in it, and an older Zonewiki
// reads it as this one does; the naming of its first users takes it on
// from there (SpacesFormat, or WikiFormat at a reload).
const FirstFormat = 1

// FormatFileName: the file at the wiki's root that says which format its
// files are in. It is in git, beside the files it speaks for: a revert, a
// pull or a checkout moves it along with them, which .zone/ (out of git)
// wouldn't; a backup or a copy of the folder has it either way.
const FormatFileName = ".zone-format"

// FormatPath: the wiki's format file (FormatFileName) in its folder.
func (st *Store) FormatPath() string { return FormatPathIn(st.Cfg.Data) }

// FormatPathIn: the format file (FormatFileName) of the wiki in the
// folder dir, the one place that says where it is.
func FormatPathIn(dir string) string { return filepath.Join(dir, FormatFileName) }

// formatRE: what the file says, a number (and a newline).
var formatRE = regexp.MustCompile(`^[0-9]{1,9}$`)

// ReadWikiFormat: the format the wiki's files are in; 0 for a wiki without
// .zone-format (a new one), which a start notes (NoteFormat). An error for a file that says anything but a number.
func (st *Store) ReadWikiFormat() (int, error) { return ReadFormatFile(st.FormatPath()) }

// ReadFormatFile: ReadWikiFormat of the file at path (an import reads the
// one of the wiki it is putting together: transfer.go).
func ReadFormatFile(path string) (int, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	s := strings.TrimSpace(string(b))
	if !formatRE.MatchString(s) {
		return 0, fmt.Errorf("it says %q, not a number", s)
	}
	n, err := strconv.Atoi(s)
	return n, err
}

// CheckWikiFormat: the wiki's format, or why Zonewiki won't start on it: a
// file it can't read, or a format a newer Zonewiki wrote, whose files this
// one would misread and write over. A format cut off in its switch the
// start refused before (FormatCutOffIn, in the wiki's folderError).
func (st *Store) CheckWikiFormat() (int, error) {
	n, err := st.ReadWikiFormat()
	if err != nil {
		return 0, fmt.Errorf("%s can't be read (%v). It says which format the wiki's files are in: take it back "+
			"from the history (git checkout -- %s) or, if no newer Zonewiki ran on this wiki, remove it, and Zonewiki writes "+
			"it again", FormatFileName, err, FormatFileName)
	}
	if n > WikiFormat {
		return 0, st.newerFormatAdvice(fmt.Sprintf("format %d (%s)", n, FormatFileName))
	}
	return n, nil
}

// newerFormatAdvice: CheckWikiFormat's refusal of a newer format (its files
// in what), with the way back the folder has: the commits that raised the format
// reverted, in the root's repository; without one, beside the archive
// this Zonewiki's zonewiki format --unserved leaves (FormatArchiveDirName),
// the way back from that format (deployment.md's Going back); without
// either (a newer Zonewiki's archive imported, which keeps a repository
// per space), that archive imported with the newer Zonewiki. A root or
// an archive that can't be looked at gets err alone.
func (st *Store) newerFormatAdvice(what string) error {
	err := newerFormatError(what, WikiFormat)
	root, gitErr := history.HasGitDir(st.Cfg.Data)
	if gitErr != nil {
		return err
	}
	if root {
		return fmt.Errorf("%w, or revert the commits that raised %s, newest first (git log -- %s)", err, FormatFileName, FormatFileName)
	}
	archive := filepath.Join(StateDirIn(st.Cfg.Data), filepath.FromSlash(FormatArchiveDirName))
	switch _, aErr := os.Lstat(archive); {
	case aErr == nil:
		return fmt.Errorf("the wiki's files are in %s, a format this release (%s) doesn't serve; it knows format %d and "+
			"would misread them. There is no repository at the root, so no commit to revert: zonewiki format switched this "+
			"folder and keeps the old wiki in %s. To go back, restore the snapshot taken before the format, or, without one, "+
			"undo the renames its about.json lists, by hand (Going back in docs/spec/deployment.md)", what, Version, WikiFormat, archive)
	case !errors.Is(aErr, fs.ErrNotExist):
		return err
	}
	return fmt.Errorf("%w. There is no repository at the root, so no commit to revert: a newer Zonewiki's archive "+
		"imported into this folder makes one like it; import that archive with the newer Zonewiki into an empty folder", err)
}

// newerFormatError: the words of a wiki a newer Zonewiki wrote, its files
// in what (a format, a layout), which this one, knowing format known,
// refuses (CheckWikiFormat, folderLayout, newerLayoutError).
func newerFormatError(what string, known int) error {
	return fmt.Errorf("the wiki's files are in %s, which a newer Zonewiki wrote; this one (%s) knows "+
		"format %d and would misread them. Start the newer Zonewiki", what, Version, known)
}

// newerStageName: where in .zone a newer Zonewiki stages its format (its
// FormatStageDirName), refused whatever its journal says: this one would
// take that journal for its own and resume a switch it doesn't know.
const newerStageName = "format-stage"

// newerLayoutSeen: newerLayoutError's words for a path it can't look for.
func newerLayoutSeen(path string, err error) error {
	return fmt.Errorf("%s can't be looked for (%v), to see whether a newer Zonewiki's layout is there: "+
		"Zonewiki doesn't use a folder it can't check", path, err)
}

// newerFormatName: where in .zone a newer Zonewiki keeps the wiki's
// format file (P10 of "One git repo per space"), once its spaces are
// repositories of their own and the root is none. This Zonewiki's
// format stages in a folder of that name (FormatStageDirName).
const newerFormatName = "format"

// newerLayoutError: why no door uses the wiki's folder because a newer
// Zonewiki's layout is there (asked first, OtherStoreError): its format
// file in .zone, anything there but a folder (a file, a symlink), a
// folder being this Zonewiki's format stage; its format's stage
// (newerStageName); or a repository in main/,
// as a repository per space keeps it, with neither a format file nor a
// repository at the root (a format file removed, or a newer archive
// imported), unless the journal of this Zonewiki's format is there (a
// switch cut off, which FormatCutOffIn and zonewiki format judge). A start there would make the root a repository over the
// spaces' own. What can't be looked for refuses too, never read as
// nothing there.
func (st *Store) newerLayoutError() error {
	if err := newerFormatFilesError(StateDirIn(st.Cfg.Data)); err != nil {
		return err
	}
	return st.spaceReposError()
}

// newerFormatFilesError: newerLayoutError's look at .zone (state): a
// newer Zonewiki's format file there as anything but a folder (a folder
// of that name is this Zonewiki's stage), or its format's stage.
func newerFormatFilesError(state string) error {
	format := filepath.Join(state, newerFormatName)
	switch fi, err := os.Lstat(format); {
	case err == nil && !fi.IsDir():
		return newerFormatError("a newer layout (.zone/"+newerFormatName+" is there)", WikiFormat)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return newerLayoutSeen(format, err)
	}
	stage := filepath.Join(state, newerStageName)
	switch _, err := os.Lstat(stage); {
	case err == nil:
		return newerFormatError("a newer layout (.zone/"+newerStageName+" is there, a newer Zonewiki's format)", WikiFormat)
	case !errors.Is(err, fs.ErrNotExist):
		return newerLayoutSeen(stage, err)
	}
	return nil
}

// spaceReposError: newerLayoutError's look for a repository per space:
// one in main/ with neither a format file nor a repository at the root,
// and no journal of this Zonewiki's format beside it.
func (st *Store) spaceReposError() error {
	data := st.Cfg.Data
	for _, p := range []string{st.FormatPath(), filepath.Join(StateDirIn(data), FormatJournalName)} {
		switch _, err := os.Lstat(p); {
		case err == nil:
			return nil // the root's format file says the layout; this Zonewiki's switch cut off, its tombstone lost (FormatCutOffIn words it)
		case !errors.Is(err, fs.ErrNotExist):
			return newerLayoutSeen(p, err)
		}
	}
	if root, err := history.HasGitDir(data); root || err != nil {
		return err // a repository at the root: not a repository per space
	}
	main := filepath.Join(data, "main")
	switch fi, err := os.Stat(main); {
	case errors.Is(err, fs.ErrNotExist), err == nil && !fi.IsDir():
		return nil // no folder main/, so no repository in it (a file of that name: a project's binary)
	case err != nil:
		return newerLayoutSeen(main, err)
	}
	if inMain, err := history.HasGitDir(main); !inMain || err != nil {
		return err
	}
	return fmt.Errorf("%w, or, if the wiki's %s was removed, put it back (it says %d)",
		newerFormatError("a newer layout (a repository in main/, but neither "+FormatFileName+" nor a repository at the root)", WikiFormat),
		FormatFileName, ReposFormat)
}

// DropFormatTemps: at start, before anything writes .zone-format, the
// temp files of its writes that a kill or a crash cut off (atomicfile)
// are taken away, each said in the log: never in place, they are no part
// of the wiki, and nothing commits them.
func (st *Store) DropFormatTemps() {
	for _, f := range atomicfile.DropTemps(st.FormatPath()) {
		oplog.Logf("took away %s, a write of %s a kill or a crash cut off", f, FormatFileName)
	}
}

// WriteWikiFormat writes format n into .zone-format and returns its path,
// for the commit of the step that took the wiki there.
func (st *Store) WriteWikiFormat(n int) (string, error) {
	path := st.FormatPath()
	return path, WriteFormatFile(path, n)
}

// WriteFormatFile: WriteWikiFormat into the file at path (an import
// writes the one of the wiki it is putting together: transfer.go).
func WriteFormatFile(path string, n int) error {
	return atomicfile.WriteDurable(path, strconv.Itoa(n)+"\n", 0)
}

// NoteFormat: the wiki's files say format n from now on (.zone-format),
// in a commit of its own by Zonewiki (the git store's alone): a file that can't be written is an
// error, a commit that fails isn't (the file decides; the next commit of
// it takes it). For the start of a new wiki not named yet (FirstFormat),
// the naming of a wiki (SpacesFormat at a start, WikiFormat at a reload)
// and the step to TabsFormat. ReposFormat and above: only written, as the
// file is no repository's (the top holds none: rootRepoError).
func (st *Store) NoteFormat(n int) error {
	path, err := st.WriteWikiFormat(n)
	if err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the file's folder, its owner, the disk) and start again", FormatFileName, err)
	}
	if openStore == nil && n < ReposFormat { // another store keeps no file on disk: nothing to commit
		_ = st.GitCommit("", commitwords.FormatNoted.Say(), path)
	}
	return nil
}
