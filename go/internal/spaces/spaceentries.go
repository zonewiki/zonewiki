// Entries that name no one (docs/spec/users.md, A space's member list): a
// space's list names users and groups by their names, so what becomes of
// a name is carried into every list in the same change of the settings
// file. A user removed, or a group ended, has its entries taken out of
// every list; a group renamed has the new name in the old one's place; and
// a user or group made has taken out first any entry that already names
// it (left by a change by hand, or a file from a backup), so that a new
// user or group is in no space by its name alone.
//
// saveConfig asks this file with the settings before and after its write
// (namesChange), under the settings file's lock: what makes a name has its
// entries taken out before the file is written (takeOutEntries), what ends
// one after, once the change is in effect and by what the file says then
// (followLists). A group renamed is in every list by both names
// until then: @new beside @old before the write (writeWithEntries), the one
// the file hasn't got taken out after, so its people keep their spaces
// wherever that stops. No order ever lets an entry
// name the wrong people: an entry that names no user or group counts for
// no one (access/membership.go), so a list still saying @old after the group is
// called new, or @new where the renaming wasn't written, or naming a user
// removed, lets nobody in by it, and the next user or
// group of that name has the entry taken out before its settings are
// written, or isn't made. So no file is skipped: one that can't be read as
// a space is edited as lines (rewriteSpaceMembers), and one that can't be
// edited stops the name from being made. And an entry gets the new name only as
// it is read, one that isn't but names the old one is taken out with it, so a rename
// never makes an entry readable that wasn't (rewrittenMembers). A reload
// of a settings file edited by hand writes no space's file: entries naming
// no one then count for no one, as said.

package spaces

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// entryNames: the names a member list's entries may name in the settings
// s: each user's ("member") and each group's, as an entry writes it ("@ops").
// Not a user called everyone or admins (made before those names were kept
// from users: UserNameKept): an entry of that word is every user or the
// admins, never them, so nothing done to such a user touches it.
func entryNames(s *people.Settings) map[string]bool {
	out := map[string]bool{}
	for _, name := range entryUsers(s) {
		out[name] = true
	}
	for _, g := range access.KnownGroups(s) {
		out["@"+g] = true
	}
	return out
}

// entryUsers: the users an entry may name, A–Z: every user of the settings
// s (viewers, disabled and waiting ones too), but one called everyone or
// admins, whose word is the word's.
func entryUsers(s *people.Settings) []string {
	var out []string
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		if name != place.EveryoneEntry && name != place.AdminsEntry {
			out = append(out, name)
		}
	}
	return out
}

// MemberNames: the names a member list's field completes (MemberChoices).
// Open to the doors as a type they show.
//
//zone:door
type MemberNames struct {
	Users  []string // the users a task can be assigned to (AssignableUsers), an admin's every user an entry may name
	Groups []string // the asker's groups, an admin's every group
	All    bool     // Users and Groups are all an entry may name (an admin's), so a name not among them is none
}

// MemberChoices: what Spaces offers rq's asker to complete in a member list
// (docs/spec/users.md, Making and managing a space): every user the task
// app's @ offers them (AssignableUsers), and the groups they are in; an
// admin every user and group an entry may name, as the admin page shows
// them (MemberChoicesOf, access/membership.go). A user or group not offered is
// typed by hand. Nothing in sharing mode, to who may not make a space
// (MayMakeSpace: a viewer, a visitor, no name), or where the
// settings can't be had.
func (sps *Spaces) MemberChoices(rq *shared.Req) MemberNames {
	s := sps.Settings()
	if rq.Sharing || s == nil || !sps.MayMakeSpace(rq.User) {
		return MemberNames{}
	}
	users, groups, all := access.MemberChoicesOf(rq.User, s)
	if all {
		users = entryUsers(s)
	}
	return MemberNames{users, groups, all}
}

// namesChange: what a change of the settings from before to after does to
// the names entries may name: those it makes (come: a user or group that
// wasn't there, and a user approved, who waited for an admin until now and
// was in no space meanwhile) and those it ends (gone), each as an entry
// writes it, A–Z.
func namesChange(before, after *people.Settings) (come, gone []string) {
	was, is := entryNames(before), entryNames(after)
	for n := range is {
		if u, b := after.Users[n], before.Users[n]; !was[n] || u != nil && b != nil && b.Pending && !u.Pending {
			come = append(come, n)
		}
	}
	for n := range was {
		if !is[n] {
			gone = append(gone, n)
		}
	}
	slices.Sort(come)
	slices.Sort(gone)
	return come, gone
}

// keptNameCome: why a change of the settings from before to after can't
// be written, nil when it can: it makes a group whose name no group may
// have (GroupNameKept), or a user whose name no new user may have
// (UserNameKept). One of such a name already there (written by hand, or
// made before the name was kept) is left as it is: a group's stops the
// upgrade, which names it (groupStops), and a user's is never an entry
// (entryNames).
func keptNameCome(before, after *people.Settings) error {
	for _, g := range access.KnownGroups(after) {
		if people.GroupNameKept(g) && !slices.Contains(access.KnownGroups(before), g) {
			return refusal.RefuseSaid(refusal.RefusedInvalid, access.MsgGroupNameKept.With(g))
		}
	}
	for name := range after.Users {
		if people.UserNameKept(name) && before.Users[name] == nil {
			return refusal.RefuseSaid(refusal.RefusedInvalid, people.ReservedNameMsg(name))
		}
	}
	return nil
}

// rewriteEntries: in every space's list (the main space's too), each entry
// that names a key of change ("member", "@ops") taken out where its value is
// "", else left, with its twin beside it: the value with the same role
// ("@old:owns" → "@old:owns, @new:owns"), as rewriteSpaceMembers does it, where the open intents can be read
// (moveIntentsRead); each space whose list
// changes is a line of .zone/spaces.log by by. Not taken up: the settings'
// reload, or the next look, takes it with the settings it goes with. No
// file is skipped: one that can't be read as a space is edited as lines,
// and where even that can't be done (or the file can't be written, or what
// lies at its name is no file: SpaceFileNames) the error names the file
// (file), stopping at the first when stop says so, else going on to the
// other spaces and giving the first. changed: the spaces whose lists did. Under
// the settings lock h holds (saveConfig, followLists), which keeps the
// spaces' other writers out.
func (sps *Spaces) rewriteEntries(h *store.SettingsLock, by string, change map[string]string, stop bool) (changed []string, file string, err error) {
	if len(change) == 0 {
		return nil, "", nil
	}
	file, first := sps.moveIntentsRead()
	if first != nil && stop {
		return nil, file, first
	}
	names, noFile, err := sps.SpaceFileNames()
	if err != nil {
		return nil, spaceFilesPath, err
	}
	if len(noFile) > 0 && first == nil {
		if file, first = people.SpaceFileName(noFile[0]), errors.New(people.MsgSpaceNoFile); stop {
			return nil, file, first
		}
	}
	for _, name := range names {
		did, err := sps.rewriteSpaceMembers(h, by, name, change)
		if did {
			changed = append(changed, name)
		}
		if err != nil && first == nil {
			file, first = people.SpaceFileName(name), err
		}
		if err != nil && stop {
			break
		}
	}
	return changed, file, first
}

// spaceFilesPath: the folder of the spaces' files, as a refusal to an
// admin and the log name it.
const spaceFilesPath = people.StateDirName + "/" + people.SpaceFilesDir

// rewriteSpaceMembers: change made to the space name's file under the
// settings lock h holds (rewriteEntries, from saveConfig), written whole with its line in the log
// (RecordSpaceChange) if it changed, which changed says.
// The file is edited as lines, whether or not it can be read as a space (a
// key Zonewiki doesn't know, a yes or no that is neither, a section, a key
// set twice): what a file says is in its lines, and a line left naming a
// name would name it again once the file is mended. An error where a line
// is no key = value, comment or section (rewrittenLines), where the file
// can't be read or written.
func (sps *Spaces) rewriteSpaceMembers(h *store.SettingsLock, by, name string, change map[string]string) (changed bool, err error) {
	path, err := sps.HeldSpaceFile(h, name)
	if err != nil {
		return false, err
	}
	was, there, err := sps.ReadSpaceFile(name)
	if err != nil || !there {
		return false, err
	}
	line := people.SpaceLogLine{At: sps.Now().UTC().Format("2006-01-02T15:04:05Z"), By: by, Space: name}
	text, err := rewrittenLines(was, change, &line)
	if err != nil || text == was {
		return false, err
	}
	if err := atomicfile.WriteDurable(path, text, 0o600); err != nil {
		return false, err
	}
	sps.RecordSpaceChange(line)
	return true, nil
}

// rewrittenLines: a space's file's text with change made to every line
// that may hold entries (rewrittenMembers): a key = value line of any key
// but title, archived, listed, ended and lists, in any case and in any section
// (members, and a key misspelt for it: once the file is mended it may be
// members). The other lines are left byte for byte, a line's \r and the
// file's byte order mark too, as is the key of a line that changes. An
// error for a line that is no key = value, comment or section: what it
// says can't be told, so no name it may hold can be taken out of it.
//
// A lone \r inside a line, or another character some editor shows as a
// line break (lineBreak), starts a line of its own here, though the file
// is read as one line there: an entry after it ("title = x\rmembers =
// @ops:owns") would be read once an editor mended the file, so it is
// taken out as one on a line of its own is.
func rewrittenLines(text string, change map[string]string, log *people.SpaceLogLine) (string, error) {
	lines := strings.Split(text, "\n")
	for i, raw := range lines {
		l, cr := strings.CutSuffix(raw, "\r")
		bom := ""
		if i == 0 && strings.HasPrefix(l, "\ufeff") {
			l, bom = l[len("\ufeff"):], "\ufeff"
		}
		var out strings.Builder
		for {
			at := strings.IndexFunc(l, lineBreak)
			body, brk := l, ""
			if at >= 0 {
				_, size := utf8.DecodeRuneInString(l[at:])
				body, brk, l = l[:at], l[at:at+size], l[at+size:]
			}
			now, err := rewrittenLine(body, change, log)
			if err != nil {
				return "", fmt.Errorf("line %d is no key = value", i+1)
			}
			out.WriteString(now + brk)
			if at < 0 {
				break
			}
		}
		if cr {
			out.WriteString("\r")
		}
		lines[i] = bom + out.String()
	}
	return strings.Join(lines, "\n"), nil
}

// lineBreak: r is a character some editor shows as a line break, in a
// line Zonewiki reads as one (it splits a file at \n alone).
func lineBreak(r rune) bool {
	return r == '\r' || r == '\v' || r == '\f' || r == '\u0085' || r == '\u2028' || r == '\u2029'
}

// rewrittenLine: one line l of a space's file (rewrittenLines), without
// its line break, with change made where it may hold entries.
func rewrittenLine(l string, change map[string]string, log *people.SpaceLogLine) (string, error) {
	t := strings.TrimSpace(l)
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
		return l, nil
	}
	key, value, found := strings.Cut(l, "=")
	if !found || strings.TrimSpace(key) == "" {
		return "", errors.New("no key = value")
	}
	if slices.Contains([]string{"title", "archived", "listed", "ended", "lists"}, strings.ToLower(strings.TrimSpace(key))) {
		return l, nil
	}
	if now, ok := rewrittenMembers(value, change, log); ok {
		return key + "=" + now, nil
	}
	return l, nil
}

// rewrittenMembers: a members value with change made (rewriteEntries), and
// what it does in line; ok false when that is nothing. An entry gets a
// twin only as ParseSpaceEntry reads it, a space inside it making it one
// that isn't read (parseMembers): beside @old:reads comes @new:reads, the
// same group under its new name. One that isn't read but names a key by a looser reading
// (looseWho: "@old : owns", "@ OLD:writes", "@old:boss") is taken out where
// the key is, and never gets a twin, since that could be one that is read. Every
// other entry, and the commas and spaces between, are left as written, so
// no entry is made more readable than it was.
func rewrittenMembers(value string, change map[string]string, line *people.SpaceLogLine) (string, bool) {
	var out []string
	ok := false
	for _, piece := range strings.Split(value, ",") {
		w := strings.TrimSpace(piece)
		e, read := people.ParseSpaceEntry(w)
		read = read && !strings.ContainsFunc(w, func(r rune) bool { return r <= ' ' })
		who, as := looseWho(w), w
		if read {
			who, as = e.Who, e.Who
		}
		twin, named := change[who]
		if w != "" && named && twin == "" {
			ok = true
			line.Removed = append(line.Removed, as)
			continue
		}
		out = append(out, piece)
		if w == "" || !named || !read {
			continue
		}
		ok = true
		beside := people.SpaceEntry{Who: twin, Role: e.Role}.String()
		out = append(out, piece[:len(piece)-len(strings.TrimLeftFunc(piece, unicode.IsSpace))]+beside)
		line.Added = append(line.Added, beside)
	}
	return strings.Join(out, ","), ok
}

// looseWho: whom an entry that may not be read names by the loosest
// reading of it, in small letters: the letters, digits, hyphens and @ it
// starts with, once every space in it is gone ("@ops" of "@ Ops : owns",
// of "@ops;owns" and of "@ops:boss"). An entry that is read has its own
// name here too, so it reads at least what ParseSpaceEntry reads.
func looseWho(word string) string {
	word = strings.ToLower(strings.Map(func(r rune) rune {
		if r <= ' ' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, word))
	end := strings.IndexFunc(word, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '@')
	})
	if end < 0 {
		return word
	}
	return word[:end]
}

// takeOutEntries: every entry naming one of names ("member", "@ops") taken out
// of every space's list (rewriteEntries), stopping at the first file that
// can't be changed, which file names.
func (sps *Spaces) takeOutEntries(h *store.SettingsLock, by string, names []string) (file string, err error) {
	change := map[string]string{}
	for _, n := range names {
		change[n] = ""
	}
	_, file, err = sps.rewriteEntries(h, by, change, true)
	return file, err
}

// twinsOf: which entry each entry of a renamed group gets beside it
// (rewriteEntries: "@old" → "@new"), for the groups of renamed (old → new
// name) whose old name the change ends (gone) and whose new name it makes
// (come): never a name that was a group's before, whose people a twin would
// let in.
func twinsOf(renamed map[string]string, come, gone []string) map[string]string {
	twins := map[string]string{}
	for old, name := range renamed {
		if slices.Contains(gone, "@"+old) && slices.Contains(come, "@"+name) {
			twins["@"+old] = "@" + name
		}
	}
	return twins
}

// entriesAfter: what is left to do in the spaces' lists once a change of the
// settings is written, or couldn't be: the entries of the names that name no
// one by then taken out (listsByFile: those it ended, a renamed group's old
// name; the new name where the renaming isn't in the file, or wasn't written:
// writeWithEntries). What can't be written is logged, and all false: such an entry counts for no one, and the
// next user or group of that name has it taken out first.
func (sps *Spaces) entriesAfter(h *store.SettingsLock, by string, names []string) (all bool) {
	change := map[string]string{}
	for _, n := range names {
		change[n] = ""
	}
	_, file, err := sps.rewriteEntries(h, by, change, false)
	if err != nil {
		oplog.Logf("%s can't be changed (%v), nor perhaps others: what is left of %s in them counts for no one while no user or group has that name; "+
			"making it is refused until it can be taken out", file, err, strings.Join(names, ", "))
	}
	return err == nil
}

// logPeopleMoved: a line of .zone/spaces.log by who made the change of st
// for each space whose people it moved by way of a group its list names or
// of admins (PeopleMoved): who came into it and who left it. Its members see
// these under Manage…, as they see an admin adding themselves to its list.
// Said of those alone who came or left by what the settings file has too
// (now): of a change saved over, or taken back, nobody, and of another's
// made on top nothing. Where the file can't be read (now nil), as if the
// change were made: a line too many is better than someone let in unseen.
// An entry put on a list since the change was written, as the spaces' log
// has it (listsSince), was not there before it: nobody came into the space
// by way of it, which its own line says, nor left it, whose members needn't
// learn who was in that group. Where that log can't say it nobody is said to
// have left by way of a group or of admins, and the server's log says so.
// The lists are read as they are after the change (listBefore). A closed
// space gets its line too, read once it is reopened (SpaceChanges); one
// closed for good, never reopened, and a file that can't be read get none.
// Who of whom is in which group, and who is an admin, is compared once for
// all the lists (peopleChange), and where no one moves no file is read.
func (sps *Spaces) logPeopleMoved(st *settingsStep, now *people.Settings) {
	change := people.NewPeopleChange(st.before, st.after)
	if !change.MovesAny(st.renamed) {
		return
	}
	held := change
	if now != nil {
		if held = people.NewPeopleChange(st.before, now); !held.MovesAny(st.renamed) {
			return
		}
	}
	_, since, unread := sps.listsSince(st.logged)
	if unread != nil {
		oplog.Logf("the spaces log can't be read (%v): who left a space by way of a group or of admins, by a change of %s, isn't logged, as the entry may have been put on its list since", unread, people.ConfigName())
	}
	names, _, err := sps.SpaceFileNames()
	if err != nil {
		oplog.Logf("the spaces' files can't be listed (%v): who came into a space and who left it by a change of the settings isn't logged", err)
		return
	}
	for _, name := range names {
		sp := sps.ReadSpace(name)
		if sp.Broken != "" || sp.EndedPrivate {
			continue
		}
		had := without(sp, func(who string) bool { return slices.Contains(since[name], who) })
		was := st.listBefore(had)
		wasSure := was
		if unread != nil {
			wasSure = without(was, func(who string) bool { return strings.HasPrefix(who, "@") || who == place.AdminsEntry })
		}
		cameIn, _ := people.PeopleMoved(change, was, had)
		_, left := people.PeopleMoved(change, wasSure, sp)
		if now != nil {
			come, _ := people.PeopleMoved(held, was, had)
			_, gone := people.PeopleMoved(held, wasSure, sp)
			cameIn, left = inBoth(cameIn, come), inBoth(left, gone)
		}
		if len(cameIn)+len(left) > 0 {
			sps.RecordSpaceChange(people.SpaceLogLine{At: sps.Now().UTC().Format("2006-01-02T15:04:05Z"), By: st.by, Space: name, CameIn: cameIn, Left: left})
		}
	}
}

// listBefore: the space sp as its list read before the change of st: a
// group renamed by its old name.
func (st *settingsStep) listBefore(sp people.Space) people.Space {
	sp.Entries = slices.Clone(sp.Entries)
	for i, e := range sp.Entries {
		for old, name := range st.renamed {
			if e.Who == "@"+name {
				sp.Entries[i].Who = "@" + old
			}
		}
	}
	return sp
}

// without: the space sp, its entries that name whom out says taking in
// nobody, each in its place (PeopleMoved compares two lists by it).
func without(sp people.Space, out func(who string) bool) people.Space {
	sp.Entries = slices.Clone(sp.Entries)
	for i, e := range sp.Entries {
		if out(e.Who) {
			sp.Entries[i].Role = 0
		}
	}
	return sp
}

// inBoth: the names of a that are in b too.
func inBoth(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(n string) bool { return !slices.Contains(b, n) })
}

// GroupSpacesSeen: the titles of the spaces whose member list names the
// group (an entry that is read: spaceBook's), those user is in alone, A–Z
// by name, for the Groups page: no space is named to anyone outside it,
// both of the settings user is asked under.
func (sps *Spaces) GroupSpacesSeen(user access.Asker, group string) []string {
	var out []string
	s := sps.SettingsUnder(user)
	user.Under = s
	book := s.Spaces()
	for _, name := range book.OfGroup(group) {
		if p, ok := sps.PlaceAt(place.SpaceFolder(name)); ok && sps.Sees(p, user) {
			out = append(out, book.Space(name).Title)
		}
	}
	return out
}
