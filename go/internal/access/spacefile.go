// A space's file as the wiki writes it (docs/spec/users.md, A space's
// member list): a change of its members or title under the file's lock,
// the main space's and the groups' files made, and a change taken up
// (TakeSpaces). What a file says, and the space book it
// is read into, are package people's (internal/people/spacefile.go).

package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// PrivateSpaces: the private spaces of user besides the personal one, each
// its name and title, A–Z by title (then name): those whose file is there
// and read, for user alone, while they have their Private (givenPrivate:
// none to a connection not given it, a visitor, Zonewiki itself).
// Open to the doors: only the asker's own private spaces.
//
//zone:door
func (ac *Access) PrivateSpaces(user Asker) []people.Space {
	if !ac.givenPrivate(user) {
		return nil
	}
	b := ac.Settings().Spaces()
	var out []people.Space
	for _, name := range b.PrivateNames(user.Name) {
		out = append(out, people.Space{Name: name, Title: b.PrivateKept(user.Name, name).Title})
	}
	slices.SortStableFunc(out, func(a, c people.Space) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(c.Title))
	})
	return out
}

// PrivateSpaceTitle: the title of user's private space name, for user
// alone (PrivateSpaces), their personal space's for home while they have
// it (HasPrivate); "" where they have none of that name.
// Open to the doors: the title of a private space, only to its user.
//
//zone:door
func (ac *Access) PrivateSpaceTitle(user Asker, name string) string {
	if name == place.HomeSpaceName && ac.HasPrivate(user) {
		return ac.Settings().Spaces().HomeTitle(user.Name)
	}
	for _, sp := range ac.PrivateSpaces(user) {
		if sp.Name == name {
			return sp.Title
		}
	}
	return ""
}

// MainSpace: the main space's file as read, in the settings in effect: ok
// false when there is none, and then the main space is no one's.
func (ac *Access) MainSpace() (people.Space, bool) {
	k := ac.Settings().Spaces().MainKept()
	if k == nil {
		return people.Space{}, false
	}
	sp := k.Space
	sp.Entries, sp.Unread = slices.Clone(sp.Entries), slices.Clone(sp.Unread)
	return sp, true
}

// Space: the space name as its file says, in the settings in effect: ok
// false when there is no file of that name, and then it is no one's. A
// space whose file can't be read is there, with Broken saying why; one
// deleted for good (Erased) isn't, to no door, though its file keeps its
// name taken (SpaceFileThere).
// Open to the doors: a space's name and list as its file has them; who is
// told of it, a door asks first (Sees).
//
//zone:door
func (ac *Access) Space(name string) (people.Space, bool) { return spaceIn(ac.Settings(), name) }

// spaceIn: Space under the settings s.
func spaceIn(s *people.Settings, name string) (people.Space, bool) {
	k := s.Spaces().Space(name)
	if k == nil || k.Erased {
		return people.Space{}, false
	}
	sp := k.Space
	sp.Entries, sp.Unread = slices.Clone(sp.Entries), slices.Clone(sp.Unread)
	return sp, true
}

// SpaceNames: the names of the spaces there is a file of, in the settings
// in effect, A–Z; those whose file can't be read too.
// Open to the doors: every space's name, for a command on the host, whose
// user reads the files anyway.
//
//zone:door
func (ac *Access) SpaceNames() []string { return ac.Settings().Spaces().Names() }

// SetSpaceMembers: the space name's member list is entries (main: the
// main space's), written into its file (made when it isn't there: the space is made) with a line in
// .zone/spaces.log by by ("" for Zonewiki or the host), and taken up
// as this returns (TakeSpacesNow). Refused: a name that is no
// space's, an entry that is none or names one twice, and a file that is
// there and can't be read, which is left as it is. Who may change a space is the caller's to
// ask; this writes what it is given.
// Open to the doors: wikis are set up by it, which has no asker; a request's
// change goes through the operations of spaces.
//
//zone:door
func (ac *Access) SetSpaceMembers(by, name string, entries []people.SpaceEntry) error {
	if !place.SpaceName(name) && name != place.MainSpaceFile {
		return refusal.Refuse(MsgSpaceName, name, people.MsgGroupNameRule.With())
	}
	words, err := MemberWords(entries)
	if err != nil {
		return err
	}
	return ac.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		f.Set("", "members", strings.Join(words, ", "))
		line.Diff(was, entries)
		return nil
	})
}

// MemberWords: the entries as a members value writes them, each with its
// role ("@dev:writes"); refused: an entry that is none or names one twice.
func MemberWords(entries []people.SpaceEntry) ([]string, error) {
	var words []string
	seen := map[string]bool{}
	for _, e := range entries {
		read, ok := people.ParseSpaceEntry(e.String())
		switch {
		case !ok || read != e:
			return nil, refusal.Refuse(people.MsgSpaceEntryBad, e.String())
		case seen[e.Who]:
			return nil, refusal.Refuse(people.MsgSpaceEntryTwice, e.Who)
		}
		seen[e.Who] = true
		words = append(words, e.String())
	}
	return words, nil
}

// SetSpaceTitle: the space name's title is title (its name, where title is
// empty), written into its file with a line in .zone/spaces.log, as
// SetSpaceMembers writes a list. Refused: a name that is no space's, a
// title over a line, one with a lock (mdtext.HasLockSign) but the one it
// has already, and a file that is there and can't be read. may (nil:
// nothing) is asked under the file's lock with the space as its file has it, who may retitle it being
// the caller's to say: its error is why nothing is written.
// Open to the doors: wikis are set up by it, which has no asker; a request's
// change goes through the operations of spaces.
//
//zone:door
func (ac *Access) SetSpaceTitle(by, name, title string, may func(was people.Space) error) error {
	title = strings.TrimSpace(title)
	switch {
	case !place.SpaceName(name) && name != place.MainSpaceFile:
		return refusal.Refuse(MsgSpaceName, name, people.MsgGroupNameRule.With())
	case people.SpaceTitleBad(title):
		return refusal.Refuse(MsgSpaceTitleBad)
	}
	return ac.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if may != nil {
			if err := may(was); err != nil {
				return err
			}
		}
		if title != was.Title && mdtext.HasLockSign(title) {
			return refusal.Refuse(MsgSpaceTitleLock)
		}
		if title == "" {
			f.Unset("", "title")
		} else {
			f.Set("", "title", title)
		}
		line.Title = &title
		return nil
	})
}

// ChangeSpaceFile: editSpaceFile, and the change taken up (TakeSpacesNow).
func (ac *Access) ChangeSpaceFile(by, name string, edit people.SpaceEdit) error {
	defer ac.TakeSpacesNow()
	return ac.EditSpaceFile(by, name, edit)
}

// EditSpaceFile: edit made to the space name's file under its lock, onto
// the file as it is (a missing one empty), the keys edit leaves kept as
// they were; then the file written whole and its line in the log
// (RecordSpaceChange), unless edit left its text as it was. An error,
// edit's too: the file is as it was. Not taken up: the caller's to do, or the next look's.
func (ac *Access) EditSpaceFile(by, name string, edit people.SpaceEdit) error {
	return ac.EditHeldSpaceFile("", by, name, edit)
}

// EditHeldSpaceFile: editSpaceFile, of the file at the path held whose
// lock the caller holds (LockSpaceFile); "": its lock taken.
func (ac *Access) EditHeldSpaceFile(held, by, name string, edit people.SpaceEdit) error {
	line := people.SpaceLogLine{By: by, Space: name}
	read := func(path string) people.Space { return people.ReadSpace(path, name) }
	log := func() { // under the lock, as the write: the lines in the order of the writes
		line.At = ac.Now().UTC().Format("2006-01-02T15:04:05Z")
		ac.RecordSpaceChange(line)
	}
	write := func(f *settingsfile.File, was people.Space) error { return edit(f, was, &line) }
	if held != "" {
		return writeHeldSpaceFile(held, name, read, write, log)
	}
	return ac.WriteSpaceFile(name, read, write, log)
}

// WriteSpaceFile: edit made to the file of a space (file: a made space's
// name, or ~<user>/<name> for a private space's) under its lock, onto the
// file as it is (a missing or empty one empty, its Space then its name
// alone, an empty one as read says it, Broken), as read reads it; then the file written whole, unless edit left
// its text as it was; and then after (nil: nothing), still under the
// lock, so a made space's log lines follow its writes in order. after has
// no error to give: the change is made by then, and an answer that it
// failed would be untrue. Refused: a
// file there that can't be read (a link to nowhere and a folder too:
// spaceFileUnread), and what edit gives an error for, the
// file left as it is. The one writer of
// the spaces' files.
func (ac *Access) WriteSpaceFile(file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space) error, after func()) error {
	path, unlock, err := ac.LockSpaceFile(file)
	if err != nil {
		return err
	}
	defer unlock()
	return writeHeldSpaceFile(path, file, read, edit, after)
}

// writeHeldSpaceFile: WriteSpaceFile of the file at path, whose lock the
// caller holds.
func writeHeldSpaceFile(path, file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space) error, after func()) error {
	f, was := settingsfile.Empty(), people.Space{Name: filepath.Base(file), Title: people.DefaultTitle(filepath.Base(file))}
	b, err := os.ReadFile(path)
	if why := spaceFileUnread(path, err); why != "" {
		return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(file), why)
	}
	if strings.TrimSpace(string(b)) != "" { // an empty one: as a missing one, written whole
		if was = read(path); was.Broken != "" { // first: its words name no list, the parser's may
			return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(file), was.Broken)
		}
		if f, err = settingsfile.Parse(people.SpaceFileName(file), string(b), people.SpaceKeys); err != nil {
			return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(file), err)
		}
	} else if err == nil {
		was = read(path) // Broken: edit's to say whether it mends it
	}
	before := f.Text()
	if err := edit(f, was); err != nil || f.Text() == before {
		return err
	}
	if err := atomicfile.WriteDurable(path, f.Text(), 0o600); err != nil {
		return err
	}
	if after != nil {
		after()
	}
	return nil
}

// spaceFileUnread: why what lies at a space's file's path isn't read,
// where reading it gave err: "" where it was read, or nothing lies there,
// which a link to nowhere, not there to a read either, isn't.
func spaceFileUnread(path string, err error) string {
	if err == nil {
		return ""
	}
	st, lerr := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && errors.Is(lerr, os.ErrNotExist) {
		return ""
	}
	if lerr == nil && !st.Mode().IsRegular() {
		return people.MsgSpaceNoFile
	}
	return atomicfile.WithoutPath(err).Error() // a user is told this
}

// LockSpaceFile: the path of the space's file (a made space's name, or
// ~<user>/<name> for a private space's), locked against every other write
// of it (WriteSpaceFile, rewriteSpaceMembers)
// until unlock; its folder made where it isn't there. Its own lock is
// taken under the settings file's, shared (store's ShareSettings): the
// spaces' files are written beside each other, one at a time each, and
// never while the settings lock is held (a format, a change of the
// settings file, which writes the files it changes under it:
// HeldSpaceFile).
func (ac *Access) LockSpaceFile(file string) (path string, unlock func(), err error) {
	release, err := ac.ShareSettings()
	if err != nil {
		return "", nil, err
	}
	path, err = ac.spaceFilePath(file)
	var unlockFile func()
	if err == nil {
		unlockFile, err = store.LockFile(filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".lock"))
	}
	if err != nil {
		release()
		return "", nil, err
	}
	return path, func() { unlockFile(); release() }, nil
}

// HeldSpaceFile: LockSpaceFile for the holder of the settings lock (_,
// LockSettings), which keeps every other writer of the spaces' files
// out: the space's own lock isn't needed then, and LockSpaceFile would
// wait on that holder.
func (ac *Access) HeldSpaceFile(_ *store.SettingsLock, file string) (path string, err error) {
	return ac.spaceFilePath(file)
}

// WriteHeldSpaceFile: WriteSpaceFile for the holder of the settings lock
// h (HeldSpaceFile), which takes no lock of its own: a private space's
// file written by zonewiki space adopt, which holds LockSettings to its
// last write (a made space's: EditHeldSpaceFile).
func (ac *Access) WriteHeldSpaceFile(h *store.SettingsLock, file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space) error, after func()) error {
	path, err := ac.HeldSpaceFile(h, file)
	if err != nil {
		return err
	}
	return writeHeldSpaceFile(path, file, read, edit, after)
}

// WriteTombstone: the file of the made space name made what is left of
// one deleted for good: ended = erased, nothing else, written durably in
// one write. Again it writes nothing. An error, the file as it was, where
// it can't be read or is no regular file (a link, which the book doesn't
// read). The caller holds the settings lock h; the server takes
// the file up next, and only then does the caller say that the space is
// gone (store.SpaceStageGone): from that stage on its name is kept taken by
// this file alone. No line in spaces.log: the caller's.
func (ac *Access) WriteTombstone(h *store.SettingsLock, name string) error {
	if !place.SpaceName(name) {
		return refusal.Refuse(MsgSpaceName, name, people.MsgGroupNameRule.With())
	}
	path, err := ac.HeldSpaceFile(h, name)
	if err != nil {
		return err
	}
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(name), "it is a link, a folder or a device, not a file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return writeHeldSpaceFile(path, name, func(path string) people.Space { return people.ReadSpace(path, name) },
		func(f *settingsfile.File, _ people.Space) error {
			left := settingsfile.Empty()
			left.Set("", "ended", people.EndedErased)
			*f = *left
			return nil
		}, nil)
}

// SpaceFileNow: the space's file (a made space's, or user's private space
// name's) as it is on the disk now, or an error where it isn't a regular
// file that can be read, the Space then its name alone. The folder of the
// spaces' files is asked first (spaceFilesFolder), and for a private one's
// its user's, where RemoveHeldSpaceFile looks too (privateFilesFolder). For
// a deletion for good; a personal space's, whose file says a title alone:
// SpaceFileRemovable.
func (ac *Access) SpaceFileNow(file, user, name string) (people.Space, error) {
	sp := people.Space{Name: name, Title: people.DefaultTitle(name)}
	dir, err := ac.spaceFilesFolder()
	if user != "" {
		dir, err = ac.privateFilesFolder(file)
	}
	if err == nil && dir == "" {
		err = fmt.Errorf("%s: %w", people.SpaceFileName(file), os.ErrNotExist)
	}
	if err != nil {
		return sp, err
	}
	path := filepath.Join(dir, filepath.Base(file))
	fi, err := os.Lstat(path)
	switch {
	case err != nil:
		return sp, err
	case !fi.Mode().IsRegular():
		return sp, fmt.Errorf("%s is no regular file", path)
	case user != "":
		sp = people.ReadPrivateSpace(path, user, name)
	default:
		sp = people.ReadSpace(path, name)
	}
	if sp.Broken != "" {
		return sp, fmt.Errorf("%s can't be read: an admin mends it first", people.SpaceFileName(file))
	}
	return sp, nil
}

// spaceFilesFolder: the folder of the spaces' files; an error where it isn't
// there or can't be reached, which says of no file that it isn't there. An
// empty folder in its place (the mount point of a disk not mounted) isn't
// told from one without files: a personal space then has no title.
func (ac *Access) spaceFilesFolder() (string, error) {
	dir := ac.StatePath(people.SpaceFilesDir)
	if fi, err := os.Stat(dir); err != nil {
		return "", fmt.Errorf("the folder of the spaces' files can't be looked at: %w", err)
	} else if !fi.IsDir() {
		return "", fmt.Errorf("%s, the folder of the spaces' files, is none", dir)
	}
	return dir, nil
}

// privateFilesFolder: the folder a private space's file (~<user>/<name>)
// is in, "" where that user has none; none is made. An error where that
// can't be told, or where what lies there is no folder (a link too, which
// the book doesn't follow).
func (ac *Access) privateFilesFolder(file string) (string, error) {
	dir, err := ac.spaceFilesFolder()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, filepath.Dir(file))
	fi, err := os.Lstat(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	case !fi.IsDir():
		return "", fmt.Errorf("%s is a link or a file, not a folder", dir)
	}
	return dir, nil
}

// SpaceFileRemovable: nil where at the name of the personal space's file
// (~<user>/home) lies nothing, or anything but a folder: whatever the file
// says, one that can't be read and a link too. An error where a folder lies
// there, or what does can't be told. Whether the user's folder can be
// written to isn't asked: where it can't, RemoveHeldSpaceFile fails. For a
// deletion for good, before its intent.
func (ac *Access) SpaceFileRemovable(file string) error {
	dir, err := ac.privateFilesFolder(file)
	if err != nil || dir == "" {
		return err
	}
	path := filepath.Join(dir, filepath.Base(file))
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil && fi.IsDir() {
		err = fmt.Errorf("%s is a folder, not a file", path)
	}
	return err
}

// RemoveHeldSpaceFile: a private space's file (~<user>/<name>, a personal
// space's too) and its lock removed, durably; nothing where it is gone, or
// was never there. The caller holds the settings lock (_), so nobody holds
// the file's.
func (ac *Access) RemoveHeldSpaceFile(_ *store.SettingsLock, file string) error {
	dir, err := ac.privateFilesFolder(file)
	if err != nil || dir == "" {
		return err
	}
	name := filepath.Base(file)
	for _, at := range []string{filepath.Join(dir, name), filepath.Join(dir, "."+name+".lock")} {
		if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return atomicfile.SyncDirs(ac.Cfg.Data, dir)
}

// LogSpaceDeleted: the line in .zone/spaces.log that by deleted the made
// space name for good, once: its name is never another's, so where the log
// has one it is this deletion's, run again. An error where the log can't
// be read or written, unlike RecordSpaceChange's: the deletion is run again. The
// caller holds the settings lock (_).
func (ac *Access) LogSpaceDeleted(_ *store.SettingsLock, by, name string) error {
	log, err := ac.spacesLogText()
	if err != nil {
		return err
	}
	for line := range strings.Lines(log) {
		var l people.SpaceLogLine
		if json.Unmarshal([]byte(line), &l) == nil && l.Space == name && l.Deleted {
			return nil
		}
	}
	return ac.appendSpaceLog(people.SpaceLogLine{At: ac.Now().UTC().Format("2006-01-02T15:04:05Z"), By: by, Space: name, Deleted: true})
}

// LogSpaceNamed: the log has a line of the space name, so that its file,
// were it emptied, isn't taken for a write cut off (SpaceFileCutOff): where
// it has none, one without a change is written, by by. An error where the
// log can't be read or written, unlike RecordSpaceChange's. The caller holds
// the settings lock (_).
func (ac *Access) LogSpaceNamed(_ *store.SettingsLock, by, name string) error {
	if named, err := ac.spacesLogNames(name); err != nil || named {
		return err
	}
	return ac.appendSpaceLog(people.SpaceLogLine{At: ac.Now().UTC().Format("2006-01-02T15:04:05Z"), By: by, Space: name})
}

// spacesLogNames: .zone/spaces.log has, or may have, a line of the space
// name (people.SpacesLogMayName), so its file was written whole once, as
// the line follows the write. An error where the log can't be read.
func (ac *Access) spacesLogNames(name string) (bool, error) {
	log, err := ac.spacesLogText()
	return err == nil && people.SpacesLogMayName(strings.NewReader(log), name), err
}

// spaceFilePath: the path of the space's file, its folder made where it
// isn't there.
func (ac *Access) spaceFilePath(file string) (string, error) {
	dir := ac.StatePath(people.SpaceFilesDir, filepath.Dir(file))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(file)), nil
}

// RecordSpaceChange: line, of a change of a space already made, in
// .zone/spaces.log, under the lock the change was made under. Where the
// log can't be written the line goes whole to the server's log instead (a
// command's: to its error output): the change holds, so its caller answers it
// as made, and who let whom in stays on record.
func (ac *Access) RecordSpaceChange(line people.SpaceLogLine) {
	if err := ac.appendSpaceLog(line); err != nil {
		b, _ := json.Marshal(line)
		oplog.Logf("%s/%s can't be written (%v), so Changes of %s may not list this change, which is made: %s",
			people.StateDirName, people.SpacesLogName, err, people.SpaceFileName(line.Space), b)
	}
}

// appendSpaceLog: line at the end of .zone/spaces.log, on a line of its
// own also where the last one was cut off (a full disk, a kill). The log is
// locked from the look at its end to the write, as the changes of two
// spaces, or a command's, are logged side by side; no lock is taken
// under it. An error where the log is one that can't be read (SpacesLog):
// the lock and the write would make a new log where a link leads nowhere,
// which would then be read as all there ever was.
func (ac *Access) appendSpaceLog(line people.SpaceLogLine) error {
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	if there, err := ac.SpacesLog(); err == nil {
		_ = there.Close()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	path := ac.StatePath(people.SpacesLogName)
	unlock, err := store.LockFile(path)
	if err != nil {
		return err
	}
	defer unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if cutOffAtEnd(f) {
		b = append([]byte("\n"), b...)
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// cutOffAtEnd: f doesn't end with a newline, or that can't be told: its
// readers pass over a blank line, not over two lines glued to one.
func cutOffAtEnd(f *os.File) bool {
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return err != nil
	}
	last := make([]byte, 1)
	_, err = f.ReadAt(last, st.Size()-1)
	return err != nil || last[0] != '\n'
}

// SpaceFileCutOff: the space name's file is empty, and .zone/spaces.log
// has no line of it: a write of it cut off by a kill (before writes were
// whole), as its line follows a whole write (editSpaceFile). One the log
// has was written whole once, so emptied since by someone, whose word it
// is; as is one where a line of the log says no space, and what is no
// file (a link, a folder). An error where the file (one gone meanwhile
// too) or the log can't be read: whether it was cut off isn't known.
func (ac *Access) SpaceFileCutOff(name string) (bool, error) {
	path := ac.StatePath(people.SpaceFilesDir, name)
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		return false, err
	}
	if empty, err := people.SpaceFileEmpty(path); err != nil || !empty {
		return false, err
	}
	named, err := ac.spacesLogNames(name)
	return err == nil && !named, err
}

// WriteMainSpace: the main space's first list (MainFirstList), written
// into its file (.zone/spaces/main) with its line in .zone/spaces.log by
// by ("" for Zonewiki or the host), unless there is a file: one there,
// also one that can't be read or is empty, is left as it is, as its
// owners' word, and where there is none but the log names it, none is
// written (WriteMainSpaceUntaken); and taken up. For zonewiki user add, before it names a
// wiki's first user, and the tests' wikis; the naming itself writes it
// with WriteMainSpaceUntaken. Without it the main space of a wiki with
// users is no one's.
// Open to the doors: a wiki is set up by it, by the host's command or a
// test, before anyone asks it.
//
//zone:door
func (ac *Access) WriteMainSpace(by string) error {
	defer ac.TakeSpacesNow()
	return ac.WriteMainSpaceUntaken(by, false)
}

// WriteMainSpaceUntaken: WriteMainSpace, not taken up: for the naming
// (nameWiki), whose caller puts the spaces' files in effect with the
// settings after it (a start, or the reload that brings the first users:
// nameAtReload, ReloadMu held).
//
// mendEmpty: this is the naming of a wiki, whose own earlier write of the file an empty one
// without a line in the log is, cut off (SpaceFileCutOff): it is written
// again, and said. Anywhere else, and
// where the log has the file, an empty file is someone's doing, left as it
// is, no one's, which the log says (logUnread). A file that can't be
// looked at (its folder not one), or not read to see whether it was cut
// off, is an error, never taken for one there or for none. A file someone
// wrote since the look, as the write finds it under its lock, is left as
// it is too.
//
// No file, but a line of it in the log: the list is lost, and may have been
// narrower than the first, or nobody's. None is written: the main space is
// no one's, and the next start warns of it. A log that can't be read is an
// error here too.
func (ac *Access) WriteMainSpaceUntaken(by string, mendEmpty bool) error {
	there, err := ac.SpaceFileThere(place.MainSpaceFile)
	if err != nil {
		return err
	}
	if there {
		if !mendEmpty {
			return nil
		}
		if cutOff, err := ac.SpaceFileCutOff(place.MainSpaceFile); err != nil || !cutOff {
			return err
		}
	} else if lost, err := ac.spacesLogNames(place.MainSpaceFile); err != nil || lost {
		return err
	}
	words := strings.Join(EntryWords(people.MainFirstList()), ", ")
	return ac.EditSpaceFile(by, place.MainSpaceFile, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if f.Text() != "" || was.Broken != "" && !there { // was.Broken: an empty one
			return nil
		}
		if there {
			oplog.Logf("%s is empty, as a write of it cut off leaves it: written again with the main space's first list, %s",
				people.SpaceFileName(place.MainSpaceFile), words)
		}
		f.Set("", "members", words)
		line.Diff(was, people.MainFirstList())
		return nil
	})
}

// TakeSpacesNow: what changed in the spaces' files taken up now, not at the
// next look (TakeSpaces): in effect as this returns, whoever took it up.
func (ac *Access) TakeSpacesNow() {
	take := func() func() {
		ac.ReloadMu.Lock()
		defer ac.ReloadMu.Unlock()
		return ac.TakeSpaces()
	}
	take()()
}

// TakeSpaces: the spaces' files, and which spaces are going, that changed since the settings in effect
// read them, read again and put in effect (PutInEffect) with the settings
// as they are: the settings file isn't read for it. Called with ReloadMu
// held; rest, never nil, is PutInEffect's.
func (ac *Access) TakeSpaces() (rest func()) {
	base := ac.Settings()
	if base == nil || ac.Cfg == nil {
		return func() {}
	}
	s := ac.WithSpacesOf(base, base)
	if s.Spaces() == base.Spaces() {
		return func() {}
	}
	return ac.PutInEffect(s)
}

// EntryWords: the entries as a file writes them, each with its role.
func EntryWords(entries []people.SpaceEntry) []string {
	words := make([]string, len(entries))
	for i, e := range entries {
		words[i] = e.String()
	}
	return words
}
