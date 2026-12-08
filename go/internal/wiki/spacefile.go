// A space's file (docs/spec/users.md, A space's member list;
// docs/spec/deployment.md, What is in .zone/): .zone/spaces/<name> holds
// the member list and the title of the space whose folder is
// spaces/<name>/, out of git with the settings file, and .zone/spaces.log
// a line for each change Zonewiki makes to one. A small INI of key = value
// lines, no sections (package settingsfile):
//
//	title = Recipes
//	members = @family:writes, bob:writes, anna:owns
//
// This file reads, writes and keeps the files: what each says (Space), and
// the lookups made of them when one changes (spaceBook), which the
// settings in effect carry (Settings.spaces), so a change is taken up
// between requests (takeSpaces) and no request reads a file or walks the
// spaces. Who an entry takes in, and as what, is membership.go's.
//
// The closed default holds at every step: a folder in spaces/ with no file
// is no one's, a file that can't be read leaves its space no one's and an
// entry that can't be read is left out alone; each is said in the log, and
// none stops a start or opens anything.

package wiki

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	"zonewiki/internal/settingsfile"
)

// spaceFilesDir: the folder in Zonewiki's folder that holds the spaces'
// files, one a space, by the space's name (StatePath).
const spaceFilesDir = "spaces"

// mainSpaceTitle: what the main space is called where its file sets no
// title.
const mainSpaceTitle = "Wiki"

// spacesLogName: the file in Zonewiki's folder that has a line for each
// change of a space's file (spaceLogLine).
const spacesLogName = "spaces.log"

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
	case e.Who == everyoneEntry:
		return e, e.Role != SpaceOwns
	case e.Who == adminsEntry:
		return e, true
	case isGroup:
		return e, GroupNameRE.MatchString(group) && !NoGroupsName(group) && group != adminsEntry
	}
	return e, UserNameRE.MatchString(e.Who)
}

// everyoneEntry, adminsEntry: the two words an entry may be besides a name:
// every user of the wiki, whoever has the admin role.
const (
	everyoneEntry = "everyone"
	adminsEntry   = "admins"
)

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
	// managing it (listOf, the one place it is acted on but Manage and
	// Spaces); a listed space's name, title and owners are shown to every
	// user (ListedSpaces); an
	// ended space is closed, its list read by its members alone (listOf),
	// its file keeping its name taken.
	Archived, Listed, Ended bool
	// EndedPrivate: the file's ended says private: Make private ended it
	// (MakePrivateOp), and it is never restored nor changed, its list
	// staying its owner alone, its name taken for everyone, for good.
	EndedPrivate bool
	// Broken: why the file can't be read, "" when it can: a space whose
	// file can't be read is no one's, whatever the file says.
	Broken string
}

// spaceKeys: what a space's file may set; any other key makes it a file
// that can't be read, so one from a later Zonewiki is never misread.
var spaceKeys = settingsfile.Keys{Top: []string{"title", "members", "archived", "listed", "ended"},
	UserName: noNameRE, GroupName: noNameRE}

// noNameRE: a name nothing matches, so a section in a space's file is an
// error of the file.
var noNameRE = regexp.MustCompile(`$.`)

// spaceFileName: the space's file as a message names it, relative to the
// wiki (.zone/spaces/dev).
func spaceFileName(name string) string { return StateDirName + "/" + spaceFilesDir + "/" + name }

// readSpace: the space name as the file at path says it; what can't be read
// is said in Broken and Unread.
func readSpace(path, name string) Space {
	b, err := os.ReadFile(path)
	if err != nil {
		return Space{Name: name, Title: defaultTitle(name), Broken: err.Error()}
	}
	if strings.TrimSpace(string(b)) == "" {
		return Space{Name: name, Title: defaultTitle(name), Broken: msgSpaceFileEmpty}
	}
	return parseSpace(name, string(b))
}

// msgSpaceFileEmpty: why an empty space's file can't be read: Zonewiki
// never writes one (an emptied list says members =), so it is a write cut
// off, or a file made by hand, whose list is no one's.
const msgSpaceFileEmpty = "it is empty, as a write of it cut off leaves it"

// spaceFileEmpty: the file at path is there and empty (spaces aside).
func spaceFileEmpty(path string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.TrimSpace(string(b)) == ""
}

// parseSpace: the space name as a file's text says it; what can't be read
// is said in Broken and Unread.
func parseSpace(name, text string) Space {
	sp := Space{Name: name, Title: defaultTitle(name)}
	f, err := settingsfile.Parse(spaceFileName(name), text, spaceKeys)
	if err != nil {
		sp.Broken = err.Error()
		return sp
	}
	if t := strings.TrimSpace(f.Top["title"].Value); t != "" {
		sp.Title = t
	}
	for _, k := range []struct {
		key string
		at  *bool
	}{{"archived", &sp.Archived}, {"listed", &sp.Listed}, {"ended", &sp.Ended}} {
		v := f.Top[k.key]
		if k.key == "ended" && strings.EqualFold(v.Value, endedPrivate) {
			sp.Ended, sp.EndedPrivate = true, true
			continue
		}
		if *k.at = Truthy(v.Value); !*k.at && !slices.Contains([]string{"", "0", "false", "no"}, strings.ToLower(v.Value)) {
			return Space{Name: name, Title: defaultTitle(name), Broken: settingsfile.LineError(spaceFileName(name), v.Line,
				"%s = %s isn't yes or no.", k.key, v.Value).Error()}
		}
	}
	sp.Entries, sp.Unread = parseMembers(f.Top["members"].Value)
	// The main space never ends and is never listed, whatever its file says.
	sp.Ended, sp.Listed = sp.Ended && name != mainSpaceFile, sp.Listed && name != mainSpaceFile
	sp.EndedPrivate = sp.EndedPrivate && sp.Ended
	return sp
}

// endedPrivate: what a space's file's ended says of a space Make private
// ended (Space.EndedPrivate); any other word but yes or no makes the file
// one that can't be read, which is restored by no one either.
const endedPrivate = "private"

// defaultTitle: what the space name is called where its file sets no
// title: its name, the main space Wiki.
func defaultTitle(name string) string {
	if name == mainSpaceFile {
		return mainSpaceTitle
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
	// name (.zone/spaces/~<user>/<name>, privateSpace), one that can't be
	// read among them, kept to see it change.
	private map[string]map[string]*keptSpace
	unread  unlisted // whose private spaces' files can't be listed (privateUnread)
	stamp   string   // key's answer, made with the book (stampOf)
}

// unlisted: whose private spaces' files can't be listed, so that their
// folders name no list (privateUnread): every user's while the spaces'
// folder itself can't be (all), else the users whose ~<user> can't be.
type unlisted struct {
	all   bool
	users map[string]bool
}

// keptSpace: a space's file as read, the file as it was then (to see it
// change), and its member list as membership.go asks it.
type keptSpace struct {
	Space
	stat os.FileInfo
	list memberList
}

// loadSpaceBook: the spaces' files in dir, read anew where a file is new or
// changed since old (nil: all of them), the rest taken from old; old itself
// when nothing changed. A file Zonewiki can't read, and an entry it can't,
// is said in the log when it is read; the main space's file (main) is
// kept apart from the made spaces' (spaceBook.main), and a file whose name
// is no space's (a temporary file of a write, a name with a capital) is no
// space's file. The folder of a user's private spaces' files, ~<user>, is
// none either: its files are read apart (loadPrivate).
func loadSpaceBook(dir string, old *spaceBook) *spaceBook {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		oplog.Logf("%s/%s can't be read (%v): every made space is no one's until it can", StateDirName, spaceFilesDir, err)
	}
	b := &spaceBook{kept: map[string]*keptSpace{}, unread: unlisted{all: err != nil && !errors.Is(err, os.ErrNotExist)}}
	same := old != nil
	for _, e := range entries {
		name := e.Name()
		st, err := e.Info()
		if !spaceName(name) && name != mainSpaceFile || err != nil || !st.Mode().IsRegular() {
			continue
		}
		was := old.space(name)
		if name == mainSpaceFile && old != nil {
			was = old.main
		}
		k := was
		if was == nil || fileChanged(was.stat, st) {
			same = false
			sp := readSpace(filepath.Join(dir, name), name)
			logUnread(sp)
			k = &keptSpace{Space: sp, stat: st, list: listOf(sp)}
		}
		if name == mainSpaceFile {
			b.main = k
		} else {
			b.kept[name] = k
		}
	}
	same = b.loadPrivate(dir, entries, old, same)
	if same && len(b.kept) == len(old.kept) && b.main == old.mainKept() {
		return old
	}
	b.index()
	b.stamp = b.stampOf()
	return b
}

// loadPrivate: the users' private spaces' files into b, from the folders
// ~<user> among dir's entries (a folder, not a link, its name a user's
// name as written; whether the user is there is PlaceOf's), each file
// read anew where it is new or changed since old, else taken from old;
// same, false where any is new, changed or gone. A file that can't be
// read is said in the log and kept, so it is said once, and makes no
// private space (privateSpace); a folder that can't be read makes none
// of its files one, and is kept unread (b.unread), as same compares. Its title is all a file says (readPrivateSpace).
func (b *spaceBook) loadPrivate(dir string, entries []os.DirEntry, old *spaceBook, same bool) bool {
	b.private = map[string]map[string]*keptSpace{}
	b.unread.users = map[string]bool{}
	for _, e := range entries {
		user, mine := strings.CutPrefix(e.Name(), userMark)
		if !mine || !e.IsDir() || !UserNameRE.MatchString(user) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(dir, e.Name()))
		if err != nil {
			oplog.Logf("%s/%s/%s can't be read (%v): those private spaces are folders of Private until it can", StateDirName, spaceFilesDir, e.Name(), err)
			b.unread.users[user] = true
			continue
		}
		kept := map[string]*keptSpace{}
		for _, f := range files {
			name := f.Name()
			st, err := f.Info()
			// An entry that isn't a regular file (a link) counts as no space.
			if !privateSpaceName(name) || err != nil || !st.Mode().IsRegular() {
				continue
			}
			k := old.privateKept(user, name)
			if k == nil || fileChanged(k.stat, st) {
				same = false
				k = &keptSpace{Space: readPrivateSpace(filepath.Join(dir, e.Name(), name), user, name), stat: st}
			}
			kept[name] = k
		}
		b.private[user] = kept
	}
	return same && b.privateCount() == old.privateCount() &&
		b.unread.all == old.unread.all && maps.Equal(b.unread.users, old.unread.users)
}

// fileChanged: the file st says isn't the one was said as it was read:
// another file, another time, size or mode (chmod makes one that can't
// be read, and back, without touching its time).
func fileChanged(was, st os.FileInfo) bool {
	return !os.SameFile(was, st) || !was.ModTime().Equal(st.ModTime()) || was.Size() != st.Size() || was.Mode() != st.Mode()
}

// privateSpaceName: name can be a private space's, its folder's in its
// user's: a space's name (spaceName: never empty, no "/", no "." or "_"
// first, so no Zonewiki folder such as _tasks or _assets, none of the
// words that name a place), and not index, the name of a space's home.
func privateSpaceName(name string) bool { return spaceName(name) && name != "index" }

// readPrivateSpace: the private space name of user as its file at path
// says it: its title alone, the name where it has none or one with a
// control or direction character; every other key a space's file knows is
// read as nothing. One that can't be read as a space's file (a key no
// space's file has, a section, an empty file) is Broken, said in the log.
func readPrivateSpace(path, user, name string) Space {
	file := StateDirName + "/" + spaceFilesDir + "/" + userMark + user + "/" + name
	sp := Space{Name: name, Title: name}
	b, err := os.ReadFile(path)
	var f *settingsfile.File
	switch {
	case err != nil:
		sp.Broken = err.Error()
	case strings.TrimSpace(string(b)) == "":
		sp.Broken = msgSpaceFileEmpty
	default:
		if f, err = settingsfile.Parse(file, string(b), spaceKeys); err != nil {
			sp.Broken = err.Error()
		} else if t := strings.TrimSpace(f.Top["title"].Value); t != "" && !spaceTitleBad(t) {
			sp.Title = t
		}
	}
	if sp.Broken != "" {
		oplog.Logf("%s can't be read (%s): its folder is a folder of Private until it can", file, sp.Broken)
	}
	return sp
}

// privateKept: the file of user's private space name as b keeps it, one
// that can't be read too; nil when there is none (or no book).
func (b *spaceBook) privateKept(user, name string) *keptSpace {
	if b == nil {
		return nil
	}
	return b.private[user][name]
}

// privateSpace: user has a private space name, its file there and read:
// what makes spaces/~/<user>/<name>/ a space (PlaceOf). By the names as
// the file's are written: PlaceOf folds a path's case first.
func (b *spaceBook) privateSpace(user, name string) bool {
	k := b.privateKept(user, name)
	return k != nil && k.Broken == ""
}

// privateNames: the names of user's private spaces whose file b keeps and
// can read (privateSpace), sorted; none for no book.
func (b *spaceBook) privateNames(user string) []string {
	var out []string
	if b != nil {
		for _, name := range SortedKeys(b.private[user]) {
			if b.privateSpace(user, name) {
				out = append(out, name)
			}
		}
	}
	return out
}

// privateCount: how many private spaces' files b keeps, those that can't
// be read too; 0 for no book.
func (b *spaceBook) privateCount() int {
	n := 0
	if b != nil {
		for _, kept := range b.private {
			n += len(kept)
		}
	}
	return n
}

// PrivateSpaces: the private spaces of user besides the personal one, each
// its name and title, A–Z by title (then name): those whose file is there
// and read, for user alone, while they have their Private (hasPrivate:
// none to a connection not given it, a visitor, Zonewiki itself).
func (wk *Wiki) PrivateSpaces(user Asker) []Space {
	if !wk.hasPrivate(user) {
		return nil
	}
	b := wk.Settings().spaces
	var out []Space
	for _, name := range SortedKeys(b.private[user.Name]) {
		if b.privateSpace(user.Name, name) {
			out = append(out, Space{Name: name, Title: b.private[user.Name][name].Title})
		}
	}
	slices.SortStableFunc(out, func(a, c Space) int { return strings.Compare(strings.ToLower(a.Title), strings.ToLower(c.Title)) })
	return out
}

// PrivateSpaceTitle: the title of user's private space name, for user
// alone (PrivateSpaces); "" where they have none of that name.
func (wk *Wiki) PrivateSpaceTitle(user Asker, name string) string {
	for _, sp := range wk.PrivateSpaces(user) {
		if sp.Name == name {
			return sp.Title
		}
	}
	return ""
}

// removePrivateSpaceFile: the private space's file (~<user>/<name>) taken
// away under its lock; one that is gone already is no error.
func (wk *Wiki) removePrivateSpaceFile(file string) error {
	path, unlock, err := wk.lockSpaceFile(file)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// unmakeSpace takes the file of the made space name away again, for a
// Share… by by whose move wrote nothing (never in effect, nothing in it),
// with its line in .zone/spaces.log as its making had one: every entry
// taken out.
func (wk *Wiki) unmakeSpace(by, name string) error {
	defer wk.takeSpacesNow()
	path, unlock, err := wk.lockSpaceFile(name)
	if err != nil {
		return err
	}
	defer unlock()
	was := readSpace(path, name)
	if err := os.Remove(path); err != nil {
		return err
	}
	line := spaceLogLine{By: by, Space: name, At: wk.Now().UTC().Format("2006-01-02T15:04:05Z")}
	line.diff(was, nil)
	return wk.appendSpaceLog(line)
}

// logUnread: what of sp can't be read, in the log.
func logUnread(sp Space) {
	if sp.Broken != "" {
		oplog.Logf("%s can't be read (%s): the space %s is no one's until it can", spaceFileName(sp.Name), sp.Broken, sp.Name)
	}
	if len(sp.Unread) > 0 {
		oplog.Logf("%s: %s can't be read (no user's or group's name, a role Zonewiki doesn't know, everyone:owns, "+
			"a space inside it): each takes in no one", spaceFileName(sp.Name), strings.Join(sp.Unread, ", "))
	}
}

// index: b's lookups, made of what it keeps.
func (b *spaceBook) index() {
	b.byUser, b.byGroup = map[string][]string{}, map[string][]string{}
	for _, name := range SortedKeys(b.kept) {
		add := func(to []string) []string {
			if len(to) == 0 || to[len(to)-1] != name {
				to = append(to, name)
			}
			return to
		}
		for _, e := range b.kept[name].Entries {
			switch group, isGroup := strings.CutPrefix(e.Who, "@"); {
			case e.Who == everyoneEntry:
				b.everyone = add(b.everyone)
			case e.Who == adminsEntry:
				b.admins = add(b.admins)
			case isGroup:
				b.byGroup[group] = add(b.byGroup[group])
			default:
				b.byUser[e.Who] = add(b.byUser[e.Who])
			}
		}
	}
}

// space: the space name as b keeps it; nil when there is no file of that
// name (or no book).
func (b *spaceBook) space(name string) *keptSpace {
	if b == nil {
		return nil
	}
	return b.kept[name]
}

// spacesNaming: the spaces whose list could take in the user name, A–Z:
// those naming them, those naming one of groups (theirs), those with
// everyone where they are a user of the wiki (user), and those with admins
// where they are an admin. Who of those are in it is membership.go's.
func (b *spaceBook) spacesNaming(name string, groups []string, user, admin bool) []string {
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

// key: the spaces' files as b read them, to tell another book from this
// one in a cache key (b.stamp, made with b: a call costs nothing however
// many files there are); "" for none.
func (b *spaceBook) key() string {
	if b == nil {
		return ""
	}
	return b.stamp
}

// stampOf: a hash of the spaces' files as b read them, each its name,
// time, size and mode and what was read of it, so that a file's change
// that makes b another book makes another stamp.
func (b *spaceBook) stampOf() string {
	h := sha256.New()
	for _, k := range append([]*keptSpace{b.main}, b.byName()...) {
		if k != nil {
			fmt.Fprintf(h, "%s %d %d %d %+v\x00", k.Name, k.stat.ModTime().UnixNano(), k.stat.Size(), k.stat.Mode(), k.Space)
		}
	}
	for _, user := range SortedKeys(b.private) {
		for _, name := range SortedKeys(b.private[user]) { // a private space's file is read for its title alone
			k := b.private[user][name]
			fmt.Fprintf(h, "%s%s/%s %d %d %d %q %q\x00", userMark, user, name, k.stat.ModTime().UnixNano(), k.stat.Size(), k.stat.Mode(), k.Title, k.Broken)
		}
	}
	fmt.Fprintf(h, "unread %t %q\x00", b.unread.all, SortedKeys(b.unread.users))
	return hex.EncodeToString(h.Sum(nil))
}

// byName: the made spaces' files b keeps, A–Z by the name.
func (b *spaceBook) byName() []*keptSpace {
	var out []*keptSpace
	for _, n := range b.names() {
		out = append(out, b.kept[n])
	}
	return out
}

// mainKept: the main space's file as b keeps it, nil when there is none
// (or no book).
func (b *spaceBook) mainKept() *keptSpace {
	if b == nil {
		return nil
	}
	return b.main
}

// names: every made space b has a file of, A–Z.
func (b *spaceBook) names() []string {
	if b == nil {
		return nil
	}
	return SortedKeys(b.kept)
}

// MainSpace: the main space's file as read, in the settings in effect: ok
// false when there is none, and then the main space is no one's (with
// users; without users it is everyone's whatever the file says).
func (wk *Wiki) MainSpace() (Space, bool) {
	b := wk.Settings().spaces
	if b == nil || b.main == nil {
		return Space{}, false
	}
	sp := b.main.Space
	sp.Entries, sp.Unread = slices.Clone(sp.Entries), slices.Clone(sp.Unread)
	return sp, true
}

// Space: the space name as its file says, in the settings in effect: ok
// false when there is no file of that name, and then it is no one's. A
// space whose file can't be read is there, with Broken saying why.
func (wk *Wiki) Space(name string) (Space, bool) {
	k := wk.Settings().spaces.space(name)
	if k == nil {
		return Space{}, false
	}
	sp := k.Space
	sp.Entries, sp.Unread = slices.Clone(sp.Entries), slices.Clone(sp.Unread)
	return sp, true
}

// SpaceNames: the names of the spaces there is a file of, in the settings
// in effect, A–Z; those whose file can't be read too.
func (wk *Wiki) SpaceNames() []string { return wk.Settings().spaces.names() }

// SetSpaceMembers: the space name's member list is entries (main: the
// main space's), written into its file (made when it isn't there: the space is made) with a line in
// .zone/spaces.log by by ("" for Zonewiki or the host), and taken up
// between requests, the next one at the latest. Refused: a name that is no
// space's, an entry that is none or names one twice, and a file that is
// there and can't be read, which is left as it is. Who may change a space is the caller's to
// ask; this writes what it is given.
func (wk *Wiki) SetSpaceMembers(by, name string, entries []SpaceEntry) error {
	if !spaceName(name) && name != mainSpaceFile {
		return Refuse(msgSpaceName, name, MsgGroupNameRule.With())
	}
	words, err := memberWords(entries)
	if err != nil {
		return err
	}
	return wk.changeSpaceFile(by, name, func(f *settingsfile.File, was Space, line *spaceLogLine) {
		f.Set("", "members", strings.Join(words, ", "))
		line.diff(was, entries)
	})
}

// memberWords: the entries as a members value writes them, each with its
// role ("@dev:writes"); refused: an entry that is none or names one twice.
func memberWords(entries []SpaceEntry) ([]string, error) {
	var words []string
	seen := map[string]bool{}
	for _, e := range entries {
		read, ok := ParseSpaceEntry(e.String())
		switch {
		case !ok || read != e:
			return nil, Refuse(msgSpaceEntryBad, e.String())
		case seen[e.Who]:
			return nil, Refuse(msgSpaceEntryTwice, e.Who)
		}
		seen[e.Who] = true
		words = append(words, e.String())
	}
	return words, nil
}

// spaceTitleBad: title (trimmed) is no space's title: more than a line
// (a line break of those mdtext.HasLineBreak knows, NEL, U+2028 and U+2029
// among them: the title is its home page's first line), a character that
// changes the text around it in a menu, a crumb or a mail
// (oplog.TurnsText), or longer than NoticeMax.
func spaceTitleBad(title string) bool {
	return strings.ContainsFunc(title, func(r rune) bool { return oplog.TurnsText(r) || mdtext.LineBreak(r) }) || utf8.RuneCountInString(title) > NoticeMax
}

// SetSpaceTitle: the space name's title is title (its name, where title is
// empty), written into its file with a line in .zone/spaces.log, as
// SetSpaceMembers writes a list. Refused: a name that is no space's, a
// title over a line, and a file that is there and can't be read.
func (wk *Wiki) SetSpaceTitle(by, name, title string) error {
	title = strings.TrimSpace(title)
	switch {
	case !spaceName(name) && name != mainSpaceFile:
		return Refuse(msgSpaceName, name, MsgGroupNameRule.With())
	case spaceTitleBad(title):
		return Refuse(msgSpaceTitleBad)
	}
	return wk.changeSpaceFile(by, name, func(f *settingsfile.File, _ Space, line *spaceLogLine) {
		if title == "" {
			f.Unset("", "title")
		} else {
			f.Set("", "title", title)
		}
		line.Title = &title
	})
}

// changeSpaceFile: editSpaceFile, and the change taken up (takeSpacesNow).
func (wk *Wiki) changeSpaceFile(by, name string, edit spaceEdit) error {
	defer wk.takeSpacesNow()
	return wk.editSpaceFile(by, name, edit)
}

// spaceEdit: a change of a space's file as read (was), with its line in
// the log (editSpaceFile).
type spaceEdit = func(f *settingsfile.File, was Space, line *spaceLogLine)

// editSpaceFile: edit made to the space name's file under its lock, onto
// the file as it is (a missing one empty), the keys edit leaves kept as
// they were; then the file written whole and its line in the log, unless
// edit left its text as it was. Not taken up: the caller's to do, or the
// next look's.
func (wk *Wiki) editSpaceFile(by, name string, edit spaceEdit) error {
	return wk.editHeldSpaceFile("", by, name, edit)
}

// editHeldSpaceFile: editSpaceFile, of the file at the path held whose
// lock the caller holds (lockSpaceFile); "": its lock taken.
func (wk *Wiki) editHeldSpaceFile(held, by, name string, edit spaceEdit) error {
	line := spaceLogLine{By: by, Space: name}
	read := func(path string) Space { return readSpace(path, name) }
	log := func() error { // under the lock, as the write: the lines in the order of the writes
		line.At = wk.Now().UTC().Format("2006-01-02T15:04:05Z")
		return wk.appendSpaceLog(line)
	}
	write := func(f *settingsfile.File, was Space) { edit(f, was, &line) }
	if held != "" {
		return writeHeldSpaceFile(held, name, read, write, log)
	}
	return wk.writeSpaceFile(name, read, write, log)
}

// writeSpaceFile: edit made to the file of a space (file: a made space's
// name, or ~<user>/<name> for a private space's) under its lock, onto the
// file as it is (a missing or empty one empty, its Space then its name
// alone), as read reads it; then the file written whole, unless edit left
// its text as it was; and then after (nil: nothing), still under the
// lock, so a made space's log lines follow its writes in order. Refused: a
// file there that can't be read, which is left as it is. The one writer of
// the spaces' files.
func (wk *Wiki) writeSpaceFile(file string, read func(path string) Space, edit func(f *settingsfile.File, was Space), after func() error) error {
	path, unlock, err := wk.lockSpaceFile(file)
	if err != nil {
		return err
	}
	defer unlock()
	return writeHeldSpaceFile(path, file, read, edit, after)
}

// writeHeldSpaceFile: writeSpaceFile of the file at path, whose lock the
// caller holds.
func writeHeldSpaceFile(path, file string, read func(path string) Space, edit func(f *settingsfile.File, was Space), after func() error) error {
	f, was := settingsfile.Empty(), Space{Name: filepath.Base(file), Title: defaultTitle(filepath.Base(file))}
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if strings.TrimSpace(string(b)) != "" { // an empty one: as a missing one, written whole
		if f, err = settingsfile.Parse(spaceFileName(file), string(b), spaceKeys); err != nil {
			return Refuse(msgSpaceFileBroken, spaceFileName(file), err)
		}
		if was = read(path); was.Broken != "" {
			return Refuse(msgSpaceFileBroken, spaceFileName(file), was.Broken)
		}
	}
	before := f.Text()
	edit(f, was)
	if f.Text() == before {
		return nil
	}
	if err := atomicfile.WriteDurable(path, f.Text(), 0o600); err != nil || after == nil {
		return err
	}
	return after()
}

// lockSpaceFile: the path of the space's file (a made space's name, or
// ~<user>/<name> for a private space's), locked against every other write
// of it (writeSpaceFile, rewriteSpaceMembers, removePrivateSpaceFile)
// until unlock; its folder made where it isn't there.
func (wk *Wiki) lockSpaceFile(file string) (path string, unlock func(), err error) {
	dir := wk.StatePath(spaceFilesDir, filepath.Dir(file))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	if unlock, err = LockFile(filepath.Join(dir, "."+filepath.Base(file)+".lock")); err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, filepath.Base(file)), unlock, nil
}

// spaceLogLine: a line of .zone/spaces.log, one JSON object: when (UTC),
// who ("" for Zonewiki or the host), which space, the entries added, taken
// out (an entry that couldn't be read as written) and changed (with the
// role they have now), the title it was given, and that it was ended or
// restored; or
// the users who came into it and left it by a change of the settings, to
// a group its list names or to who is an admin (logPeopleMoved).
type spaceLogLine struct {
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
	CameIn   []string `json:"came_in,omitempty"`
	Left     []string `json:"left,omitempty"`
}

// diff: what the list now, entries, changes of was's.
func (l *spaceLogLine) diff(was Space, now []SpaceEntry) {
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

// appendSpaceLog: line at the end of .zone/spaces.log, which only the
// wiki's owner reads.
func (wk *Wiki) appendSpaceLog(line spaceLogLine) error {
	b, err := json.Marshal(line)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(wk.StatePath(spacesLogName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// spaceFileCutOff: the space name's file is empty, and .zone/spaces.log
// has no line of it: a write of it cut off by a kill (before writes were
// whole), as its line follows a whole write (editSpaceFile). One the log
// has was written whole once, so emptied since by someone, whose word it
// is; as is one where the log can't be read.
func (wk *Wiki) spaceFileCutOff(name string) bool {
	if !spaceFileEmpty(wk.StatePath(spaceFilesDir, name)) {
		return false
	}
	f, err := os.Open(wk.StatePath(spacesLogName))
	if errors.Is(err, os.ErrNotExist) {
		return true
	} else if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l spaceLogLine
		if json.Unmarshal(sc.Bytes(), &l) == nil && l.Space == name {
			return false
		}
	}
	return sc.Err() == nil
}

// WriteGroupSpaces: a space's file for each group the settings s name
// (KnownGroups) that has none, as the move into spaces/ writes it for a
// group's folder that moves (groupSpaceEntries: @<group>:writes and the
// group's owners as its owners); each with its line in .zone/spaces.log,
// by Zonewiki. A group whose name is no space's (main, admins) gets none.
// For the tests' wikis, whose groups' folders are their people's as they
// were when a group was its folder's one member.
func (wk *Wiki) WriteGroupSpaces(s *Settings) error {
	for _, g := range KnownGroups(s) {
		if !spaceName(g) {
			continue
		}
		if _, err := os.Stat(wk.StatePath(spaceFilesDir, g)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := wk.SetSpaceMembers("", g, groupSpaceEntries(s, g)); err != nil {
			return err
		}
	}
	return nil
}

// mainFirstList: the main space's first list: every user writes, the
// admins own.
var mainFirstList = []SpaceEntry{{everyoneEntry, SpaceWrites}, {adminsEntry, SpaceOwns}}

// WriteMainSpace: the main space's first list (mainFirstList), written
// into its file (.zone/spaces/main) with its line in .zone/spaces.log by
// by ("" for Zonewiki or the host), unless there is a file: one there,
// also one that can't be read or is empty, is left as it is, as its
// owners' word; and taken up. For what makes a wiki with users: a start
// of a new one, the first user set in the browser or by zonewiki user
// add, the upgrade of a wiki from before the main space had a list.
// Without it the main space of a wiki with users is no one's.
func (wk *Wiki) WriteMainSpace(by string) error { return wk.writeMainSpaceAtStart(by, false) }

// writeMainSpaceAtStart: WriteMainSpace, an empty file written over where
// mendEmpty, for a start that is the upgrade (writeMainSpace).
func (wk *Wiki) writeMainSpaceAtStart(by string, mendEmpty bool) error {
	if _, err := os.Lstat(wk.StatePath(spaceFilesDir, mainSpaceFile)); err == nil && !(mendEmpty && wk.spaceFileCutOff(mainSpaceFile)) ||
		err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	defer wk.takeSpacesNow()
	return wk.writeMainSpace(by, mendEmpty)
}

// writeMainSpace: WriteMainSpace, not taken up: for the reload that brings
// the first users (usersCame, reloadMu held), which reads the spaces'
// files with the settings it puts in effect, and the move's step, which
// takes up its files together.
//
// mendEmpty: this start is the upgrade (it read a format before
// spacesFormat, or goes on with a move that one began), whose own write of
// the file an empty one without a line in the log is, cut off
// (spaceFileCutOff): it is written again, and said. Anywhere else, and
// where the log has the file, an empty file is someone's doing, left as it
// is, no one's, which the log says (logUnread).
func (wk *Wiki) writeMainSpace(by string, mendEmpty bool) error {
	cutOff := mendEmpty && wk.spaceFileCutOff(mainSpaceFile)
	if wk.mainSpaceFileThere() && !cutOff {
		return nil
	}
	if cutOff {
		oplog.Logf("%s is empty, as a write of it cut off leaves it: written again with the main space's first list, %s",
			spaceFileName(mainSpaceFile), strings.Join(entryWords(mainFirstList), ", "))
	}
	words := entryWords(mainFirstList)
	return wk.editSpaceFile(by, mainSpaceFile, func(f *settingsfile.File, was Space, line *spaceLogLine) {
		f.Set("", "members", strings.Join(words, ", "))
		line.diff(was, mainFirstList)
	})
}

// takeSpacesNow: what changed in the spaces' files taken up between
// requests now, not at the next look (takeSpaces).
func (wk *Wiki) takeSpacesNow() {
	wk.reloadMu.Lock()
	defer wk.reloadMu.Unlock()
	wk.takeSpaces()
}

// takeSpaces: the spaces' files that changed since the settings in effect
// (or the change waiting) read them, read again and put in effect between
// requests (betweenRequests) with the settings as they are: the settings
// file isn't read for it. Called with reloadMu held.
func (wk *Wiki) takeSpaces() {
	base := wk.LatestSettings()
	if base == nil || wk.Cfg == nil {
		return
	}
	book := loadSpaceBook(wk.StatePath(spaceFilesDir), base.spaces)
	if book == base.spaces {
		return
	}
	s := *base
	s.spaces, s.memo = book, &peopleMemo{}
	wk.betweenRequests(&s)
}

// spacesChange: the spaces whose files changed between two books, for the
// log ("dev, recipes"), "a private space's file" where only those did.
func spacesChange(old, now *spaceBook) string {
	var names []string
	switch {
	case now.mainKept() != old.mainKept() && now.mainKept() == nil:
		names = append(names, mainSpaceFile+" (gone)")
	case now.mainKept() != old.mainKept():
		names = append(names, mainSpaceFile)
	}
	for _, n := range now.names() {
		if old.space(n) != now.space(n) {
			names = append(names, n)
		}
	}
	for _, n := range old.names() {
		if now.space(n) == nil {
			names = append(names, n+" (gone)")
		}
	}
	if len(names) == 0 { // the books differ, so a private space's file did: named to no one, its user's alone
		names = append(names, "a private space's file")
	}
	return strings.Join(names, ", ")
}
