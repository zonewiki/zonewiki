// The format of the wiki's files, in .zone/format (The data format in
// docs/spec/deployment.md); a wiki in format 3 or older has it in
// .zone-format at its root, where a wiki in format 4 keeps the guard
// that has an older Zonewiki refuse it (WriteFormatGuard).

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
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
)

// TabsFormat: the format in which every task view's tabs are its
// source's, as data: a view's tab names, WIP limits and the tab it opens
// on are in its tabs and its view, not in labels and limit. The format
// builds between Zonewiki 0.8 and this release leave a wiki in, the one
// zonewiki format takes on.
const TabsFormat = 3

// WikiFormat: the format of the wiki's files this Zonewiki reads and writes. A
// change to what Zonewiki keeps in git that an older Zonewiki would misread raises
// it: a Zonewiki that knows only an older format refuses the wiki instead
// of misreading it (CheckWikiFormat).
// Format 1 is the first; 2: with users, a user's and a
// group's pages are in spaces/, not in private/ and groups/ (Zonewiki 0.8
// moved them); 3 (TabsFormat): the views' tabs are data; 4 (ReposFormat):
// each space is a repository of its own. A start serves format 4 alone
// and refuses the others (FormatRefusalIn); zonewiki format takes a wiki
// in format 3 there.
const WikiFormat = ReposFormat

// ReposFormat: the format in which each space is its own repository at
// the wiki's root under its key (a store per space), as zonewiki format
// (go/format.go, design-6c) leaves a wiki and a new wiki's start writes
// it (StartFolder), with the word formatUnnamed until its naming.
const ReposFormat = 4

// FormatFileName: the file that says which format the wiki's files are
// in, as its path in the wiki's folder (words, never joined: FormatPathIn
// says where it is). In .zone, which is in no repository: from format 4
// the root is none.
const FormatFileName = ".zone/format"

// OldFormatFileName: the root file in which a wiki in format 3 or older
// says its format (in git, beside the files it speaks for), read where
// FormatFileName isn't there (ReadFormatIn), and written only as the
// guard of a wiki in ReposFormat (WriteFormatGuard). The format's switch
// keeps the old one in the archive with the rest of the old root.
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
// different formats (but a format file above WikiFormat, a newer
// Zonewiki's whatever the root file says), the format file saying less
// than 4 alone (formatFileAlone), or the root file saying format 4 or more alone: the
// guard (WriteFormatGuard) of a wiki that lost its format file, and what
// that said of its naming with it, or a format's switch cut off right
// after the guard, which ReadFormatProgress reads by its journal.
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
// so (UnnamedIn), or there is none in a
// folder that holds no wiki, as before a new wiki's first start. One that
// holds a wiki lost the file, which says nothing of its naming: refused
// as a start refuses it, by the commands' FormatRefusalIn before anyone
// asks, and here where the store openStore names holds it, which that
// doesn't read (storeNewWikiError). An error too where the format can't
// be read or isn't served (formatNotServed), never an answer.
func (st *Store) NotNamedYet() (bool, error) {
	said, err := readFormatIn(st.Cfg.Data, false)
	if err != nil {
		return false, fmt.Errorf("%s can't be read (%v), to see whether the wiki can be named", FormatFileName, err)
	}
	switch {
	case said.n == ReposFormat:
		return said.unnamed, nil
	case said.n != 0:
		return false, formatNotServed(said.n)
	case openStore != nil:
		if err := st.storeNewWikiError(); err != nil {
			return false, err
		}
	}
	return true, nil
}

// readFormatIn: ReadFormatIn and UnnamedIn in one read; switching where a
// format's journal is beside it, whose switch writes the guard first and
// then the format file: the format file decides where it is there, else
// the guard alone says that the switch began.
func readFormatIn(dir string, switching bool) (formatSaid, error) {
	if err := formatLeftByEarlier(dir); err != nil {
		return formatSaid{}, err
	}
	now, there, err := readFormatFile(FormatPathIn(dir))
	if err != nil {
		return formatSaid{}, fmt.Errorf("%s can't be read: %w. %s", FormatFileName, err, formatFileBack)
	}
	if now.n > WikiFormat {
		return now, nil // a newer Zonewiki's, whatever the root file is there: every caller refuses the number (newerFormat)
	}
	old, oldThere, err := readRootFormat(dir)
	switch {
	case err != nil:
		return formatSaid{}, rootFormatError(dir, now, switching, err)
	case there && oldThere && old.n != now.n && !switching:
		return formatSaid{}, formatsDiffer(dir, now.n, old.n)
	case there && !oldThere:
		return formatFileAlone(now)
	case there:
		return now, nil
	case oldThere && old.n >= ReposFormat && !switching:
		return formatSaid{}, rootFormatAlone(old.n)
	}
	return old, nil
}

// formatFileBack: the way out where a format file can't be read.
const formatFileBack = "It says which format the wiki's files are in: take it back from a backup or, " +
	"if no newer Zonewiki ran on this wiki, write the format into it again"

// formatFileAlone: what the format file says, now, of a wiki without the
// root file: now itself in ReposFormat, whose guard was lost (a start puts
// it back). Refused below it: a wiki in such a format says it in the root
// file, so this one was changed by hand, perhaps one in ReposFormat. Never
// sent to Zonewiki 0.8, which would take a wiki without the guard for its
// own and show every space's pages.
func formatFileAlone(now formatSaid) (formatSaid, error) {
	if now.n >= ReposFormat {
		return now, nil
	}
	return formatSaid{}, fmt.Errorf("%s says format %d, which no Zonewiki writes there: a wiki in format %d or older says it in %s at its root, which isn't there. "+
		"Restore both files from a backup, then start again", FormatFileName, now.n, TabsFormat, OldFormatFileName)
}

// newerRootFormat: newerFormatError's words for a root file (the guard of
// a newer Zonewiki's wiki) saying n, above WikiFormat.
func newerRootFormat(n int) error {
	return newerFormatError(fmt.Sprintf("format %d (%s)", n, OldFormatFileName), WikiFormat)
}

// rootFormatAlone: why a wiki isn't read whose root file says n,
// ReposFormat or more, alone, with no format's journal there: it is the
// guard, whose format file was lost, or a newer Zonewiki's.
func rootFormatAlone(n int) error {
	if n > WikiFormat {
		return newerRootFormat(n)
	}
	return fmt.Errorf("%s says format %d, but %s, which such a wiki has too, isn't there: it was lost. "+
		"Restore %s from a backup, or write %d into %s, then start again",
		OldFormatFileName, n, FormatFileName, people.StateDirName, n, FormatFileName)
}

// formatsDiffer: why the wiki in the folder dir isn't read where its
// format file says now and its root file old, another number, with no
// format's journal there: which file to put right. A newer Zonewiki's
// guard is said as that. Never told to remove one: without the guard an
// older Zonewiki would serve the wiki.
func formatsDiffer(dir string, now, old int) error {
	right := fmt.Sprintf("no Zonewiki writes %d into %s, a wiki in that format says it in %s: check that the wiki is in format %d, then move %s out of the wiki's folder",
		now, FormatFileName, OldFormatFileName, old, FormatFileName)
	switch {
	case old > WikiFormat:
		return newerRootFormat(old)
	case now == ReposFormat:
		right = fmt.Sprintf("%s says it for a wiki in format %d, and %s keeps an older Zonewiki off it: put a plain file saying %d in the place of %s, then start again",
			FormatFileName, now, OldFormatFileName, now, oldFormatPathIn(dir))
	case old == ReposFormat:
		right = fmt.Sprintf("%s says %d beside a wiki in that format alone: restore %s from a backup, or write %d into %s, then start again",
			OldFormatFileName, old, people.StateDirName, old, FormatFileName)
	}
	return fmt.Errorf("%s and %s are both there and both say a format (%d and %d). %s", FormatFileName, OldFormatFileName, now, old, right)
}

// rootFormatError: err, why the root file of the wiki in the folder dir
// isn't read (readRootFormat), with the way out: to take it back
// (formatFileBack), or where the format file says
// ReposFormat (now), the root one is only the guard, to be put right
// before the next start, or before the format's next run where its journal
// is there (switching). Never told to be removed alone: until a start got
// far enough to write it again, an older Zonewiki would serve the wiki.
func rootFormatError(dir string, now formatSaid, switching bool, err error) error {
	if now.n != ReposFormat {
		return fmt.Errorf("%w. %s", err, formatFileBack)
	}
	again := "start again"
	if switching {
		again = "run zonewiki format again"
	}
	return fmt.Errorf("%w. It is what keeps an older Zonewiki off the wiki, whose format %s says (%d): put a plain file saying %d in the place of %s, then %s",
		err, FormatFileName, now.n, now.n, oldFormatPathIn(dir), again)
}

// readRootFormat: what the root OldFormatFileName of the wiki in the
// folder dir says and whether it is there, the one judge of it, as an old
// wiki's format file and as the guard (WriteFormatGuard): an error where
// it is no plain file (rootFormatThere), can't be read, or says anything
// but a number.
func readRootFormat(dir string) (formatSaid, bool, error) {
	there, err := rootFormatThere(dir)
	if err != nil || !there {
		return formatSaid{}, there, err
	}
	said, there, err := readFormatFile(oldFormatPathIn(dir))
	switch {
	case err != nil:
		return formatSaid{}, there, fmt.Errorf("%s: %w", OldFormatFileName, err)
	case said.unnamed:
		return formatSaid{}, there, fmt.Errorf("%s says %q, which only %s says", OldFormatFileName, formatUnnamed, FormatFileName)
	}
	return said, there, nil
}

// rootFormatThere: whether the root OldFormatFileName of the wiki in the
// folder dir is there, a plain file. An error for anything else there: a
// link says what its target does only as long as that is there, and an
// older Zonewiki takes one leading nowhere for no file; and where it
// can't be looked at.
func rootFormatThere(dir string) (bool, error) {
	fi, err := os.Lstat(oldFormatPathIn(dir))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case !fi.Mode().IsRegular():
		return true, fmt.Errorf("%s is no plain file but a link, a folder or the like, where a file saying the format belongs", OldFormatFileName)
	}
	return true, nil
}

// earlierFormatJournal: the journal of the format of a build from before
// this release in .zone, whose guard lets a folder holding it through to
// resume that format; this release's is FormatJournalName, which that
// build never takes for its own.
const earlierFormatJournal = "format.json"

// formatLeftByEarlier: why the wiki in dir isn't read: a format that a
// build from before this release began and didn't finish left its stage (a
// folder where the format file is now) or its journal
// (earlierFormatJournal) in .zone. Only that build can finish or abort it; read on, this release would take a half-made layout for
// the wiki. An error too where either can't be looked for.
func formatLeftByEarlier(dir string) error {
	for _, c := range []struct {
		path string
		dir  bool
	}{{FormatPathIn(dir), true}, {filepath.Join(StateDirIn(dir), earlierFormatJournal), false}} {
		fi, err := os.Lstat(c.path)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return fmt.Errorf("%s can't be looked for, to see whether an earlier build left a format unfinished (%v)", c.path, err)
		case c.dir && !fi.IsDir():
			continue
		}
		return fmt.Errorf("%s is there: a format that a build from before this release began and didn't finish left it; finish or abort it with that build "+
			"(zonewiki format, or zonewiki format --abort), or restore the snapshot taken before it", c.path)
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
		return 0, fmt.Errorf("the wiki's format can't be read (%w)", err)
	}
	if n > WikiFormat {
		return 0, newerFormatError(fmt.Sprintf("format %d (%s)", n, FormatFileName), WikiFormat)
	}
	return n, nil
}

// newerFormatError: the words of a wiki a newer Zonewiki wrote, its files
// in what (a format, a layout), which this one, knowing format known,
// refuses (CheckWikiFormat, folderRefusal, newerFormat).
func newerFormatError(what string, known int) error {
	return fmt.Errorf("the wiki's files are in %s, which a newer Zonewiki wrote; this one (%s) knows "+
		"format %d and would misread them. Start the newer Zonewiki", what, Version, known)
}

// DropFormatTemps: at start, before anything writes the format file or
// the guard (WriteFormatGuard), the temp files of their writes that a
// kill or a crash cut off (atomicfile) are taken away, each said in the
// log: never in place, they are no part of the wiki. zonewiki format too,
// before it looks at the files: the guard's is at the root of a wiki
// still in the old format, whose history would take it.
func (st *Store) DropFormatTemps() {
	for path, name := range map[string]string{st.FormatPath(): FormatFileName, oldFormatPathIn(st.Cfg.Data): OldFormatFileName} {
		for _, f := range atomicfile.DropTemps(path) {
			oplog.Logf("took away %s, a write of %s a kill or a crash cut off", f, name)
		}
	}
}

// WriteWikiFormat writes format n into the format file and returns its
// path, for the commit of the step that took the wiki there.
func (st *Store) WriteWikiFormat(n int) (string, error) {
	return st.FormatPath(), WriteFormatIn(st.Cfg.Data, n)
}

// WriteFormatIn: WriteWikiFormat into the format file of the wiki in the
// folder dir (an import writes the one of the wiki it is putting
// together, the format's switch its tombstone), and from ReposFormat on
// the guard after it (WriteFormatGuard).
func WriteFormatIn(dir string, n int) error {
	if err := writeFormatText(dir, strconv.Itoa(n)); err != nil || n < ReposFormat {
		return err
	}
	return WriteFormatGuard(dir, n)
}

// WriteFormatGuard: the root OldFormatFileName of the wiki in the folder
// dir, in format n (ReposFormat or above), says n: Zonewiki 0.8 and older
// read that file alone, take a wiki without it for one from before it,
// and would show every space's pages to every user; with it they refuse a
// newer Zonewiki's wiki. Written after the format file by what makes a
// wiki (WriteFormatIn, WriteUnnamedIn), before it by the format's switch,
// and by a start that finds it lost (keepFormatGuard); durable, and left
// alone where it says n already. An error, nothing written, where no
// plain file is there (rootFormatThere): a write would go through a link.
func WriteFormatGuard(dir string, n int) error {
	if _, err := rootFormatThere(dir); err != nil {
		return err
	}
	if said, there, err := readRootFormat(dir); err == nil && there && said.n == n {
		return nil
	}
	if err := atomicfile.WriteDurable(oldFormatPathIn(dir), strconv.Itoa(n)+"\n", 0); err != nil {
		return fmt.Errorf("%s, which keeps an older Zonewiki off the wiki: %w", OldFormatFileName, err)
	}
	return nil
}

// keepFormatGuard: at the start of a wiki in ReposFormat, its guard
// (WriteFormatGuard) put back where it is lost, said in the log. One that
// is there but is none (readRootFormat) or can't be written stops the
// start: an older Zonewiki started there later would show what only some
// may read.
func (st *Store) keepFormatGuard() error {
	path := oldFormatPathIn(st.Cfg.Data)
	if _, there, err := readRootFormat(st.Cfg.Data); err != nil || there {
		return err // there it says ReposFormat: readFormatIn refused any other
	}
	if err := WriteFormatGuard(st.Cfg.Data, ReposFormat); err != nil {
		return fmt.Errorf("a file can't be written (%v): mend that (the folder, its owner, the disk) and start again", err)
	}
	oplog.Logf("wrote %s again, which was lost: it keeps an older Zonewiki off the wiki", path)
	return nil
}

// oldFormatPathIn: the root OldFormatFileName of the wiki in the folder dir.
func oldFormatPathIn(dir string) string { return filepath.Join(dir, OldFormatFileName) }

// WriteUnnamedIn: the format file of the wiki in the folder dir says
// ReposFormat and that the wiki is not named yet (UnnamedIn), and after it
// the guard, which says the number alone (WriteFormatGuard). Only what
// makes a wiki writes it, before main/ (startNotNamed, initMakeMain; on
// a store that keeps a wiki whole after its database, storeNewWiki), and
// an import, of a wiki whose archive says it: no
// start or command that finds one there, as a missing file or list never
// says that a wiki had no users. The naming's NoteFormat ends it.
func WriteUnnamedIn(dir string) error {
	if err := writeFormatText(dir, strconv.Itoa(ReposFormat)+" "+formatUnnamed); err != nil {
		return err
	}
	return WriteFormatGuard(dir, ReposFormat)
}

// writeFormatText: text written into the format file of the wiki in the
// folder dir (FormatPathIn), .zone made where it isn't there, durable.
func writeFormatText(dir, text string) error {
	if err := os.MkdirAll(StateDirIn(dir), 0o777); err != nil {
		return err
	}
	return atomicfile.WriteDurable(FormatPathIn(dir), text+"\n", 0)
}

// NoteFormat: the wiki's format file says WikiFormat alone from now on,
// the last step of a wiki's naming, with which the word formatUnnamed
// goes. Only written, never committed, as the file is in no repository
// (the top holds none: RootRepoError).
func (st *Store) NoteFormat() error {
	if _, err := st.WriteWikiFormat(WikiFormat); err != nil {
		return fmt.Errorf("%s can't be written (%v): mend that (the file's folder, its owner, the disk) and start again", FormatFileName, err)
	}
	return nil
}
