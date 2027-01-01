// A space's file (docs/spec/users.md, A space's member list;
// docs/spec/deployment.md, What is in .zone/): .zone/spaces/<name> holds
// the member list and the title of the space whose folder is
// <name>/, out of git with the settings file, and .zone/spaces.log
// a line for each change Zonewiki makes to one. A small INI of key = value
// lines, no sections (package settingsfile):
//
//	title = Recipes
//	members = @family:writes, bob:writes, anna:owns
//
// This file reads and keeps the files: what each says (Space), and the
// lookups made of them when one changes (spaceBook), which the settings in
// effect carry (Settings.Spaces), so a change is taken up once
// (the wiki's TakeSpaces) and no request reads a file or walks the spaces.
// Who an entry takes in, and as what, is membership.go's; a file is written
// under the wiki's lock (internal/access/spacefile.go).
//
// The closed default holds at every step: a folder in spaces/ with no file
// is no one's, a file that can't be read leaves its space no one's and an
// entry that can't be read is left out alone; each is said in the log, and
// none stops a start or opens anything.

package people

import (
	"bufio"
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
)

// SpaceFilesDir: the folder in Zonewiki's folder that holds the spaces'
// files, one a space, by the space's name (StatePath).
const SpaceFilesDir = "spaces"

// MainSpaceTitle: what the main space is called where its file sets no
// title.
const MainSpaceTitle = "Wiki"

// homeSpaceTitle: what a user's personal space is called where its file sets
// no title, there is none, or it can't be read (DefaultPrivateTitle).
const homeSpaceTitle = "Private"

// SpacesLogName: the file in Zonewiki's folder that has a line for each
// change of a space's file (SpaceLogLine).
const SpacesLogName = "spaces.log"

// SpaceRole: what an entry of a space's member list lets those it takes in
// do there: read, write, or also say who is in it (own). The zero value is
// no role.
type SpaceRole int

// The roles, lowest first, so the highest of several is their max.
const (
	SpaceReads SpaceRole = iota + 1
	SpaceWrites
	SpaceOwns
)

// String: the role as a file writes it ("writes"); "" for no role.
func (r SpaceRole) String() string {
	switch r {
	case SpaceReads:
		return "reads"
	case SpaceWrites:
		return "writes"
	case SpaceOwns:
		return "owns"
	}
	return ""
}

// SpaceEntry: one entry of a space's member list, as its file writes it:
// whom it names ("alice", "@dev", "everyone", "admins") and the role.
type SpaceEntry struct {
	Who  string
	Role SpaceRole
}

// String: the entry as a file writes it, its role always said
// ("@dev:writes").
func (e SpaceEntry) String() string { return e.Who + ":" + e.Role.String() }

// ParseSpaceEntry: the entry a file's word writes ("@dev:owns", "bob",
// writes when no role is said), its name in small letters; ok false for
// what is no entry: no user's name, no group's (@everyone, @admins), no
// role Zonewiki knows, everyone:owns (everyone never owns), a space inside
// it. Whether a user or a group of the name is there is not asked: an
// entry that names no one takes in no one.
func ParseSpaceEntry(word string) (SpaceEntry, bool) {
	who, role, hasRole := strings.Cut(word, ":")
	e := SpaceEntry{Who: strings.ToLower(who), Role: SpaceWrites}
	if hasRole {
		switch strings.ToLower(role) {
		case "reads":
			e.Role = SpaceReads
		case "writes":
		case "owns":
			e.Role = SpaceOwns
		default:
			return SpaceEntry{}, false
		}
	}
	group, isGroup := strings.CutPrefix(e.Who, "@")
	switch {
	case e.Who == place.EveryoneEntry:
		return e, e.Role != SpaceOwns
	case e.Who == place.AdminsEntry:
		return e, true
	case isGroup:
		return e, place.GroupNameRE.MatchString(group) && !NoGroupsName(group) && group != place.AdminsEntry
	}
	return e, place.UserNameRE.MatchString(e.Who)
}

// Space: a space's file as Zonewiki read it.
type Space struct {
	Name    string       // the space's name, its folder's in spaces/
	Title   string       // what it is called on the screen: the file's title, else its name
	Entries []SpaceEntry // the entries that take people in, as the file has them
	// Unread: the entries that can't be read, as written (ParseSpaceEntry
	// says none of them, or one has a space inside it): each is left out
	// alone, and takes in no one.
	Unread []string
	// Archived, Listed, Ended: what the file's archived, listed and ended
	// say. An archived space is read alone by its members, its owners
	// managing it (ListOf, the one place it is acted on but Manage and
	// Spaces); a listed space's name, title and owners are shown to every
	// user (ListedSpaces); an
	// ended space is closed, no one in it until it is reopened (MembershipIn),
	// its file keeping its name taken.
	// Of a private space's file its ended alone is read (ReadPrivateSpace),
	// of a personal space's none.
	Archived, Listed, Ended bool
	// Erased: the file's ended says erased: the space was deleted for good
	// and its file alone is left, a tombstone that keeps its name taken.
	// Nothing else in it is read, and no door is told of it (access's Space).
	Erased bool
	// MayBeErased: Broken, and it can't be told that the file is no
	// tombstone, which keeps its name taken: no text could be read, or the
	// text may be one's (mayBeErased). The one answer to it: an export and
	// an import ask this.
	MayBeErased bool
	// Broken: why the file can't be read, "" when it can: a space whose
	// file can't be read is no one's, whatever the file says. A user may be
	// told it, so it never has the server's path (atomicfile.WithoutPath).
	Broken string
}

// SpaceKeys: what a space's file may set; any other key makes it a file
// that can't be read, so one from a later Zonewiki is never misread.
var SpaceKeys = settingsfile.Keys{Top: []string{"title", "members", "archived", "listed", "ended", spaceListsKey},
	UserName: noNameRE, GroupName: noNameRE}

// noNameRE: a name nothing matches, so a section in a space's file is an
// error of the file.
var noNameRE = regexp.MustCompile(`$.`)

// SpaceFileName: the space's file as a message names it, relative to the
// wiki (.zone/spaces/dev).
func SpaceFileName(name string) string { return StateDirName + "/" + SpaceFilesDir + "/" + name }

// ReadSpace: the space name as the file at path says it; what can't be read
// is said in Broken and Unread, an error of the disk whole in the log.
func ReadSpace(path, name string) Space {
	sp, err := readSpace(path, name)
	if err != nil {
		oplog.Logf("%s can't be read (%v)", SpaceFileName(name), err)
	}
	return sp
}

// readSpace: ReadSpace, nothing logged: err is why the file couldn't be
// read, whole, where Broken says it without the server's path.
func readSpace(path, name string) (sp Space, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Space{Name: name, Title: DefaultTitle(name), Broken: atomicfile.WithoutPath(err).Error(), MayBeErased: true}, err
	}
	return ParseSpace(name, string(b)), nil
}

// MsgSpaceFileEmpty: why an empty space's file can't be read: Zonewiki
// never writes one (an emptied list says members =), so it is a write cut
// off, or a file made by hand, whose list is no one's.
const MsgSpaceFileEmpty = "it is empty, as a write of it cut off leaves it"

// MsgSpaceNoFile: why what lies at a space's file's name isn't read.
const MsgSpaceNoFile = "it is a link, a folder or a device, not a file: put the file itself there"

// blank: a space's file's text says nothing: only blanks, a byte order mark
// before them or not.
func blank(text string) bool { return strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")) == "" }

// SpaceFileEmpty: the file at path is empty (spaces aside); an error where
// it can't be read, one that isn't there too.
func SpaceFileEmpty(path string) (bool, error) {
	b, err := os.ReadFile(path)
	return err == nil && strings.TrimSpace(string(b)) == "", err
}

// ParseSpace: the space name as a file's text says it; what can't be read
// is said in Broken and Unread.
func ParseSpace(name, text string) Space {
	sp := Space{Name: name, Title: DefaultTitle(name)}
	if blank(text) {
		sp.Broken, sp.MayBeErased = MsgSpaceFileEmpty, mayBeErased(name, text)
		return sp
	}
	f, err := settingsfile.Parse(SpaceFileName(name), text, SpaceKeys)
	if err != nil {
		return sp.unread(text, err)
	}
	bare := sp // its name, whatever else it says
	if t := strings.TrimSpace(f.Top["title"].Value); t != "" {
		sp.Title = t
	}
	if strings.EqualFold(f.Top["ended"].Value, EndedErased) && name != place.MainSpaceFile {
		bare.Ended, bare.Erased = true, true
		return bare
	}
	for _, k := range []struct {
		key string
		at  *bool
	}{{"archived", &sp.Archived}, {"listed", &sp.Listed}, {"ended", &sp.Ended}} {
		if *k.at, err = yesOrNo(f, SpaceFileName(name), k.key); err != nil {
			return bare.unread(text, err)
		}
	}
	sp.Entries, sp.Unread = parseMembers(f.Top["members"].Value)
	// The main space never ends and is never listed, whatever its file says.
	sp.Ended, sp.Listed = sp.Ended && name != place.MainSpaceFile, sp.Listed && name != place.MainSpaceFile
	return sp
}

// unread: sp, of the text of its file that can't be read, for err: Broken,
// and whether it may be a tombstone.
func (sp Space) unread(text string, err error) Space {
	sp.Broken, sp.MayBeErased = err.Error(), mayBeErased(sp.Name, text)
	if sp.MayBeErased {
		// The file and the line alone (settingsfile.LineError): its words
		// may be a deleted space's.
		line, _, _ := strings.Cut(sp.Broken, ": ")
		sp.Broken = line + " can't be read"
	}
	return sp
}

// spaceListsKey: the key of a line 0.10.0 writes into a tombstone, a
// setting a space's file may have that nothing reads, whatever its value:
// an unknown one would make the file one that can't be read.
const spaceListsKey = "lists"

// EndedSaid: the text of a space's file has a line of the key ended,
// however else it reads: one that can't be read may say that its space is
// closed or deleted for good.
func EndedSaid(text string) bool { return endedLineRE.MatchString(text) }

// endedLineRE: a line that sets ended, a misspelled one too.
var endedLineRE = regexp.MustCompile(`(?im)^[^\n=:#]*\bended`)

// mayBeErased: the text of the space name's file, which can't be read, may
// be a tombstone's (Space.MayBeErased): it has a line of ended, or damage
// left it empty or no text. The main space has no tombstone, so what
// damage leaves of its file is none; a line of ended there counts, as in
// any file an import refuses.
func mayBeErased(name, text string) bool {
	return EndedSaid(text) || name != place.MainSpaceFile && notText(text)
}

// notText: text, a space's file's that can't be read, is what damage
// leaves, not a file with a line wrong in it: a NUL or no UTF-8 in it
// (UTF-16), or no line that is key = value (cut off, empty).
func notText(text string) bool {
	return strings.Contains(text, "\x00") || !utf8.ValidString(text) || !settingLineRE.MatchString(text)
}

// settingLineRE: a line that is key = value, whatever the key.
var settingLineRE = regexp.MustCompile(`(?m)^[^\n=#]*[^\s=#][^\n=#]*=`)

// yesOrNo: what the key of the space's file f, named file, says, false
// where it isn't there; an error for any other word, and for an ended
// without a value: Zonewiki writes none (open again, the line is gone), so
// a write was cut off there and the space may be closed or deleted for
// good. The main space never ends, so its file is read as ever.
func yesOrNo(f *settingsfile.File, file, key string) (bool, error) {
	v, there := f.Top[key]
	if Truthy(v.Value) {
		return true, nil
	}
	cut := there && v.Value == "" && key == "ended" && file != SpaceFileName(place.MainSpaceFile)
	if cut || !slices.Contains([]string{"", "0", "false", "no"}, strings.ToLower(v.Value)) {
		return false, settingsfile.LineError(file, v.Line, "%s = %s isn't yes or no.", key, v.Value)
	}
	return false, nil
}

// EndedErased: what a made space's file's ended says of a space deleted
// for good (Space.Erased); a private space's file saying it can't be read.
const EndedErased = "erased"

// DefaultTitle: what the space name is called where its file sets no
// title: its name, the main space Wiki.
func DefaultTitle(name string) string {
	if name == place.MainSpaceFile {
		return MainSpaceTitle
	}
	return name
}

// parseMembers: the entries a members value writes, commas between them
// (ParseSpaceEntry), and those that can't be read, as written. A space inside an entry ("bob : reads") makes it one that
// can't be read: it is never read as two.
func parseMembers(value string) (entries []SpaceEntry, unread []string) {
	for _, w := range strings.Split(value, ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		e, ok := ParseSpaceEntry(w)
		if !ok || strings.ContainsFunc(w, func(r rune) bool { return r <= ' ' }) {
			unread = append(unread, w)
			continue
		}
		entries = append(entries, e)
	}
	return entries, unread
}

// spaceBook: every space's file as read, and the lookups made of them, for
// the settings to carry (Settings.spaces): made when a file changes, read
// by every request, never changed. Which spaces a user is in takes their
// name, their groups and whether they are an admin: the words everyone and
// admins stay words here, no list is spread out to its people.
type spaceBook struct {
	kept     map[string]*keptSpace // by the space's name
	byUser   map[string][]string   // a user's name → the spaces whose list names them, A–Z
	byGroup  map[string][]string   // a group → the spaces whose list names it, A–Z
	everyone []string              // the spaces whose list has everyone, A–Z
	admins   []string              // the spaces whose list has admins, A–Z
	main     *keptSpace            // the main space's file, nil when there is none: then it is no one's
	// private: a user's name → their private spaces' files by the space's
	// name (.zone/spaces/~<user>/<name>, PrivateSpace), one that can't be
	// read among them, kept to see it change.
	private map[string]map[string]*keptSpace
	// homes: a user's name → their personal space's file
	// (.zone/spaces/~<user>/home), one that can't be read too. Apart from
	// private, whose readers decide by a file who sees, lists and stores what:
	// this one says a title alone (HomeTitle), the space is its user's by the
	// settings.
	homes  map[string]*keptSpace
	unread unlisted // whose private spaces' files can't be listed (PrivateUnread)
	// going: the places whose deletion for good is certain, each by its
	// open intent's id, which no one sees (MembersIn, PrivateSpace); the
	// store fills it (its WithSpacesOf).
	going map[place.Place]string
	stamp string // key's answer, made with the book (stampOf)
}

// unlisted: whose private spaces' files can't be listed, so that their
// folders name no list (PrivateUnread): every user's while the spaces'
// folder itself can't be (all), else the users whose ~<user> can't be,
// or is there but no folder (a link);
// and the made spaces, and the main space (its file's name), whose file
// can't be looked at or is none (a link, a folder), by why (spaces): no
// one's but named all the same (Settings.Names) and said (Unreadable).
type unlisted struct {
	all    bool
	users  map[string]bool
	spaces map[string]string
}

// keptSpace: a space's file as read, the file as it was then (to see it
// change), and its member list as membership.go asks it.
type keptSpace struct {
	Space
	stat os.FileInfo // nil: a private space's file that couldn't be looked at
	list MemberList
}

// statKey: the file's time, size and mode, for stampOf.
func (k *keptSpace) statKey() string {
	if k.stat == nil {
		return "unseen"
	}
	return fmt.Sprintf("%d %d %d", k.stat.ModTime().UnixNano(), k.stat.Size(), k.stat.Mode())
}

// ListSpaceFiles: the entries of the spaces' files' folder dir, A–Z; none
// and no error where there is no such folder. One that can't be listed is
// an error, and so is a link that leads nowhere (a disk not mounted), in an
// error that isn't fs.ErrNotExist: the files are away, not gone, and whom
// they name can't be told.
func ListSpaceFiles(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		return entries, err
	}
	if _, lerr := os.Lstat(dir); errors.Is(lerr, fs.ErrNotExist) {
		return nil, nil
	} else if lerr != nil {
		return nil, lerr
	}
	return nil, fmt.Errorf("it is a link that leads nowhere: %v", err) // %v: no "not there"
}

// LoadSpaceBook: the spaces' files in dir, read anew where a file is new or
// changed since old (nil: all of them), the rest taken from old; old itself
// when nothing changed. Which places are going the caller adds (WithGoing).
// A file Zonewiki can't read, and an entry it can't,
// is said in the log when it is read; the main space's file (main) is
// kept apart from the made spaces' (spaceBook.main), and a file whose name
// is no space's (a temporary file of a write, a name with a capital) is no
// space's file. The folder of a user's private spaces' files, ~<user>, is
// none either: its files are read apart (loadPrivate). Where dir can't be
// listed (ListSpaceFiles) the book says so (unread.all), never that there
// are no spaces, and the log once while it stays so (old).
func LoadSpaceBook(dir string, old *spaceBook) *spaceBook {
	entries, err := ListSpaceFiles(dir)
	if err != nil && !old.saidUnlisted("") {
		oplog.Logf("%s/%s can't be read (%v): every made space is no one's until it can", StateDirName, SpaceFilesDir, err)
	}
	b := &spaceBook{kept: map[string]*keptSpace{}, unread: unlisted{all: err != nil, spaces: map[string]string{}}}
	same := old != nil
	for _, e := range entries {
		name := e.Name()
		st, ok := b.spaceFileInfo(e, old)
		if !ok {
			continue
		}
		was := old.Space(name)
		if name == place.MainSpaceFile && old != nil {
			was = old.main
		}
		k := was
		if was == nil || fileChanged(was.stat, st) {
			same = false
			sp, err := readSpace(filepath.Join(dir, name), name)
			logUnread(sp, err)
			k = &keptSpace{Space: sp, stat: st, list: ListOf(sp)}
		}
		if name == place.MainSpaceFile {
			b.main = k
		} else {
			b.kept[name] = k
		}
	}
	same = b.loadPrivate(dir, entries, old, same)
	if same && len(b.kept) == len(old.kept) && b.main == old.MainKept() && maps.Equal(b.unread.spaces, old.unread.spaces) {
		return old
	}
	b.index()
	b.stamp = b.stampOf()
	return b
}

// WithGoing: b with the places going (their deletion for good certain, by
// its intent's id) no one's; b itself where it has the same. b is left as
// it is.
func (b *spaceBook) WithGoing(going map[place.Place]string) *spaceBook {
	if maps.Equal(b.going, going) {
		return b
	}
	c := *b
	c.going = going
	c.stamp = c.stampOf()
	return &c
}

// Going: the places b has as going (WithGoing), by their intents' ids; none
// for no book. Read, never changed.
func (b *spaceBook) Going() map[place.Place]string {
	if b == nil {
		return nil
	}
	return b.going
}

// goes: the deletion for good of p is certain (WithGoing).
func (b *spaceBook) goes(p place.Place) bool {
	_, going := b.Going()[p]
	return going
}

// saidUnlisted: whether the log has the line of user's folder of private
// spaces' files that can't be listed, or of the spaces' files' folder
// itself (user ""), since b, the book before, had it so too.
func (b *spaceBook) saidUnlisted(user string) bool {
	if b == nil {
		return false
	}
	return user == "" && b.unread.all || b.unread.users[user]
}

// spaceFileInfo: the file of the entry e of the spaces' files' folder,
// and whether it is a space's (a made space's name or the main space's
// file, a regular file). One that is there but can't be looked at, or is
// no regular file (a link, not followed; a folder), is kept in
// b.unread.spaces and said in the log, once while it stays so (old): no
// one's, yet a space the settings name (Names), so its paths fail closed.
func (b *spaceBook) spaceFileInfo(e fs.DirEntry, old *spaceBook) (fs.FileInfo, bool) {
	name := e.Name()
	if !place.SpaceName(name) && name != place.MainSpaceFile {
		return nil, false
	}
	st, err := e.Info()
	why, whole := MsgSpaceNoFile, errors.New(MsgSpaceNoFile) // whole: the log's, with the path
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false
	case err != nil:
		why, whole = atomicfile.WithoutPath(err).Error(), err
	case st.Mode().IsRegular():
		return st, true
	}
	b.unread.spaces[name] = why
	if old == nil || old.unread.spaces[name] != why {
		oplog.Logf("%s can't be read (%v): the space %s is no one's until it can", SpaceFileName(name), whole, name)
	}
	return nil, false
}

// loadPrivate: the users' private spaces' files into b, from the folders
// ~<user> among dir's entries (its name a user's name as written; whether
// the user is there is PlaceOf's), each file read anew where it is new or
// changed since old, else taken from old; same, false where any is new,
// changed or gone. A file that can't be read or looked at, or is no file
// (a link), is said in the log and kept, so it is said once, and makes no
// private space (PrivateSpace); a folder that can't be read, or is none (a
// link, a file), makes none of its files one, is said in the log once
// while it stays so, and is kept unread (b.unread), as same compares:
// never as no files there. The personal space's file, home, is kept apart
// (b.homes). What a file says is ReadPrivateSpace's.
func (b *spaceBook) loadPrivate(dir string, entries []os.DirEntry, old *spaceBook, same bool) bool {
	b.private, b.homes = map[string]map[string]*keptSpace{}, map[string]*keptSpace{}
	b.unread.users = map[string]bool{}
	for _, e := range entries {
		user, mine := strings.CutPrefix(e.Name(), place.UserMark)
		if !mine || !place.UserNameRE.MatchString(user) {
			continue
		}
		var files []os.DirEntry
		err := errNoFolder
		if e.IsDir() {
			files, err = os.ReadDir(filepath.Join(dir, e.Name()))
		}
		if err != nil {
			if !old.saidUnlisted(user) {
				oplog.Logf("%s/%s/%s can't be read (%v): those private spaces are no one's until it can", StateDirName, SpaceFilesDir, e.Name(), err)
			}
			b.unread.users[user] = true
			continue
		}
		kept := map[string]*keptSpace{}
		for _, f := range files {
			name := f.Name()
			st, err := f.Info() // nil where it is there but can't be looked at: Broken
			if !place.PrivateSpaceName(name) || errors.Is(err, fs.ErrNotExist) {
				continue // no private space's name, or gone since the listing
			}
			k := old.privateFile(user, name)
			if k == nil || fileChanged(k.stat, st) {
				same = false
				k = keepPrivate(ReadPrivateSpace(filepath.Join(dir, e.Name(), name), user, name), st, err)
			}
			kept[name] = k
		}
		b.keepFiles(user, kept)
	}
	return same && b.privateCount() == old.privateCount() &&
		b.unread.all == old.unread.all && maps.Equal(b.unread.users, old.unread.users)
}

// keepFiles: user's private spaces' files kept, by the space's name, into b,
// the personal space's apart from the others' (homes).
func (b *spaceBook) keepFiles(user string, kept map[string]*keptSpace) {
	if home := kept[place.HomeSpaceName]; home != nil {
		b.homes[user] = home
		delete(kept, place.HomeSpaceName)
	}
	b.private[user] = kept
}

// keepPrivate: the private space's file read as sp, kept with st, what
// looking at it said before; where it couldn't be looked at (err, st nil)
// it is Broken whatever was read since: kept without a stat an answer
// would stay for as long as the file can't be looked at.
func keepPrivate(sp Space, st fs.FileInfo, err error) *keptSpace {
	if st == nil && sp.Broken == "" {
		sp = Space{Name: sp.Name, Title: DefaultPrivateTitle(sp.Name), Broken: atomicfile.WithoutPath(err).Error()}
	}
	return &keptSpace{Space: sp, stat: st}
}

// errNoFolder: why a ~<user> that is a link or a file lists no files.
var errNoFolder = errors.New("it is a link or a file, not a folder")

// fileChanged: the file st says isn't the one was said as it was read:
// another file, another time, size or mode (chmod makes one that can't
// be read, and back, without touching its time). Nil is a file that
// couldn't be looked at: the same while it still can't.
func fileChanged(was, st os.FileInfo) bool {
	if was == nil || st == nil {
		return was != st
	}
	return !os.SameFile(was, st) || !was.ModTime().Equal(st.ModTime()) || was.Size() != st.Size() || was.Mode() != st.Mode()
}

// ReadPrivateSpace: the private space name of user as its file at path
// says it: its title, the name where it has none or one with a control or
// direction character, and whether it is closed (Ended: ended = yes, its
// pages and lists then no one's, PrivateSpace); every other key a space's
// file knows is read as nothing. One that can't be read as a space's file
// (a key no space's file has, a section, an empty file, an ended that is
// neither yes nor no), can't be looked at or is no regular file (a link,
// not followed; a folder) is Broken, said in the log. The personal space's,
// home, says its title alone (ParsePrivateSpace).
func ReadPrivateSpace(path, user, name string) Space {
	sp := Space{Name: name, Title: DefaultPrivateTitle(name)}
	var b []byte
	st, err := os.Lstat(path)
	regular := err == nil && st.Mode().IsRegular()
	if regular {
		b, err = os.ReadFile(path)
	}
	switch {
	case err != nil:
		sp.Broken = atomicfile.WithoutPath(err).Error()
	case !regular:
		sp.Broken = MsgSpaceNoFile
	default:
		sp = ParsePrivateSpace(user, name, string(b))
	}
	if sp.Broken != "" {
		logPrivateUnread(privateSpaceFileName(user, name), name, sp.Broken, err)
	}
	return sp
}

// logPrivateUnread: the private space name's file can't be read, in the
// log: for err, the disk's, whole, else for broken.
func logPrivateUnread(file, name, broken string, err error) {
	means := "the private space is no one's until it can"
	if name == place.HomeSpaceName {
		means = "the personal space stays its user's, called " + homeSpaceTitle + " until it can"
	}
	oplog.Logf("%s can't be read (%v): %s", file, cmp.Or(err, errors.New(broken)), means)
}

// DefaultPrivateTitle: what a private space is called where its file sets
// no title: its name, the personal space (home) Private.
func DefaultPrivateTitle(name string) string {
	if name == place.HomeSpaceName {
		return homeSpaceTitle
	}
	return name
}

// ParsePrivateSpace: the private space name of user as its file's text
// says it (ReadPrivateSpace), nothing logged: an import's too, so that
// it reads a file as the wiki it makes would. Of the personal space's,
// home, the title alone is read: an empty one is no write cut off but a
// file that sets none, and its ended is passed over, as that space is never
// closed. Its Broken names a line by its number alone: the line's words may
// be the title, and the log and an import say what is Broken.
func ParsePrivateSpace(user, name, text string) Space {
	file, sp := privateSpaceFileName(user, name), Space{Name: name, Title: DefaultPrivateTitle(name)}
	home := name == place.HomeSpaceName
	if blank(text) {
		if !home {
			sp.Broken = MsgSpaceFileEmpty
		}
		return sp
	}
	f, err := settingsfile.Parse(file, text, SpaceKeys)
	if err == nil && !home {
		sp.Ended, err = yesOrNo(f, file, "ended")
	}
	if err != nil {
		sp.Broken = err.Error()
		if home {
			sp.Broken, _, _ = strings.Cut(sp.Broken, ": ") // settingsfile.LineError
		}
	} else if t := strings.TrimSpace(f.Top["title"].Value); t != "" && !SpaceTitleBad(t) {
		sp.Title = t
	}
	return sp
}

// privateSpaceFileName: SpaceFileName of user's private space name.
func privateSpaceFileName(user, name string) string {
	return SpaceFileName(place.UserMark + user + "/" + name)
}

// PrivateKept: the file of user's private space name as b keeps it, a
// closed one's and one that can't be read too; nil when there is none (or
// no book). What asks whether the name is used; whether the space is open
// is PrivateSpace's. None for home: the personal space's file says its
// title alone (HomeTitle).
func (b *spaceBook) PrivateKept(user, name string) *keptSpace {
	if b == nil {
		return nil
	}
	return b.private[user][name]
}

// privateFile: PrivateKept, the personal space's file for home: what
// loadPrivate asks whether a file is the one read before.
func (b *spaceBook) privateFile(user, name string) *keptSpace {
	if b != nil && name == place.HomeSpaceName {
		return b.homes[user]
	}
	return b.PrivateKept(user, name)
}

// HomeTitle: what user's personal space is called: its file's title, or
// Private where it sets none, can't be read or isn't there (or no book).
// Never whether the space is there or whose it is, which the settings say.
func (b *spaceBook) HomeTitle(user string) string {
	if k := b.privateFile(user, place.HomeSpaceName); k != nil && k.Broken == "" {
		return k.Title
	}
	return homeSpaceTitle
}

// HomeOwners: whose personal spaces' files b keeps, those that can't be read
// and those of users the settings no longer have too, sorted; none for no
// book. What must know that a title is kept (a removed user's deletion).
func (b *spaceBook) HomeOwners() []string {
	if b == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(b.homes))
}

// PrivateSpace: user has a private space name that is open, its file
// there, read and not closed (Ended), nor going (WithGoing): what makes
// ~/<user>/<name>/ a space (PlaceOf). By the names as the file's are written: PlaceOf folds a
// path's case first.
func (b *spaceBook) PrivateSpace(user, name string) bool {
	k := b.PrivateKept(user, name)
	return k != nil && k.Broken == "" && !k.Ended && !b.privateGoes(user, name)
}

// PrivateNames: the names of user's open private spaces (PrivateSpace),
// sorted; none for no book.
func (b *spaceBook) PrivateNames(user string) []string {
	return slices.DeleteFunc(b.PrivateKeptNames(user), func(name string) bool { return !b.PrivateSpace(user, name) })
}

// PrivateKeptNames: the names of user's private spaces whose file b keeps
// and can read, the closed ones too, sorted; none for no book. What must
// know of each space there is (the format), never who reads one.
func (b *spaceBook) PrivateKeptNames(user string) []string {
	var out []string
	if b != nil {
		for _, name := range slices.Sorted(maps.Keys(b.private[user])) {
			if b.private[user][name].Broken == "" {
				out = append(out, name)
			}
		}
	}
	return out
}

// PrivateOwners: whose private spaces' files b keeps, those of users the
// settings no longer have too, sorted; none for no book.
func (b *spaceBook) PrivateOwners() []string {
	if b == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(b.private))
}

// privateCount: how many private spaces' files b keeps, the personal
// spaces' and those that can't be read too; 0 for no book.
func (b *spaceBook) privateCount() int {
	n := 0
	if b != nil {
		n = len(b.homes)
		for _, kept := range b.private {
			n += len(kept)
		}
	}
	return n
}

// logUnread: what of sp can't be read, in the log; an error of the disk
// (err, readSpace's) whole.
func logUnread(sp Space, err error) {
	if sp.Broken != "" {
		ended := ""
		if sp.MayBeErased && sp.Name != place.MainSpaceFile {
			ended = ". A space's file says ended = yes of a closed space, ended = " + EndedErased + " of one deleted for good, whose folder is gone"
		}
		oplog.Logf("%s can't be read (%v): the space %s is no one's until it can%s", SpaceFileName(sp.Name), cmp.Or(err, errors.New(sp.Broken)), sp.Name, ended)
	}
	if len(sp.Unread) > 0 {
		oplog.Logf("%s: %s can't be read (no user's or group's name, a role Zonewiki doesn't know, everyone:owns, "+
			"a space inside it): each takes in no one", SpaceFileName(sp.Name), strings.Join(sp.Unread, ", "))
	}
}

// index: b's lookups, made of what it keeps.
func (b *spaceBook) index() {
	b.byUser, b.byGroup = map[string][]string{}, map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(b.kept)) {
		add := func(to []string) []string {
			if len(to) == 0 || to[len(to)-1] != name {
				to = append(to, name)
			}
			return to
		}
		for _, e := range b.kept[name].Entries {
			switch group, isGroup := strings.CutPrefix(e.Who, "@"); {
			case e.Who == place.EveryoneEntry:
				b.everyone = add(b.everyone)
			case e.Who == place.AdminsEntry:
				b.admins = add(b.admins)
			case isGroup:
				b.byGroup[group] = add(b.byGroup[group])
			default:
				b.byUser[e.Who] = add(b.byUser[e.Who])
			}
		}
	}
}

// Space: the space name as b keeps it; nil when there is no file of that
// name (or no book).
func (b *spaceBook) Space(name string) *keptSpace {
	if b == nil {
		return nil
	}
	return b.kept[name]
}

// SpacesNaming: the spaces whose list could take in the user name, A–Z:
// those naming them, those naming one of groups (theirs), those with
// everyone where they are a user of the wiki (user), and those with admins
// where they are an admin. Who of those are in it is membership.go's.
func (b *spaceBook) SpacesNaming(name string, groups []string, user, admin bool) []string {
	if b == nil {
		return nil
	}
	out := slices.Clone(b.byUser[name])
	for _, g := range groups {
		out = append(out, b.byGroup[g]...)
	}
	if user {
		out = append(out, b.everyone...)
	}
	if admin {
		out = append(out, b.admins...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// Key: the spaces' files as b read them, to tell another book from this
// one in a cache key (b.stamp, made with b: a call costs nothing however
// many files there are); "" for none.
func (b *spaceBook) Key() string {
	if b == nil {
		return ""
	}
	return b.stamp
}

// stampOf: a hash of the spaces' files as b read them, each its name,
// time, size and mode and what was read of it, and of the places going, so
// that a change that makes b another book makes another stamp.
func (b *spaceBook) stampOf() string {
	h := sha256.New()
	for _, k := range append([]*keptSpace{b.main}, b.ByName()...) {
		if k != nil {
			fmt.Fprintf(h, "%s %s %+v\x00", k.Name, k.statKey(), k.Space)
		}
	}
	for _, user := range slices.Sorted(maps.Keys(b.private)) {
		for _, name := range slices.Sorted(maps.Keys(b.private[user])) { // what is read of a private space's file: its title and whether it is closed
			k := b.private[user][name]
			fmt.Fprintf(h, "%s%s/%s %s %q %q %t\x00", place.UserMark, user, name, k.statKey(), k.Title, k.Broken, k.Ended)
		}
	}
	for _, user := range b.HomeOwners() {
		k := b.homes[user]
		fmt.Fprintf(h, "home %s %s %q %q\x00", user, k.statKey(), k.Title, k.Broken)
	}
	fmt.Fprintf(h, "unread %t %q %q\x00", b.unread.all, slices.Sorted(maps.Keys(b.unread.users)), slices.Sorted(maps.Keys(b.unread.spaces)))
	fmt.Fprintf(h, "going %v\x00", b.going)
	return hex.EncodeToString(h.Sum(nil))
}

// ByName: the made spaces' files b keeps, A–Z by the name.
func (b *spaceBook) ByName() []*keptSpace {
	var out []*keptSpace
	for _, n := range b.Names() {
		out = append(out, b.kept[n])
	}
	return out
}

// MainKept: the main space's file as b keeps it, nil when there is none
// (or no book).
func (b *spaceBook) MainKept() *keptSpace {
	if b == nil {
		return nil
	}
	return b.main
}

// OfGroup: the spaces whose list names the group, A–Z; none for no book.
func (b *spaceBook) OfGroup(group string) []string {
	if b == nil {
		return nil
	}
	return b.byGroup[group]
}

// Names: every made space b has a file of, A–Z.
func (b *spaceBook) Names() []string {
	if b == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(b.kept))
}

// SpaceTitleBad: title (trimmed) is no space's title: more than a line
// (a line break of those mdtext.HasLineBreak knows, NEL, U+2028 and U+2029
// among them: the title is its home page's first line), a character that
// changes the text around it in a menu, a crumb or a mail
// (oplog.TurnsText), or longer than noticeMax.
func SpaceTitleBad(title string) bool {
	return strings.ContainsFunc(title, func(r rune) bool { return oplog.TurnsText(r) || mdtext.LineBreak(r) }) || utf8.RuneCountInString(title) > noticeMax
}

// SpaceEdit: a change of a space's file as read (was), with its line in
// the log (editSpaceFile); its error is why nothing is written.
type SpaceEdit = func(f *settingsfile.File, was Space, line *SpaceLogLine) error

// SpaceLogLine: a line of .zone/spaces.log, one JSON object: when (UTC),
// who ("" for Zonewiki or the host), which space, the entries added, taken
// out (an entry that couldn't be read as written) and changed (with the
// role they have now), the title it was given, that it was ended or
// restored, a share link of it made or revoked; or
// the users who came into it and left it by a change of the settings, to
// a group its list names or to who is an admin (logPeopleMoved).
type SpaceLogLine struct {
	At       string   `json:"at"`
	By       string   `json:"by"`
	Space    string   `json:"space"`
	Added    []string `json:"added,omitempty"`
	Removed  []string `json:"removed,omitempty"`
	Changed  []string `json:"changed,omitempty"`
	Title    *string  `json:"title,omitempty"`
	Listed   *bool    `json:"listed,omitempty"`
	Ended    bool     `json:"ended,omitempty"`
	Archived *bool    `json:"archived,omitempty"` // archived (true) or unarchived (false)
	Restored bool     `json:"restored,omitempty"`
	Deleted  bool     `json:"deleted,omitempty"` // deleted for good
	CameIn   []string `json:"came_in,omitempty"`
	Left     []string `json:"left,omitempty"`
	Share    string   `json:"share,omitempty"`   // a share link made or revoked (ShareMade, ShareRevoked): never whose page, nor its address
	Renamed  string   `json:"renamed,omitempty"` // the name the space had before the --rename of Zonewiki 0.9's format gave it Space; nothing writes it now
}

// ShareMade, ShareRevoked: what a line's Share says was done with a share
// link of the space.
const (
	ShareMade    = "made"
	ShareRevoked = "revoked"
)

// SpacesLogMayName: the spaces' log (log) has a line of the space name's
// file, so there was one; true too where that can't be told: it can't be
// read to its end, or a line can't be read (one cut off, which the next
// change's line then goes on from).
func SpacesLogMayName(log io.Reader, name string) bool {
	sc := bufio.NewScanner(log)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l SpaceLogLine
		if len(bytes.TrimSpace(sc.Bytes())) > 0 && json.Unmarshal(sc.Bytes(), &l) != nil || l.Space == name {
			return true
		}
	}
	return sc.Err() != nil
}

// Diff: what the list now, entries, changes of was's.
func (l *SpaceLogLine) Diff(was Space, now []SpaceEntry) {
	old := map[string]SpaceRole{}
	for _, e := range was.Entries {
		old[e.Who] = max(old[e.Who], e.Role)
	}
	kept := map[string]bool{}
	for _, e := range now {
		kept[e.Who] = true
		switch r, ok := old[e.Who]; {
		case !ok:
			l.Added = append(l.Added, e.String())
		case r != e.Role:
			l.Changed = append(l.Changed, e.String())
		}
	}
	for _, e := range was.Entries {
		if !kept[e.Who] && !slices.Contains(l.Removed, e.Who) {
			l.Removed = append(l.Removed, e.Who)
		}
	}
	l.Removed = append(l.Removed, was.Unread...)
}

// NobodyIn: the space's file, which was read, lists no one and nothing that
// can't be read: the list "members =" is. Never so of a file that can't be
// read or is empty (Broken), nor of one that names only who isn't there any
// more, whose entries stand. Of a space without a file this can't be asked:
// the main space's is NobodyInMain's to tell.
func (sp Space) NobodyIn() bool {
	return sp.Broken == "" && len(sp.Entries) == 0 && len(sp.Unread) == 0
}

// NobodyInMain: nobody is in the main space, and its file says so: the state
// an admin ends by adding somebody, not a fault. The one answer to it for
// every door; false where the file is missing, empty or unreadable, which
// takes in no one either but is to be mended. It doesn't say that somebody
// chose it: an import and the last entry taken out leave the same.
func (s *Settings) NobodyInMain() bool {
	k := s.Spaces().MainKept()
	return k != nil && k.NobodyIn()
}

// MainFirstList: the main space's first list: every user writes, the
// admins own. A fresh slice each time, so no caller can change it for the
// next.
func MainFirstList() []SpaceEntry {
	return []SpaceEntry{{place.EveryoneEntry, SpaceWrites}, {place.AdminsEntry, SpaceOwns}}
}

// SpacesChange: the spaces whose files changed between two books, for the
// log ("dev, recipes"), "a private space's file" where only those did.
func SpacesChange(old, now *spaceBook) string {
	var names []string
	switch {
	case now.MainKept() != old.MainKept() && now.MainKept() == nil:
		names = append(names, place.MainSpaceFile+" (gone)")
	case now.MainKept() != old.MainKept():
		names = append(names, place.MainSpaceFile)
	}
	for _, n := range now.Names() {
		if old.Space(n) != now.Space(n) {
			names = append(names, n)
		}
	}
	for _, n := range old.Names() {
		if now.Space(n) == nil {
			names = append(names, n+" (gone)")
		}
	}
	if len(names) == 0 && !maps.Equal(old.Going(), now.Going()) {
		names = append(names, "a space being deleted for good")
	}
	if len(names) == 0 { // the books differ, so a private space's file did: named to no one, its user's alone
		names = append(names, "a private space's file")
	}
	return strings.Join(names, ", ")
}
