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
	"zonewiki/internal/oplog"
)

// SpacesFormat: the format in which, with users, a user's and a group's
// pages are in spaces/ (WikiFormat): the move into spaces/ writes it.
const SpacesFormat = 2

// WikiFormat: the format of the wiki's files this Zonewiki reads and writes. A
// change to what Zonewiki keeps in git that an older Zonewiki would misread raises
// it, with a step at start that takes a wiki of the format before over and
// writes the new number in that step's own commit (WriteWikiFormat): so a
// revert of the commit takes back both, and a Zonewiki that knows only an
// older format refuses the wiki instead of misreading it (CheckWikiFormat).
// Format 1 is the first; 2 (SpacesFormat): with users, a user's and a
// group's pages are in spaces/, not in private/ and groups/ (upgrade_spaces.go).
const WikiFormat = SpacesFormat

// FirstFormat: the format a wiki without users is noted as when it is new
// (NoteWikiFormat): no step has anything to do in it, and an older Zonewiki
// reads it as this one does; the start that finds its first users takes it
// on from there (MoveToSpaces).
const FirstFormat = 1

// FormatFileName: the file at the wiki's root that says which format its
// files are in. It is in git, beside the files it speaks for: a revert, a
// pull or a checkout moves it along with them, which .zone/ (out of git)
// wouldn't; a backup or a copy of the folder has it either way.
const FormatFileName = ".zone-format"

// FormatPath: the wiki's format file (FormatFileName) in its folder.
func (st *Store) FormatPath() string { return filepath.Join(st.Cfg.Data, FormatFileName) }

// formatRE: what the file says, a number (and a newline).
var formatRE = regexp.MustCompile(`^[0-9]{1,9}$`)

// ReadWikiFormat: the format the wiki's files are in; 0 for a wiki without
// .zone-format (a new one), which a start notes as this Zonewiki's
// (NoteWikiFormat). An error for a file that says anything but a number.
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
// file it can't read, or a format a newer Zonewiki wrote, whose files this one
// would misread and write over.
func (st *Store) CheckWikiFormat() (int, error) {
	n, err := st.ReadWikiFormat()
	if err != nil {
		return 0, fmt.Errorf("%s can't be read (%v). It says which format the wiki's files are in: take it back "+
			"from the history (git checkout -- %s) or, if no newer Zonewiki ran on this wiki, remove it, and Zonewiki writes "+
			"it again", FormatFileName, err, FormatFileName)
	}
	if n > WikiFormat {
		return 0, fmt.Errorf("the wiki's files are in format %d (%s), which a newer Zonewiki wrote; this one (%s) knows "+
			"format %d and would misread them. Start the newer Zonewiki, or revert the commits that raised %s, newest "+
			"first (git log -- %s)", n, FormatFileName, Version, WikiFormat, FormatFileName, FormatFileName)
	}
	return n, nil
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
	return path, atomicfile.WriteDurable(path, strconv.Itoa(n)+"\n", 0)
}

// NoteWikiFormat: a wiki without .zone-format (from 0: a new one) says this
// Zonewiki's format from then on, in a commit of its own; one without users
// the first format (FirstFormat), as a wiki with users has its folders in
// spaces/ only once a start has moved them there (MoveToSpaces, which
// notes a new wiki with users itself).
func (st *Store) NoteWikiFormat(from int) {
	if from != 0 {
		return
	}
	n := WikiFormat
	if st.Settings().Users == nil {
		n = FirstFormat
	}
	path, err := st.WriteWikiFormat(n)
	if err != nil {
		oplog.Logf("%s couldn't be written (the next start tries again): %v", FormatFileName, err)
		return
	}
	_ = st.GitCommit("", commitwords.FormatNoted.Say(), path)
}
