// The format of the wiki's files, in .zone/format (The data format in
// docs/spec/deployment.md); a wiki in format 3 or older has it in
// .zone-format at its root.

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
// it (StartFolder), with the word formatUnnamed until its naming.
const ReposFormat = 4

// FirstFormat: the format a wiki not named yet is noted as when it is new
// (NoteFormat): no step has anything to do in it, and an older Zonewiki
// reads it as this one does; the naming of its first users takes it on
// from there (SpacesFormat, or WikiFormat at a reload).
const FirstFormat = 1

// FormatFileName: the file that says which format the wiki's files are
// in, as its path in the wiki's folder (words, never joined: FormatPathIn
// says where it is). In .zone, which is in no repository: from format 4
// the root is none, and a Zonewiki that knows no format 4 finds no
// format file at the root, which it would read as an older wiki's
// (Zonewiki 0.9 refuses .zone/format for that reason).
const FormatFileName = ".zone/format"

// OldFormatFileName: the root file in which a wiki in format 3 or older
// says its format (in git, beside the files it speaks for), read where
// FormatFileName isn't there (ReadFormatIn); never written. The format's
// switch moves it into the archive with the rest of the old root.
const OldFormatFileName = ".zone-format"

// FormatPath: the wiki's format file (FormatFileName) in its folder.
func (st *Store) FormatPath() string { return FormatPathIn(st.Cfg.Data) }

// FormatPathIn: the format file (FormatFileName) of the wiki in the
// folder dir, the one place that says where it is.
func FormatPathIn(dir string) string { return filepath.Join(StateDirIn(dir), "format") }

// formatUnnamed: the word after the number in FormatFileName of a wiki in
// ReposFormat not named yet (WriteUnnamedIn): "4 unnamed".
const formatUnnamed = "unnamed"

// formatRE: what the file says, a number (and a newline), with the word
// formatUnnamed after it or not.
var formatRE = regexp.MustCompile(`^([0-9]{1,9})( ` + formatUnnamed + `)?$`)

// formatSaid: what a format file says, read at once: the format (0: no
// file), and whether the wiki is not named yet, only ever by the word
// being there: one lost with its file, or cut off, never says it.
type formatSaid struct {
	n       int
	unnamed bool
}

// ReadWikiFormat: the format the wiki's files are in (ReadFormatIn); 0
// for a wiki without a format file (a new one).
func (st *Store) ReadWikiFormat() (int, error) { return ReadFormatIn(st.Cfg.Data) }

// ReadFormatIn: the format of the wiki in the folder dir: its format
// file's (FormatPathIn), else an older wiki's root OldFormatFileName,
// else 0. An error for a file that says anything but a number or can't
// be read (the word formatUnnamed after it is UnnamedIn's), and where the two can't be told apart: both there saying
// different formats (the format's switch between its tombstone and its
// renames, which ReadFormatProgress reads by its journal), or the root
// file saying format 4 or more, which only a Zonewiki built before the
// file moved wrote: moved by hand, not by the start, so nothing decides
// for the owner which of two files is the wiki's.
func ReadFormatIn(dir string) (int, error) {
	said, err := readFormatIn(dir, false)
	return said.n, err
}

// FormatSaidIn: ReadFormatIn and UnnamedIn of one read, for who needs both
// of one state of the file.
func FormatSaidIn(dir string) (format int, unnamed bool, err error) {
	said, err := readFormatIn(dir, false)
	return said.n, said.unnamed, err
}

// UnnamedIn: whether the wiki in the folder dir is not named yet: its
// format file says so (formatUnnamed), from the start that made the wiki
// until its naming's last step (NoteFormat). False for a wiki without
// the file; an error where the format can't be read (ReadFormatIn),
// never an answer.
func UnnamedIn(dir string) (bool, error) {
	said, err := readFormatIn(dir, false)
	return said.unnamed, err
}

// NotNamedYet: whether the wiki has yet to be named: its format file says
// so (UnnamedIn, or a format before SpacesFormat), or there is none in a
// folder that holds no wiki, as before a new wiki's first start. One that
// holds a wiki lost the file, which says nothing of its naming: refused
// as a start refuses it, by the commands' FormatRefusalIn before anyone
// asks, and here where the store openStore names holds it, which that
// doesn't read (storeNewWikiError). An error too where the format can't
// be read, never an answer.
func (st *Store) NotNamedYet() (bool, error) {
	said, err := readFormatIn(st.Cfg.Data, false)
	if err != nil {
		return false, fmt.Errorf("%s can't be read (%v), to see whether the wiki can be named", FormatFileName, err)
	}
	if said.n == 0 && openStore != nil {
		if err := st.storeNewWikiError(); err != nil {
			return false, err
		}
	}
	return said.unnamed || said.n < SpacesFormat, nil
}

// readFormatIn: ReadFormatIn and UnnamedIn in one read; switching where a format's journal is
// beside it, whose switch writes the tombstone before it moves the old
// root file away: the tombstone decides.
func readFormatIn(dir string, switching bool) (formatSaid, error) {
	if err := formatLeftBy09(dir); err != nil {
		return formatSaid{}, err
	}
	now, there, err := readFormatFile(FormatPathIn(dir))
	if err != nil {
		return formatSaid{}, err
	}
	old, oldThere, err := readFormatFile(filepath.Join(dir, OldFormatFileName))
	switch {
	case err != nil:
		return formatSaid{}, fmt.Errorf("%s: %v", OldFormatFileName, err)
	case old.unnamed:
		return formatSaid{}, fmt.Errorf("%s says %q, which only %s says", OldFormatFileName, formatUnnamed, FormatFileName)
	case there && oldThere && old.n != now.n && !switching:
		return formatSaid{}, fmt.Errorf("%s and %s are both there and both say a format (%d and %d), so which one the wiki is in "+
			"can't be told: remove the one that is wrong", FormatFileName, OldFormatFileName, now.n, old.n)
	case there:
		return now, nil
	case oldThere && old.n >= ReposFormat:
		return formatSaid{}, fmt.Errorf("%s says format %d, which a Zonewiki built before the format file moved to %s wrote: "+
			"move it there (mv %s %s) and start again", OldFormatFileName, old.n, FormatFileName, OldFormatFileName, FormatFileName)
	}
	return old, nil
}

// formatJournal09: the journal of Zonewiki 0.9's format in .zone, whose
// guard lets a folder holding it through to resume that format; this
// release's is FormatJournalName, which 0.9 never takes for its own.
const formatJournal09 = "format.json"

// formatLeftBy09: why the wiki in dir isn't read: a format Zonewiki 0.9
// began and didn't finish left its stage (a folder where the format file
// is now) or its journal (formatJournal09) in .zone. Only 0.9 can finish
// or abort it; read on, this release would take a half-made layout for
// the wiki. An error too where either can't be looked for.
func formatLeftBy09(dir string) error {
	for _, c := range []struct {
		path string
		dir  bool
	}{{FormatPathIn(dir), true}, {filepath.Join(StateDirIn(dir), formatJournal09), false}} {
		fi, err := os.Lstat(c.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return fmt.Errorf("%s can't be looked for, to see whether Zonewiki 0.9 left a format unfinished (%v)", c.path, err)
		case c.dir && !fi.IsDir():
			continue
		}
		return fmt.Errorf("%s is there: a format Zonewiki 0.9 began and didn't finish left it; finish or abort that format "+
			"with Zonewiki 0.9 (zonewiki format, or zonewiki format --abort) first", c.path)
	}
	return nil
}

// readFormatFile: what the format file at path says, whether it is
// there, and an error where it can't be read or says anything but a
// number, or in ReposFormat the number and formatUnnamed (above it a
// newer Zonewiki's, whose number alone is taken: it is refused by that).
func readFormatFile(path string) (formatSaid, bool, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return formatSaid{}, false, nil
	}
	if err != nil {
		return formatSaid{}, false, err
	}
	s := strings.TrimSpace(string(b))
	m := formatRE.FindStringSubmatch(s)
	if m == nil {
		return formatSaid{}, true, fmt.Errorf("it says %q, not a number", s)
	}
	n, err := strconv.Atoi(m[1])
	if err == nil && m[2] != "" && n < ReposFormat {
		return formatSaid{}, true, fmt.Errorf("it says %q, and only format %d is ever %s", s, ReposFormat, formatUnnamed)
	}
	return formatSaid{n: n, unnamed: m[2] != "" && n == ReposFormat}, true, err
}

// CheckWikiFormat: the wiki's format, or why Zonewiki won't start on it: a
// file it can't read, or a format a newer Zonewiki wrote, whose files this
// one would misread and write over. A format cut off in its switch the
// start refused before (FormatCutOffIn, in the wiki's folderError).
func (st *Store) CheckWikiFormat() (int, error) {
	n, err := st.ReadWikiFormat()
	if err != nil {
		return 0, fmt.Errorf("%s can't be read (%v). It says which format the wiki's files are in: take it back "+
			"from a backup or, if no newer Zonewiki ran on this wiki, write the format into it again", FormatFileName, err)
	}
	if n > WikiFormat {
		return 0, newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), WikiFormat)
	}
	return n, nil
}

// newerFormatError: the words of a wiki a newer Zonewiki wrote, its files
// in what (a format, a layout), which this one, knowing format known,
// refuses (CheckWikiFormat, folderLayout, newerFormat).
func newerFormatError(what string, known int) error {
	return fmt.Errorf("the wiki's files are in %s, which a newer Zonewiki wrote; this one (%s) knows "+
		"format %d and would misread them. Start the newer Zonewiki", what, Version, known)
}

// DropFormatTemps: at start, before anything writes the format file, the
// temp files of its writes that a kill or a crash cut off (atomicfile)
// are taken away, each said in the log: never in place, they are no part
// of the wiki, and nothing commits them.
func (st *Store) DropFormatTemps() {
	for _, f := range atomicfile.DropTemps(st.FormatPath()) {
		oplog.Logf("took away %s, a write of %s a kill or a crash cut off", f, FormatFileName)
	}
}

// WriteWikiFormat writes format n into the format file and returns its
// path, for the commit of the step that took the wiki there.
func (st *Store) WriteWikiFormat(n int) (string, error) {
	return st.FormatPath(), WriteFormatIn(st.Cfg.Data, n)
}

// WriteFormatIn: WriteWikiFormat into the format file of the wiki in the
// folder dir (an import writes the one of the wiki it is putting
// together, the format's switch its tombstone).
func WriteFormatIn(dir string, n int) error { return writeFormatText(dir, strconv.Itoa(n)) }

// WriteUnnamedIn: the format file of the wiki in the folder dir says
// ReposFormat and that the wiki is not named yet (UnnamedIn). Only what
// makes a wiki writes it, before main/ (startNotNamed, initMakeMain; on
// a store that keeps a wiki whole after its database, storeNewWiki), and
// an import, of a wiki whose archive says it: no
// start or command that finds one there, as a missing file or list never
// says that a wiki had no users. The naming's NoteFormat ends it.
func WriteUnnamedIn(dir string) error {
	return writeFormatText(dir, strconv.Itoa(ReposFormat)+" "+formatUnnamed)
}

// writeFormatText: text written into the format file of the wiki in the
// folder dir (FormatPathIn), .zone made where it isn't there, durable.
func writeFormatText(dir, text string) error {
	if err := os.MkdirAll(StateDirIn(dir), 0o777); err != nil {
		return err
	}
	return atomicfile.WriteDurable(FormatPathIn(dir), text+"\n", 0)
}

// NoteFormat: the wiki's files say format n from now on (the format file),
// in a commit of its own by Zonewiki (the git store's alone): a file that can't be written is an
// error, a commit that fails isn't (the file decides; the next commit of
// it takes it). For the start of a new wiki not named yet (FirstFormat),
// the naming of a wiki (SpacesFormat at a start, WikiFormat at a reload
// or of a wiki in ReposFormat, whose word formatUnnamed goes with it)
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
