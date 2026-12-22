// The spaces' files moving with a wiki (Moving a wiki in
// docs/spec/deployment.md): zonewiki export copies .zone/spaces/ and
// .zone/spaces.log as they are; zonewiki import takes each for what anyone
// may have made, reads what Zonewiki would have written itself out of it,
// and writes that anew. An import makes a whole wiki and never adds to
// one, so no space it writes is there before it: what it writes is what
// the archive's file says, never more. An entry that names no user and no
// group of the imported settings is left out, so an imported list takes
// in no one a later user or group of that name would be.

package spaces

import (
	"bufio"
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
)

// IsSpaceFile: name is that of a space's file in .zone/spaces/: a made
// space's or the main space's (not a lock, not a temporary file).
func IsSpaceFile(name string) bool { return place.SpaceName(name) || name == place.MainSpaceFile }

// SpaceFilesFolder, SpacesLogFile: the folder of .zone/ that holds the
// spaces' files, and the file of their changes, as an export names them.
const (
	SpaceFilesFolder = people.SpaceFilesDir
	SpacesLogFile    = people.SpacesLogName
)

// ImportedSpaceFile: what an import writes for the space name's file found
// in an archive (text), with the imported settings s: its title (one that
// is no space's title left out), whether it is archived, listed or ended,
// and its entries that name a user or a group of s, or everyone or admins;
// an entry that can't be read, or that names no one, is left out (left
// says which). A file that can't be read at all, or of a name no space's
// file has, is written not at all (why says so): its space is no one's,
// as with no file, until an admin says who is in it.
func ImportedSpaceFile(name, text string, s *people.Settings) (out string, left []string, why string) {
	if !IsSpaceFile(name) {
		return "", nil, "no space's name"
	}
	sp := people.ParseSpace(name, text)
	if sp.Broken != "" {
		return "", nil, sp.Broken
	}
	if sp.Erased { // its name stays taken here too, never a space to restore
		f := settingsfile.Empty()
		f.Set("", "ended", people.EndedErased)
		return f.Text(), nil, ""
	}
	named := entryNames(s)
	var keep []string
	for _, e := range sp.Entries {
		if e.Who == place.EveryoneEntry || e.Who == place.AdminsEntry || named[e.Who] {
			keep = append(keep, e.String())
		} else {
			left = append(left, e.String())
		}
	}
	left = append(left, sp.Unread...)
	f := settingsfile.Empty()
	if title := strings.TrimSpace(sp.Title); title != people.DefaultTitle(name) && !people.SpaceTitleBad(title) {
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
	if sp.EndedPrivate {
		f.Set("", "ended", people.EndedPrivate) // never restored here either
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
		var line people.SpaceLogLine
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
func ownLogLine(line people.SpaceLogLine) bool {
	if _, err := time.Parse(time.RFC3339, line.At); err != nil || !IsSpaceFile(line.Space) ||
		line.By != "" && !place.UserNameRE.MatchString(line.By) || line.Title != nil && people.SpaceTitleBad(*line.Title) {
		return false
	}
	for _, w := range append(slices.Clone(line.Added), line.Changed...) {
		if _, ok := people.ParseSpaceEntry(w); !ok {
			return false
		}
	}
	for _, w := range line.Removed {
		if e, ok := people.ParseSpaceEntry(w); !ok || e.Who != w {
			return false
		}
	}
	for _, w := range append(slices.Clone(line.CameIn), line.Left...) {
		if !place.UserNameRE.MatchString(w) {
			return false
		}
	}
	return true
}

// IsPrivateSpaceFile: folder/name is a user's private space's file in
// .zone/spaces/ as the reader takes it: folder ~ and a user's name as
// written, name one a private space may have (not index, not a temporary
// file of a write): home too, made before it was refused, so an export
// keeps it.
func IsPrivateSpaceFile(folder, name string) bool {
	return IsPrivateSpacesFolder(folder) && place.PrivateSpaceName(name)
}

// IsPrivateSpacesFolder: folder, in .zone/spaces/, is one of a user's
// private spaces' files by its name (privateSpacesUser).
func IsPrivateSpacesFolder(folder string) bool {
	_, ok := privateSpacesUser(folder)
	return ok
}

// privateSpacesUser: whose folder of private spaces' files folder is in
// .zone/spaces/ (~ and a user's name as written), as loadPrivate takes it.
func privateSpacesUser(folder string) (string, bool) {
	user, ok := strings.CutPrefix(folder, place.UserMark)
	return user, ok && place.UserNameRE.MatchString(user)
}

// ImportedPrivateSpaceFile: what an import writes for the private space
// file folder/name found in an archive (text), with the imported
// settings s: its title alone, the name where it has none or one no space
// may have, so the file never takes a key a made space's file has. A file
// of a user s doesn't have, of a name no private space has, or that can't
// be read is written not at all (why says so): the user's folder, which
// the history brings, stays a folder of Private. home, no new private
// space's name (MakeablePrivateSpaceName), comes as it was: a space that
// is there already, whose task lists are seen only while its file is.
func ImportedPrivateSpaceFile(folder, name, text string, s *people.Settings) (out, why string) {
	user, ok := privateSpacesUser(folder)
	switch {
	case !ok:
		return "", "no user's folder"
	case !place.PrivateSpaceName(name):
		return "", "no private space's name"
	case s.Users[user] == nil:
		return "", user + " is no user here"
	case strings.TrimSpace(text) == "":
		return "", people.MsgSpaceFileEmpty
	}
	f, err := settingsfile.Parse(name, text, people.SpaceKeys)
	if err != nil {
		return "", err.Error()
	}
	title := strings.TrimSpace(f.Top["title"].Value)
	if title == "" || people.SpaceTitleBad(title) {
		title = name
	}
	f = settingsfile.Empty()
	f.Set("", "title", title)
	return f.Text(), ""
}
