// The spaces' files moving with a wiki (Moving a wiki in
// docs/spec/deployment.md): zonewiki export copies .zone/spaces/ and
// .zone/spaces.log as they are; zonewiki import takes each for what anyone
// may have made, reads what Zonewiki would have written itself out of it,
// and writes that anew. An import makes a whole wiki and never adds to
// one, so no space it writes is there before it: what it writes is what
// the archive's file says, never more. An entry that names no user and no
// group of the imported settings is left out, so an imported list takes
// in no one a later user or group of that name would be.

package wiki

import (
	"bufio"
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/settingsfile"
)

// IsSpaceFile: name is that of a space's file in .zone/spaces/: a made
// space's or the main space's (not a lock, not a temporary file).
func IsSpaceFile(name string) bool { return spaceName(name) || name == mainSpaceFile }

// SpaceFilesFolder, SpacesLogFile: the folder of .zone/ that holds the
// spaces' files, and the file of their changes, as an export names them.
const (
	SpaceFilesFolder = spaceFilesDir
	SpacesLogFile    = spacesLogName
)

// ImportedSpaceFile: what an import writes for the space name's file found
// in an archive (text), with the imported settings s: its title (one that
// is no space's title left out), whether it is archived, listed or ended,
// and its entries that name a user or a group of s, or everyone or admins;
// an entry that can't be read, or that names no one, is left out (left
// says which). A file that can't be read at all, or of a name no space's
// file has, is written not at all (why says so): its space is no one's,
// as with no file, until an admin says who is in it.
func ImportedSpaceFile(name, text string, s *Settings) (out string, left []string, why string) {
	if !IsSpaceFile(name) {
		return "", nil, "no space's name"
	}
	sp := parseSpace(name, text)
	if sp.Broken != "" {
		return "", nil, sp.Broken
	}
	named := entryNames(s)
	var keep []string
	for _, e := range sp.Entries {
		if e.Who == everyoneEntry || e.Who == adminsEntry || named[e.Who] {
			keep = append(keep, e.String())
		} else {
			left = append(left, e.String())
		}
	}
	left = append(left, sp.Unread...)
	f := settingsfile.Empty()
	if title := strings.TrimSpace(sp.Title); title != defaultTitle(name) && !spaceTitleBad(title) {
		f.Set("", "title", title)
	}
	f.Set("", "members", strings.Join(keep, ", "))
	for _, k := range []struct {
		key string
		on  bool
	}{{"archived", sp.Archived}, {"listed", sp.Listed}, {"ended", sp.Ended}} {
		if k.on {
			f.Set("", k.key, "yes")
		}
	}
	return f.Text(), left, ""
}

// ImportedSpacesLog: the lines of a spaces.log from an archive that
// Zonewiki reads as its own (a JSON object of a change to a space's file,
// of a space's name), each written anew; any other line is left out, and
// counted: one that says what Zonewiki never writes too (ownLogLine), so
// no forged line says who changed what, nor carries what a reader of the
// log would be shown as it is.
func ImportedSpacesLog(raw []byte) (out string, left int) {
	var b strings.Builder
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var line spaceLogLine
		dec := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		dec.DisallowUnknownFields()
		if dec.Decode(&line) != nil || !ownLogLine(line) {
			left++
			continue
		}
		again, _ := json.Marshal(line)
		b.Write(again)
		b.WriteByte('\n')
	}
	if sc.Err() != nil {
		left++
	}
	return b.String(), left
}

// ownLogLine: line says only what Zonewiki writes into spaces.log: a
// space's file's name, a time (RFC 3339), by Zonewiki or the host ("") or
// a user's name, entries as a member list reads them (added, changed),
// what was taken out by the name an entry has (an entry Zonewiki couldn't
// read, which it logs as it was, is no such name, and its line is left
// out too), users' names who came in or left, a title a space may have.
func ownLogLine(line spaceLogLine) bool {
	if _, err := time.Parse(time.RFC3339, line.At); err != nil || !IsSpaceFile(line.Space) ||
		line.By != "" && !UserNameRE.MatchString(line.By) || line.Title != nil && spaceTitleBad(*line.Title) {
		return false
	}
	for _, w := range append(slices.Clone(line.Added), line.Changed...) {
		if _, ok := ParseSpaceEntry(w); !ok {
			return false
		}
	}
	for _, w := range line.Removed {
		if e, ok := ParseSpaceEntry(w); !ok || e.Who != w {
			return false
		}
	}
	for _, w := range append(slices.Clone(line.CameIn), line.Left...) {
		if !UserNameRE.MatchString(w) {
			return false
		}
	}
	return true
}
