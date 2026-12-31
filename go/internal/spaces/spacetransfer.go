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
// Open to the doors for a transfer: a pure function of a name.
//
//zone:door
func IsSpaceFile(name string) bool { return place.SpaceName(name) || name == place.MainSpaceFile }

// SpaceFilesFolder, SpacesLogFile: the folder of .zone/ that holds the
// spaces' files, and the file of their changes, as an export names them.
const (
	// SpaceFilesFolder: the folder in .zone/ that holds the spaces' files. Open
	// to the doors for a transfer, as a constant.
	//
	//zone:door
	SpaceFilesFolder = people.SpaceFilesDir
	// SpacesLogFile: the name in .zone/ of the log of the spaces' changes. Open
	// to the doors for a transfer, as a constant.
	//
	//zone:door
	SpacesLogFile = people.SpacesLogName
)

// ImportedFile: what an import takes of a space's file in an archive:
// Text, the file it writes; Left, the entries of a member list it left
// out; Why the file can't be read or taken, and is written not at all
// (Text ""); both "" where the file says nothing to write (a personal
// space's without a title). Untold: such a file may say that the space is closed or
// deleted for good (people.Space.MayBeErased; a private space's:
// people.EndedSaid), or keep the names of lists that no one may read: an
// import refuses it, since passed over it would leave the space open, or
// its name free, or show those names. Closed, Erased: the
// file written says so. NoOnes: its list takes in no one.
// Open to the doors for a transfer, whose helper is handed it: text and
// flags, no list.
//
//zone:door
type ImportedFile struct {
	Text                   string
	Left                   []string
	Why                    string
	Untold, Closed, Erased bool
	NoOnes                 bool
}

// MayBeTombstone: the text of the space name's file says that the space was
// deleted for good, or can't be read and may: an archive without the file
// would leave the space's name free.
// Open to the doors for a transfer: a pure function of the file's text.
//
//zone:door
func MayBeTombstone(name, text string) bool {
	sp := people.ParseSpace(name, text)
	return sp.Erased || sp.MayBeErased
}

// ImportedSpaceFile: what an import writes for the space name's file found
// in an archive (text), with the imported settings s: its title (one that
// is no space's title left out), whether it is archived, listed or ended
// (of one deleted for good that alone, so its name stays taken), and its
// entries that name a user or a group of s, or everyone or admins; an entry
// that can't be read, or that names no one, is left out (Left). A file that
// can't be read at all, or of a name no space's file has, is written not at
// all (Why): its space is no one's, as with no file, until an admin says who
// is in it.
// Open to the doors for a transfer: a pure function of the file's text.
//
//zone:door
func ImportedSpaceFile(name, text string, s *people.Settings) ImportedFile {
	if !IsSpaceFile(name) {
		return ImportedFile{Why: "no space's name"}
	}
	sp := people.ParseSpace(name, text)
	if sp.Broken != "" {
		return ImportedFile{Why: sp.Broken, Untold: sp.MayBeErased}
	}
	f := settingsfile.Empty()
	if sp.Erased { // its name stays taken here too, never a space to restore
		f.Set("", "ended", people.EndedErased)
		return ImportedFile{Text: f.Text(), Erased: true}
	}
	var left []string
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
	return ImportedFile{Text: f.Text(), Left: left, Closed: sp.Ended, NoOnes: len(keep) == 0}
}

// ImportedSpacesLog: the lines of a spaces.log from an archive that
// Zonewiki reads as its own (a JSON object of a change to a space's file,
// of a space's name), each written anew; any other line is left out, and
// counted: one that says what Zonewiki never writes too (ownLogLine), so
// no forged line says who changed what, nor carries what a reader of the
// log would be shown as it is.
// Open to the doors for a transfer: a pure function of the log's text.
//
//zone:door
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
// out too), users' names who came in or left, a title a space may have, a
// share link made or revoked.
func ownLogLine(line people.SpaceLogLine) bool {
	if _, err := time.Parse(time.RFC3339, line.At); err != nil || !IsSpaceFile(line.Space) ||
		!slices.Contains([]string{"", people.ShareMade, people.ShareRevoked}, line.Share) ||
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
// Open to the doors for a transfer: a pure function of a name.
//
//zone:door
func IsPrivateSpaceFile(folder, name string) bool {
	return IsPrivateSpacesFolder(folder) && place.PrivateSpaceName(name)
}

// IsPrivateSpacesFolder: folder, in .zone/spaces/, is one of a user's
// private spaces' files by its name (privateSpacesUser).
// Open to the doors for a transfer: a pure function of a name.
//
//zone:door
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

// SpaceFileOf: the spaces' file, by its path in .zone/spaces/, that says
// what the store key's space is ("main", "dev", "~alice/journal"), without
// which it would be no one's; "" for a user's personal space, which needs
// none (its file says a title alone), and for no store's key.
// Open to the doors for a transfer: a path, nothing read.
//
//zone:door
func SpaceFileOf(key string) string {
	owner, ok := place.FolderOwner(key)
	user, _ := owner.User()
	name, private := owner.Space()
	made, isMade := owner.Group()
	switch {
	case !ok:
		return ""
	case private:
		return PrivateSpaceFile(user, name)
	case isMade:
		return made
	case owner.Shared():
		return place.MainSpaceFile
	}
	return ""
}

// ImportedPrivateSpaceFile: what an import writes for the private space
// file folder/name found in an archive (text), with the imported
// settings s: its title, the name where it has none or one no space
// may have, and ended = yes where it is closed, so it stays closed; no
// other key a made space's file has. A file of a user s doesn't have, of
// a name no private space has, or that can't be read is written not at
// all (Why). Of the personal space's file, home, the title alone comes
// (importedHomeFile).
// Open to the doors for a transfer: a pure function of the file's text.
//
//zone:door
func ImportedPrivateSpaceFile(folder, name, text string, s *people.Settings) ImportedFile {
	user, ok := privateSpacesUser(folder)
	switch {
	case !ok:
		return ImportedFile{Why: "no user's folder"}
	case !place.PrivateSpaceName(name):
		return ImportedFile{Why: "no private space's name"}
	case s.Users[user] == nil:
		return ImportedFile{Why: user + " is no user here"}
	}
	sp := people.ParsePrivateSpace(user, name, text)
	if name == place.HomeSpaceName {
		return importedHomeFile(user, sp)
	}
	if sp.Broken != "" {
		return ImportedFile{Why: sp.Broken, Untold: people.EndedSaid(text)}
	}
	f := settingsfile.Empty()
	f.Set("", "title", sp.Title)
	if sp.Ended {
		f.Set("", "ended", "yes")
	}
	return ImportedFile{Text: f.Text(), Closed: sp.Ended}
}

// importedHomeFile: ImportedPrivateSpaceFile of user's personal space's
// file, read as sp. One that gives no title but the one that space has
// without a file is none: nothing is written, and nothing is lost (neither
// Text nor Why). One that can't be read is left out, never Untold: the
// space is never closed, so it can say nothing that an import must know.
func importedHomeFile(user string, sp people.Space) ImportedFile {
	switch {
	case sp.Broken != "":
		return ImportedFile{Why: sp.Broken + " can't be read"}
	case sp.Title == people.ParsePrivateSpace(user, sp.Name, "").Title:
		return ImportedFile{}
	}
	f := settingsfile.Empty()
	f.Set("", "title", sp.Title)
	return ImportedFile{Text: f.Text()}
}
