// What a wiki's users keep beside it, moving with the wiki (Moving a wiki
// in docs/spec/deployment.md): what each watches and wants mailed
// (.zone/watch/<user>.json, watchfile.go) and what each has seen of the tasks'
// news (.zone/seen/<user>.json, taskseen.go). An export copies the files of
// the users the settings file names; an import takes each for what anyone
// may have made (transfer.go): it reads what Zonewiki would have written
// itself out of it and writes that anew, for a user the imported settings
// have, and passes over the rest.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/mcp"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

// The most an import takes of one user's file: watches, and looks at
// tasks. Zonewiki's own files stay far below (a look is taken out once a
// file names more than seenKept tasks).
const (
	importedWatches = 5000
	importedLooks   = 5000
)

// userFileName: the file of user in one of wikiarchive.UserFolders, ""
// for a name that is no file's.
func userFileName(user string) string {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return ""
	}
	return user + ".json"
}

// exportUserFiles copies the files of users (the settings file's) into the
// clone an export writes, and says how many users have one. A file that
// isn't there is nobody's loss, one that can't be read is said in the log
// and left out (unread: what the log said), one over UserFileMax is left
// out and named (tooBig); Zonewiki writes each whole, by a rename, so
// one read while it runs is never half of it.
func exportUserFiles(wk *wiki.Wiki, clone string, users []string) (n int, unread, tooBig []string, err error) {
	have := map[string]bool{}
	for _, folder := range wikiarchive.UserFolders {
		for _, user := range users {
			name := userFileName(user)
			if name == "" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(wk.Store.StatePath(folder), name))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				unread = append(unread, fmt.Sprintf("export: %s/%s/%s can't be read, and isn't in the archive: %v", people.StateDirName, folder, name, err))
				oplog.Logf("%s", unread[len(unread)-1])
			}
			if len(raw) > wikiarchive.UserFileMax {
				tooBig = append(tooBig, people.StateDirName+"/"+folder+"/"+name)
				continue
			}
			if err != nil || len(raw) == 0 {
				continue
			}
			if err := atomicfile.WriteOwnerOnly(filepath.Join(clone, people.StateDirName, folder, name), string(raw)); err != nil {
				return 0, nil, nil, err
			}
			have[user] = true
		}
	}
	return len(have), unread, tooBig, nil
}

// userFiles: what an import keeps of the archive's user files: folder →
// user → the file's text, as Zonewiki writes it.
type userFiles map[string]map[string]string

// users: how many users have a file.
func (f userFiles) users() int {
	names := map[string]bool{}
	for _, files := range f {
		for user := range files {
			names[user] = true
		}
	}
	return len(names)
}

// readUserFiles reads the user files an archive was unpacked with (src:
// its wiki/), those of users alone, each through its folder's reading
// (importedWatch, importedSeen). What can't be read, or holds nothing to
// keep, is passed over: a user without their watches is the import of a
// day ago, not a broken wiki.
func readUserFiles(src string, users []string) userFiles {
	read := map[string]func([]byte) string{"watch": importedWatch, "seen": importedSeen}
	out := userFiles{}
	for _, folder := range wikiarchive.UserFolders {
		for _, user := range users {
			name := userFileName(user)
			if name == "" {
				continue
			}
			path := filepath.Join(src, people.StateDirName, folder, name)
			if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > wikiarchive.UserFileMax {
				continue
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if text := read[folder](raw); text != "" {
				if out[folder] == nil {
					out[folder] = map[string]string{}
				}
				out[folder][user] = text
			}
		}
	}
	return out
}

// write puts the files into the wiki at dir, each for its owner alone.
func (f userFiles) write(dir string) error {
	for folder, files := range f {
		for user, text := range files {
			if err := atomicfile.WriteOwnerOnly(filepath.Join(dir, people.StateDirName, folder, userFileName(user)), text); err != nil {
				return err
			}
		}
	}
	return nil
}

// watchKeyOK: key could be a watch: a page's slug, or a folder's path with
// a "/" after it. Not whether there is such a page: a watch of none tells
// nothing, as one of a page deleted since.
func watchKeyOK(key string) bool {
	slug := strings.TrimSuffix(key, "/")
	if slug == "" || len(key) > 500 {
		return false
	}
	for _, part := range strings.Split(slug, "/") {
		if part == "" || part == "." || part == ".." || strings.ContainsFunc(part, func(r rune) bool { return r < ' ' || r == '\\' || r == 0x7f }) {
			return false
		}
	}
	return true
}

var (
	lookAfterRE = regexp.MustCompile(`^[0-9a-f]{1,40}$`)
	lookCommRE  = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)
)

// importedWatch: a watch file as an import writes it, from an archive's
// bytes: the watches that could be one, what was seen of those, and the
// kinds of mail Zonewiki knows, in its order, and the mentions unread, each
// of what could be a page, by what could be a user, and the editor chosen
// if it is one, and the pins of what could be a space. "" for nothing to keep.
// (Which kinds a user may have is asked when a mail goes out: mails.)
//
//zone:complex 26
func importedWatch(raw []byte) string {
	var in shared.Watched
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	out := shared.Watched{Watch: map[string]int64{}, Seen: map[string]shared.SeenAt{}, Editor: people.EditorChoice(in.Editor),
		Pins: importedPins(in.Pins)}
	for _, key := range slices.Sorted(maps.Keys(in.Watch)) {
		if at := in.Watch[key]; watchKeyOK(key) && at > 0 && len(out.Watch) < importedWatches {
			out.Watch[key] = at
		}
	}
	for _, slug := range slices.Sorted(maps.Keys(in.Seen)) {
		at := in.Seen[slug]
		if _, covered := out.Covers(slug); !covered || !watchKeyOK(slug) || at.At < 0 || at.Sha != "" && !history.ShaRE.MatchString(at.Sha) ||
			len(out.Seen) >= importedWatches {
			continue
		}
		out.Seen[slug] = at
	}
	for _, kind := range people.MailKinds {
		if slices.Contains(in.Mail, kind) {
			out.Mail = append(out.Mail, kind)
		}
	}
	for _, slug := range slices.Sorted(maps.Keys(in.Mentions)) {
		m := in.Mentions[slug]
		if !watchKeyOK(slug) || strings.HasSuffix(slug, "/") || m.At <= 0 || !place.UserNameRE.MatchString(m.By) ||
			m.Sha != "" && !history.ShaRE.MatchString(m.Sha) || len(out.Mentions) >= importedWatches {
			continue
		}
		if out.Mentions == nil {
			out.Mentions = map[string]shared.PageMention{}
		}
		m.Note = news.TellNote(m.Note)
		out.Mentions[slug] = m
	}
	if out.Empty() {
		return ""
	}
	text, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return ""
	}
	return string(text) + "\n"
}

// importedPins: the pins of an archive's watch file that could be a space's
// folder, once each; nil, never chosen, stays nil. Not whether there is such a
// space: a pin of none shows nowhere.
func importedPins(pins []string) []string {
	if pins == nil {
		return nil
	}
	out := []string{}
	for _, pin := range pins {
		if place.IsStoreKey(pin) && !slices.Contains(out, pin) && len(out) < importedWatches {
			out = append(out, pin)
		}
	}
	return out
}

// importedSeen: a seen file as an import writes it, from an archive's
// bytes: the looks at what could be a task, each as Zonewiki writes one.
func importedSeen(raw []byte) string {
	var in map[string]tasks.Look
	if json.Unmarshal(raw, &in) != nil {
		return ""
	}
	out := map[string]tasks.Look{}
	for _, id := range slices.Sorted(maps.Keys(in)) {
		at := in[id]
		if _, err := time.Parse("2006-01-02T15:04", at.At); err != nil || !mcp.TaskIDRE.MatchString(id) || len(out) >= importedLooks ||
			at.After != "" && !lookAfterRE.MatchString(at.After) || at.Comment != "" && !lookCommRE.MatchString(at.Comment) {
			continue
		}
		out[id] = at
	}
	if len(out) == 0 {
		return ""
	}
	text, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return ""
	}
	return string(text) + "\n"
}

// exportSpaceFiles copies the spaces' files (.zone/spaces/<name>: who is
// in each made space and in the main space) and the log of their changes
// (.zone/spaces.log) into the clone an export writes; how many spaces'
// files came along, and what was left out for its size. A lock or a
// temporary file of a write is no space's file. Zonewiki writes each file
// whole, by a rename, and the log a line at a time: one read while it runs
// is never half of a file, at most without its newest line. The users'
// private spaces' files come along too (exportPrivateSpaceFiles), not
// counted among the spaces. A folder that can't be listed
// (people.ListSpaceFiles) stops the export; one that isn't there has none.
// Of the main space's file too big for the archive an empty list comes
// along (noOnesList): without one, an import would leave that space to a
// naming's first list, everyone's.
// So does a space's file, main's too, that can't be read or is a link or a
// folder: the archive would be without its member list. So does one too big
// for the archive that says its space was deleted for good, or may: left
// out, the space's name would be free.
func exportSpaceFiles(wk *wiki.Wiki, clone string) (n int, left []string, err error) {
	dir := wk.Store.StatePath(spaces.SpaceFilesFolder)
	entries, err := people.ListSpaceFiles(dir)
	if err != nil {
		return 0, nil, fmt.Errorf("%s/%s can't be listed (%v), and the archive would be without who is in each space: "+
			"make it readable (a link: put back what it leads to), then export again", people.StateDirName, spaces.SpaceFilesFolder, err)
	}
	to := filepath.Join(clone, people.StateDirName, wikiarchive.SpacesFolder)
	for _, e := range entries {
		if !spaces.IsSpaceFile(e.Name()) {
			continue
		}
		if !e.Type().IsRegular() {
			return 0, nil, spaceFileAway(e.Name(), "it is a link or a folder, not a file")
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		switch {
		case err != nil:
			return 0, nil, spaceFileAway(e.Name(), err)
		case len(raw) > wikiarchive.SpaceFileMax:
			if spaces.MayBeTombstone(e.Name(), string(raw)) {
				return 0, nil, spaceFileAway(e.Name(), "it is over 1 MB, and says that the space was deleted for good, or may")
			}
			left = append(left, people.SpaceFileName(e.Name()))
			if e.Name() != place.MainSpaceFile {
				continue
			}
			raw = []byte(noOnesList)
		}
		if err := atomicfile.WriteOwnerOnly(filepath.Join(to, e.Name()), string(raw)); err != nil {
			return 0, nil, err
		}
		n++
	}
	out, err := exportPrivateSpaceFiles(dir, entries, to)
	if err != nil {
		return 0, nil, err
	}
	left = append(left, out...)
	raw, err := readSpacesLog(wk.Store.StatePath(spaces.SpacesLogFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return n, left, nil
	case err != nil:
		return 0, nil, err
	case len(raw) > wikiarchive.SpacesLogMax:
		return n, append(left, people.StateDirName+"/"+spaces.SpacesLogFile), nil
	}
	return n, left, atomicfile.WriteOwnerOnly(filepath.Join(clone, people.StateDirName, wikiarchive.SpacesLog), string(raw))
}

// readSpacesLog: the spaces' log at path, for the archive; fs.ErrNotExist
// only where none is there. A link that leads nowhere is another error:
// without the log an import would take a main space's file that was lost for
// one never written.
func readSpacesLog(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		if l, lerr := os.Lstat(path); lerr == nil && l.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is a link that leads nowhere: put back what it leads to, then export again", path)
		}
	}
	return raw, err
}

// exportPrivateSpaceFiles copies each user's private spaces' files
// (.zone/spaces/~<user>/<name>, among entries of dir) into to, as the
// reader takes them (IsPrivateSpaceFile: a folder, not a link; a file of
// a private space's name, not a link); what was left out for its size. A
// user's folder or a file that can't be read, or is a link or anything
// else, stops the export: the archive would be without what the file says,
// that its space is closed too, and nothing is left out without a word.
func exportPrivateSpaceFiles(dir string, entries []os.DirEntry, to string) (left []string, err error) {
	for _, e := range entries {
		if !spaces.IsPrivateSpacesFolder(e.Name()) {
			continue
		}
		if !e.IsDir() {
			return nil, spaceFileAway(e.Name(), "it is a link or a file, not a folder")
		}
		files, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, spaceFileAway(e.Name(), err)
		}
		for _, f := range files {
			if !spaces.IsPrivateSpaceFile(e.Name(), f.Name()) {
				continue
			}
			if !f.Type().IsRegular() {
				return nil, spaceFileAway(e.Name()+"/"+f.Name(), "it is a link or a folder, not a file")
			}
			raw, err := os.ReadFile(filepath.Join(dir, e.Name(), f.Name()))
			switch {
			case err != nil:
				return nil, spaceFileAway(e.Name()+"/"+f.Name(), err)
			case len(raw) > wikiarchive.SpaceFileMax:
				left = append(left, people.StateDirName+"/"+spaces.SpaceFilesFolder+"/"+e.Name()+"/"+f.Name())
			default:
				err = atomicfile.WriteOwnerOnly(filepath.Join(to, e.Name(), f.Name()), string(raw))
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return left, nil
}

// spaceFileAway: the export's refusal over name, a space's file, a user's
// folder of private spaces' files or a file in it, that is there but
// can't be read.
func spaceFileAway(name string, why any) error {
	return fmt.Errorf("%s/%s/%s can't be read (%v), and the archive would be without what it says of a space: "+
		"make it readable (a link: put what it leads to in its place), then export again", people.StateDirName, spaces.SpaceFilesFolder, name, why)
}

// noOnesList: a space's file whose list takes in no one, written for the
// main space's where what it said can't come along: the naming of a wiki
// leaves it as it is, and an admin fills it.
const noOnesList = "members =\n"

// spaceFiles: what an import keeps of the archive's spaces' files, each
// as ImportedSpaceFile wrote it anew (by the space's name), and of their
// log (ImportedSpacesLog); and what it left out, in its words.
type spaceFiles struct {
	files   map[string]string
	private map[string]string // the users' private spaces' files (ImportedPrivateSpaceFile), by ~<user>/<name>
	log     string
	left    []string
	refused []string        // files that may say a space is closed or deleted, which can't be told: no wiki is made without them
	erased  map[string]bool // the made spaces deleted for good, by name: their files alone come along
	// shut: the main space's file, by its name, where the archive's can't be
	// read, its list names no one here, or it is missing though the log names
	// it or may (people.SpacesLogMayName): an empty list, no one's, as with
	// none there the naming of a wiki not named yet would write its first
	// list, everyone's. Else none.
	shut map[string]string
	// nobody: shut is the archive's own list, which has no entry at all:
	// nothing is left out, and the report says it as it is.
	nobody bool
	// logUnread: why the archive's log of the spaces' changes can't be read;
	// nil where it is read, or isn't there.
	logUnread error
	// logged: the archive has the file of a made space not deleted for good
	// or of the main space, one that can't be read too: the log of the changes
	// would hold its making. logMissing: it has one, and no log or one that
	// says nothing: who came and went before isn't known.
	logged, logMissing bool
	closed             int // how many of the spaces that come along are closed, the private ones too
}

// reposKnown: each of the repositories repos, at a store's place, is one
// the wiki's registry, as an import writes it, lists, as the scan would
// (place's FolderOwner): one in a user's folder (~/<user>/<space>) of a
// user the settings list (users; none without settings), a private
// space's only with its file, one of a made space of a space whose file
// comes along and says no deletion for good. Any other is refused: no
// one's in the wiki made of them, it would become the space of whoever is
// later made a user, or the space made later, of that name, whose people
// would read and own its pages; a private space without its file may have
// been closed, and its user would read its past. So is a file that may say
// a space is closed or deleted and can't be read (refused), and the log of
// the spaces' changes that can't be read (logUnread).
func (f spaceFiles) reposKnown(repos, users []string) error {
	if len(f.refused) > 0 {
		return fmt.Errorf("%s: whether the space is closed or deleted can't be told, and it would be open, or its name free. "+
			"Correct the file in the wiki, then export again", strings.Join(f.refused, "; "))
	}
	if f.logUnread != nil {
		return fmt.Errorf("the archive's file %s/%s can't be read (%v): the wiki made of it would be without who was put in "+
			"or taken out of its spaces. Make it readable in the wiki, then export again", people.StateDirName, wikiarchive.SpacesLog, f.logUnread)
	}
	for _, folder := range repos {
		owner, _ := place.FolderOwner(folder)
		user, mine := owner.User()
		space, made := owner.Group()
		file := spaces.SpaceFileOf(folder)
		switch {
		case mine && !slices.Contains(users, user):
			return fmt.Errorf("the archive's repository %s is of the user %s, whom the archive's settings don't list: "+
				"imported, it would be the space of whoever is made a user named %s later. Put the user back in the "+
				"wiki's settings, or move the folder out of the wiki, then export again", folder, user, user)
		case mine && file != "" && f.private[file] == "":
			return fmt.Errorf("the archive's repository %s is of a private space whose file doesn't come along or can't be read: "+
				"imported, it would be open to %s though it may be closed. Put the space's file back or correct it, or "+
				"move the folder out of the wiki, then export again", folder, user)
		case made && !f.has(space):
			return fmt.Errorf("the archive's repository %s is of the space %s, whose file (who is in it) doesn't come "+
				"along with the archive's settings: imported, it would be the pages of whatever space is made named %s "+
				"later. Put the space's file back, or move the folder out of the wiki, then export again", folder, space, space)
		case made && f.erased[space]:
			return fmt.Errorf("the archive's repository %s is of the space %s, whose file says it was deleted for good: "+
				"which is right can't be told. Move the folder out of the wiki, then export again", folder, space)
		}
	}
	return nil
}

// has: the space's file comes along (files).
func (f spaceFiles) has(space string) bool {
	_, ok := f.files[space]
	return ok
}

// hasMain: the main space's file is written, with its list or empty (shut).
func (f spaceFiles) hasMain() bool { return f.has(place.MainSpaceFile) || len(f.shut) > 0 }

// privateSpaces: how many private spaces' files are written (private), the
// personal spaces' aside, which say a title alone.
func (f spaceFiles) privateSpaces() (n int) {
	for file := range f.private {
		if path.Base(file) != place.HomeSpaceName {
			n++
		}
	}
	return n
}

// readSpaceFiles reads the spaces' files an archive was unpacked with
// (src: its wiki/), with the imported settings file (config): each made
// anew of what Zonewiki reads in it, its entries that name no user and no
// group of those settings left out. Without users in the settings none
// comes but that of a space deleted for good, whose name stays taken, and
// the main space's, which the wiki's naming would else write anew for
// everyone; the others are said (left). An import makes a whole wiki and
// never adds to one, so no space it writes is there before it: a list
// written is the archive's, never wider. A folder that can't be listed is
// refused (refuseFolder); one that isn't there has none.
func readSpaceFiles(src, config string) spaceFiles {
	out := spaceFiles{files: map[string]string{}, private: map[string]string{}, erased: map[string]bool{}}
	f, err := people.ParseConfig(config)
	if err != nil {
		return out
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		return out
	}
	dir := filepath.Join(src, people.StateDirName, wikiarchive.SpacesFolder)
	entries, err := people.ListSpaceFiles(dir)
	if err != nil {
		out.refuseFolder("", err)
	}
	for _, e := range entries {
		if e.IsDir() {
			if s.Users != nil {
				out.readPrivate(dir, e.Name(), s)
			} else {
				out.left = append(out.left, fmt.Sprintf("the private spaces' files in %s, as the settings list no users", e.Name()))
			}
			continue
		}
		if e.Type().IsRegular() {
			out.readMade(dir, e.Name(), s)
		}
	}
	raw, err := os.ReadFile(filepath.Join(src, people.StateDirName, wikiarchive.SpacesLog))
	out.takeLog(raw, err, s.Users != nil)
	return out
}

// takeLog takes the archive's log of the spaces' changes, raw as read (or
// err), once its spaces' files are read: with users in the settings alone.
// Where it names the main space's file, or may, and the archive has none,
// the list is lost, and an empty one is written in its place (shut).
func (f *spaceFiles) takeLog(raw []byte, err error, users bool) {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.logUnread = err
	}
	if !f.hasMain() && people.SpacesLogMayName(bytes.NewReader(raw), place.MainSpaceFile) {
		f.shut = map[string]string{place.MainSpaceFile: noOnesList}
		f.left = append(f.left, "who is in the main space, whose file the archive doesn't hold though its log of the spaces' changes names it, "+
			"or may, as not all of the log can be read (an older export left one over 1 MB out): the space is no one's until an admin says who is in it")
	}
	if !users {
		return
	}
	f.logMissing = f.logged && f.logUnread == nil && len(bytes.TrimSpace(raw)) == 0
	if err == nil {
		var n int
		if f.log, n = spaces.ImportedSpacesLog(raw); n > 0 {
			f.left = append(f.left, fmt.Sprintf("%s of %s that Zonewiki can't read", history.Counted(n, "line", "lines"), spaces.SpacesLogFile))
		}
	}
}

// readMade reads the file name of the archive's .zone/spaces (dir), a made
// space's or the main space's (readSpaceFiles).
func (f *spaceFiles) readMade(dir, name string, s *wiki.Settings) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		f.refuse(name, err)
		return
	}
	in := spaces.ImportedSpaceFile(name, string(raw), s)
	main := name == place.MainSpaceFile
	if s.Users == nil && !in.Erased && !in.Untold && !main {
		f.left = append(f.left, fmt.Sprintf("the file of the space %s (who is in it), as the settings list no users", name))
		return
	}
	if f.refusedOrCounted(name, in) {
		return
	}
	f.logged = f.logged || spaces.IsSpaceFile(name) && !in.Erased
	if in.Why != "" {
		if main {
			f.shut = map[string]string{name: noOnesList}
		}
		f.left = append(f.left, fmt.Sprintf("the space %s's file, which can't be read (%s): the space is no one's until an admin says who is in it", name, in.Why))
		return
	}
	if len(in.Left) > 0 {
		f.left = append(f.left, fmt.Sprintf("of the space %s's list, %s, which name no user or group here or can't be read", name, strings.Join(in.Left, ", ")))
	}
	if main && in.NoOnes {
		f.shut = map[string]string{name: in.Text}
		f.left = append(f.left, mainNamesNoOne(in)...)
		f.nobody = len(in.Left) == 0
		return
	}
	f.files[name] = in.Text
	if in.Erased {
		f.erased[name] = true
	}
}

// mainNamesNoOne: what is left out with the main space's list in, which
// takes in no one: who is in it, where the archive's names somebody, none
// of them here; nothing where it has no entry (nobody).
func mainNamesNoOne(in spaces.ImportedFile) []string {
	if len(in.Left) == 0 {
		return nil
	}
	return []string{"who is in the main space, as its list in the archive names no one here: the space is no one's until an admin says who is in it"}
}

// refuse: name, a space's file of the archive that can't be read (why)
// and may say that its space is closed or deleted for good.
func (f *spaceFiles) refuse(name string, why any) {
	f.refused = append(f.refused, fmt.Sprintf("the file %s of the archive can't be read (%v)", people.SpaceFileName(name), why))
}

// refuseFolder: refuse, for the folder of the archive's spaces' files
// ("") or a user's in it, which can't be listed: which spaces are closed or
// deleted for good, and who is in any, isn't known.
func (f *spaceFiles) refuseFolder(folder string, why error) {
	f.refused = append(f.refused, fmt.Sprintf("the folder %s of the archive can't be listed (%v)", strings.TrimSuffix(people.SpaceFileName(folder), "/"), why))
}

// refusedOrCounted: whether in, read of the file name, is refused (Untold); a
// closed space's counted.
func (f *spaceFiles) refusedOrCounted(name string, in spaces.ImportedFile) bool {
	if in.Untold {
		f.refuse(name, in.Why)
	}
	if in.Closed {
		f.closed++
	}
	return in.Untold
}

// readPrivate reads the private spaces' files of the folder (an archive's
// .zone/spaces/<folder>, unpacked, so a folder of plain files), each made
// anew (ImportedPrivateSpaceFile): only one for a user of the imported
// settings, of a name a private space has, that can be read, its title
// and whether it is closed; any other is left out and said, one of such a
// user that may say it is closed refused (refuse). A folder that isn't
// one of a user's private spaces' files was not unpacked.
func (f *spaceFiles) readPrivate(dir, folder string, s *wiki.Settings) {
	entries, err := os.ReadDir(filepath.Join(dir, folder))
	if err != nil {
		f.refuseFolder(folder, err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, folder, e.Name()))
		if err != nil {
			f.refuse(folder+"/"+e.Name(), err)
			continue
		}
		in := spaces.ImportedPrivateSpaceFile(folder, e.Name(), string(raw), s)
		switch {
		case f.refusedOrCounted(folder+"/"+e.Name(), in):
		case in.Why != "":
			f.left = append(f.left, fmt.Sprintf("the private space file %s/%s (%s)", folder, e.Name(), in.Why))
		case in.Text != "": // a personal space's file without a title says nothing
			f.private[folder+"/"+e.Name()] = in.Text
		}
	}
}

// write puts the spaces' files, the private spaces' and their log into
// the wiki at dir, each for its owner alone.
func (f spaceFiles) write(dir string) error {
	for _, files := range []map[string]string{f.files, f.private, f.shut} {
		for name, text := range files {
			if err := atomicfile.WriteDurable(filepath.Join(dir, people.StateDirName, spaces.SpaceFilesFolder, filepath.FromSlash(name)), text, 0o600); err != nil {
				return err
			}
		}
	}
	if f.log == "" {
		return nil
	}
	return atomicfile.WriteDurable(filepath.Join(dir, people.StateDirName, spaces.SpacesLogFile), f.log, 0o600)
}

// exportLastChange copies the last-change table (.zone/last-change/, a
// file a store, which Zonewiki 0.9's change to format 4 wrote: who
// changed each page before it)
// into the clone an export writes, each file for the owner alone. None
// there is nothing left out; a file or folder that can't be read, or is a
// link or anything else, stops the export, as a space's file does: nothing
// is left out without a word.
func exportLastChange(wk *wiki.Wiki, clone string) error {
	dir := wk.Store.StatePath(history.LastChangeDir)
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	to := filepath.Join(clone, people.StateDirName, history.LastChangeDir)
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is a link or no plain file, and the archive would be without who changed the pages before Zonewiki 0.9: "+
				"put what it leads to in its place, then export again", path.Join(people.StateDirName, history.LastChangeDir, filepath.ToSlash(rel)))
		}
		if !strings.HasSuffix(d.Name(), ".json") {
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return atomicfile.WriteOwnerOnly(filepath.Join(to, rel), string(raw))
	})
}
