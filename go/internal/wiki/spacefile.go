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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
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
// SpaceReads is read and written in a file, but Zonewiki doesn't keep it
// yet (what reads changes nothing would have to be asked at every write):
// a list is never written with one, and one found in a file takes in no
// one.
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
	// says none of them, or one with reads, which isn't kept yet): each is
	// left out alone, and takes in no one.
	Unread []string
	// Archived, Listed, Ended: what the file's archived, listed and ended
	// say. Archived and Listed are read and kept, not yet acted on; an
	// ended space is closed, its list read by its members alone (listOf),
	// its file keeping its name taken.
	Archived, Listed, Ended bool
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
		if *k.at = Truthy(v.Value); !*k.at && !slices.Contains([]string{"", "0", "false", "no"}, strings.ToLower(v.Value)) {
			return Space{Name: name, Title: defaultTitle(name), Broken: settingsfile.LineError(spaceFileName(name), v.Line,
				"%s = %s isn't yes or no.", k.key, v.Value).Error()}
		}
	}
	sp.Entries, sp.Unread = parseMembers(f.Top["members"].Value)
	return sp
}

// defaultTitle: what the space name is called where its file sets no
// title: its name, the main space Wiki.
func defaultTitle(name string) string {
	if name == mainSpaceFile {
		return mainSpaceTitle
	}
	return name
}

// parseMembers: the entries a members value writes, commas between them
// (ParseSpaceEntry), and those that can't be read or have the role reads,
// as written. A space inside an entry ("bob : reads") makes it one that
// can't be read: it is never read as two.
func parseMembers(value string) (entries []SpaceEntry, unread []string) {
	for _, w := range strings.Split(value, ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		e, ok := ParseSpaceEntry(w)
		if !ok || e.Role == SpaceReads || strings.ContainsFunc(w, func(r rune) bool { return r <= ' ' }) {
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
// space's file.
func loadSpaceBook(dir string, old *spaceBook) *spaceBook {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		Logf("%s/%s can't be read (%v): every made space is no one's until it can", StateDirName, spaceFilesDir, err)
	}
	b := &spaceBook{kept: map[string]*keptSpace{}}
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
		if was == nil || !os.SameFile(was.stat, st) || !was.stat.ModTime().Equal(st.ModTime()) || was.stat.Size() != st.Size() {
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
	if same && len(b.kept) == len(old.kept) && b.main == old.mainKept() {
		return old
	}
	b.index()
	return b
}

// logUnread: what of sp can't be read, in the log.
func logUnread(sp Space) {
	if sp.Broken != "" {
		Logf("%s can't be read (%s): the space %s is no one's until it can", spaceFileName(sp.Name), sp.Broken, sp.Name)
	}
	if len(sp.Unread) > 0 {
		Logf("%s: %s can't be read (no user's or group's name, a role Zonewiki doesn't know, everyone:owns, "+
			"or reads, which Zonewiki doesn't keep yet): each takes in no one", spaceFileName(sp.Name), strings.Join(sp.Unread, ", "))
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

// key: the spaces' files as b read them (each name, time and size), to
// tell another book from this one in a cache key; "" for none.
func (b *spaceBook) key() string {
	if b == nil {
		return ""
	}
	var out strings.Builder
	for _, k := range append([]*keptSpace{b.main}, b.byName()...) {
		if k != nil && k.stat != nil {
			fmt.Fprintf(&out, "%s %d %d,", k.Name, k.stat.ModTime().UnixNano(), k.stat.Size())
		}
	}
	return out.String()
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
// space's, an entry that is none or names one twice, the role reads (not
// kept yet, so never promised), and a file that is there and can't be
// read, which is left as it is. Who may change a space is the caller's to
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
// role ("@dev:writes"); refused: an entry that is none or names one twice,
// and the role reads (not kept yet, so never promised).
func memberWords(entries []SpaceEntry) ([]string, error) {
	var words []string
	seen := map[string]bool{}
	for _, e := range entries {
		read, ok := ParseSpaceEntry(e.String())
		switch {
		case !ok || read != e:
			return nil, Refuse(msgSpaceEntryBad, e.String())
		case e.Role == SpaceReads:
			return nil, Refuse(msgSpaceReadsNotKept, e.Who)
		case seen[e.Who]:
			return nil, Refuse(msgSpaceEntryTwice, e.Who)
		}
		seen[e.Who] = true
		words = append(words, e.String())
	}
	return words, nil
}

// spaceTitleBad: title (trimmed) is no space's title: more than a line
// (a control character, or a line break of those mdtext.HasLineBreak
// knows, NEL, U+2028 and U+2029 among them: the title is its home page's
// first line), or longer than NoticeMax.
func spaceTitleBad(title string) bool {
	return strings.ContainsFunc(title, func(r rune) bool { return r < ' ' || r == 0x7f || mdtext.LineBreak(r) }) || utf8.RuneCountInString(title) > NoticeMax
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
func (wk *Wiki) changeSpaceFile(by, name string, edit func(f *settingsfile.File, was Space, line *spaceLogLine)) error {
	defer wk.takeSpacesNow()
	return wk.editSpaceFile(by, name, edit)
}

// editSpaceFile: edit made to the space name's file under its lock, onto
// the file as it is (a missing one empty), the keys edit leaves kept as
// they were; then the file written whole and its line in the log, unless
// edit left its text as it was. Not taken up: the caller's to do, or the
// next look's.
func (wk *Wiki) editSpaceFile(by, name string, edit func(f *settingsfile.File, was Space, line *spaceLogLine)) error {
	path, unlock, err := wk.lockSpaceFile(name)
	if err != nil {
		return err
	}
	defer unlock()
	f, was, wasHash := settingsfile.Empty(), Space{Name: name, Title: defaultTitle(name)}, ""
	if b, err := os.ReadFile(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	} else if err == nil {
		wasHash = textHash(string(b))
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != "" { // an empty one: as a missing one, written whole
		if f, err = settingsfile.Parse(spaceFileName(name), string(b), spaceKeys); err != nil {
			return Refuse(msgSpaceFileBroken, spaceFileName(name), err)
		}
		if was = readSpace(path, name); was.Broken != "" {
			return Refuse(msgSpaceFileBroken, spaceFileName(name), was.Broken)
		}
	}
	line := spaceLogLine{At: wk.Now().UTC().Format("2006-01-02T15:04:05Z"), By: by, Space: name}
	before := f.Text()
	edit(f, was, &line)
	if f.Text() == before {
		return nil
	}
	if err := atomicfile.WriteOwnerOnly(path, f.Text()); err != nil {
		return err
	}
	if wasHash != "" {
		wk.noteDueSpaceFile(name, wasHash)
	}
	return wk.appendSpaceLog(line)
}

// lockSpaceFile: the space name's file's path, locked against every other
// write of it (editSpaceFile, rewriteSpaceMembers) until unlock.
func (wk *Wiki) lockSpaceFile(name string) (path string, unlock func(), err error) {
	dir := wk.StatePath(spaceFilesDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, err
	}
	if unlock, err = LockFile(filepath.Join(dir, "."+name+".lock")); err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, name), unlock, nil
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
	Ended    bool     `json:"ended,omitempty"`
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
		Logf("%s is empty, as a write of it cut off leaves it: written again with the main space's first list, %s",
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
// log ("dev, recipes"); "" for none.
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
	return strings.Join(names, ", ")
}
