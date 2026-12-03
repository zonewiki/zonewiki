// Entries that name no one (docs/spec/users.md, A space's member list): a
// space's list names users and groups by their names, so what becomes of
// a name is carried into every list in the same change of the settings
// file. A user removed, or a group ended, has its entries taken out of
// every list; a group renamed has its entries carried to the new name; and
// a user or group made has taken out first any entry that already names
// it (left by a change by hand, or a file from a backup), so that a new
// user or group is in no space by its name alone.
//
// saveConfig asks this file with the settings before and after its write
// (namesChange), under the settings file's lock: what makes a name has its
// entries taken out before the file is written (takeOutEntries), what ends
// or renames one after (entriesAfter). Neither order ever lets an entry name the wrong people: an
// entry that names no user or group counts for no one (membership.go), so
// a list still saying @old after the group is called new, or naming a user
// removed, is closed, and the next user or group of that name has the
// entry taken out before its settings are written. A reload of a settings
// file edited by hand writes no space's file: entries naming no one then
// count for no one, as said.

package wiki

import (
	"errors"
	"os"
	"slices"
	"strings"
	"zonewiki/internal/settingsfile"
)

// mainSpaceFile: the main space's file in .zone/spaces/, a list like a made
// space's, whose names are carried as theirs are.
const mainSpaceFile = "main"

// entryNames: the names a member list's entries may name in the settings
// s: each user's ("member") and each group's, as an entry writes it ("@ops").
// Not a user called everyone or admins (made before those names were kept
// from users: UserNameKept): an entry of that word is every user or the
// admins, never them, so nothing done to such a user touches it.
func entryNames(s *Settings) map[string]bool {
	out := map[string]bool{}
	for name := range s.Users {
		if name != everyoneEntry && name != adminsEntry {
			out[name] = true
		}
	}
	for _, g := range KnownGroups(s) {
		out["@"+g] = true
	}
	return out
}

// namesChange: what a change of the settings from before to after does to
// the names entries may name: those it makes (come: a user or group that
// wasn't there, and a user approved, who waited for an admin until now and
// was in no space meanwhile) and those it ends (gone), each as an entry
// writes it, A–Z.
func namesChange(before, after *Settings) (come, gone []string) {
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
func keptNameCome(before, after *Settings) error {
	for _, g := range KnownGroups(after) {
		if GroupNameKept(g) && !slices.Contains(KnownGroups(before), g) {
			return RefuseSaid(RefusedInvalid, msgGroupNameKept.With(g))
		}
	}
	for name := range after.Users {
		if UserNameKept(name) && before.Users[name] == nil {
			return RefuseSaid(RefusedInvalid, ReservedNameMsg(name))
		}
	}
	return nil
}

// spaceFileNames: the spaces' files in .zone/spaces/, A–Z: each made
// space's and the main space's; a temporary file, a lock, a name no space
// has are none.
func (wk *Wiki) spaceFileNames() ([]string, error) {
	entries, err := os.ReadDir(wk.StatePath(spaceFilesDir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n := e.Name(); (spaceName(n) || n == mainSpaceFile) && e.Type().IsRegular() {
			out = append(out, n)
		}
	}
	return out, nil
}

// entryWho: whom a member list's word names, as written ("@ops" of
// "@ops:owns", "member" of " Member : reads"), in small letters: also for a
// word that can't be read, so that one naming a name goes with it.
func entryWho(word string) string {
	who, _, _ := strings.Cut(word, ":")
	return strings.ToLower(strings.TrimSpace(who))
}

// rewriteEntries: in every space's list (the main space's too), each entry
// that names a key of change ("member", "@ops") taken out where its value is
// "", else naming the value instead with the role it had ("@old:owns" →
// "@new:owns"); the entries that can't be read as well, and the others
// kept as written. Each space whose list changes is a line of
// .zone/spaces.log by by. Not taken up: the settings' reload, or the next
// look, takes it with the settings it goes with. A space's file that
// can't be read is left as it is, and said (it is no one's while it
// can't be read); stopping at the first error when stop says so, else
// going on to the other spaces and giving the first.
func (wk *Wiki) rewriteEntries(by string, change map[string]string, stop bool) error {
	if len(change) == 0 {
		return nil
	}
	names, err := wk.spaceFileNames()
	if err != nil {
		return err
	}
	var first error
	for _, name := range names {
		err := wk.editSpaceFile(by, name, func(f *settingsfile.File, _ Space, line *spaceLogLine) {
			if words, ok := rewrittenMembers(f.Top["members"].Value, change, line); ok {
				f.Set("", "members", strings.Join(words, ", "))
			}
		})
		if _, broken := RefusalOf(err); broken {
			Logf("%s can't be read: entries naming %s in it, if any, are left as they are, and count for no one while it can't be read", spaceFileName(name), strings.Join(SortedKeys(change), ", "))
			continue
		}
		if err != nil && stop {
			return err
		}
		first = errOr(first, err)
	}
	return first
}

// rewrittenMembers: the words of a members value with change made
// (rewriteEntries), and what it does in line; ok false when no word names
// a key of change.
func rewrittenMembers(value string, change map[string]string, line *spaceLogLine) (words []string, ok bool) {
	for _, w := range strings.Split(value, ",") {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}
		who := entryWho(w)
		to, named := change[who]
		if !named {
			words = append(words, w)
			continue
		}
		ok = true
		line.Removed = append(line.Removed, who)
		if to == "" {
			continue
		}
		carried := to
		if _, role, hasRole := strings.Cut(w, ":"); hasRole {
			carried += ":" + strings.TrimSpace(role)
		}
		if e, read := ParseSpaceEntry(carried); read {
			carried = e.String()
		}
		words = append(words, carried)
		line.Added = append(line.Added, carried)
	}
	return words, ok
}

// takeOutEntries: every entry naming one of names ("member", "@ops") taken out
// of every space's list (rewriteEntries), stopping at the first error.
func (wk *Wiki) takeOutEntries(by string, names []string) error {
	change := map[string]string{}
	for _, n := range names {
		change[n] = ""
	}
	return wk.rewriteEntries(by, change, true)
}

// entriesAfter: what a change of the settings does to the spaces' lists
// once it is written: the entries of the names it ended (gone) taken out,
// but those of a group renamed (renamed: old → new name, the new one a
// group there is after) carried to its new name. What can't be written is
// logged: such an entry names no one, so it counts for no one, and the next
// user or group of that name has it taken out first.
func (wk *Wiki) entriesAfter(by string, gone []string, renamed map[string]string, after *Settings) {
	change := map[string]string{}
	is := entryNames(after)
	for _, n := range gone {
		change[n] = ""
		if g, ok := strings.CutPrefix(n, "@"); ok && renamed[g] != "" && is["@"+renamed[g]] {
			change[n] = "@" + renamed[g]
		}
	}
	if err := wk.rewriteEntries(by, change, false); err != nil {
		Logf("the spaces' member lists that name %s can't all be changed (%v): what is left names no one, and counts for no one", strings.Join(gone, ", "), err)
	}
}

// GroupSpacesSeen: the titles of the spaces whose member list names the
// group (an entry that is read: spaceBook's), those user is in alone, A–Z
// by name, for the Groups page: no space is named to anyone outside it.
func (wk *Wiki) GroupSpacesSeen(user Asker, group string) []string {
	var out []string
	book := wk.Settings().spaces
	if book == nil {
		return nil
	}
	for _, name := range book.byGroup[group] {
		if p, ok := wk.PlaceAt(SpaceFolder(name)); ok && p.Sees(wk, user) {
			out = append(out, book.space(name).Title)
		}
	}
	return out
}
