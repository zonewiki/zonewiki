// A group's id (id in its [group …] section, docs/spec/users.md): which
// group it is, whatever it is called. A name can come to be another
// group's, by a rename or once its group is removed; an id never does. It
// is no secret and opens nothing. Read here (groupIDs), warned of where it
// can't be one (GroupIDLines), and written (GiveGroupIDs, which every write
// of the settings file asks: spaces' saveConfig).

package people

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/settingsfile"
)

// groupIDKey: the key of a group's section that says its id.
const groupIDKey = "id"

// groupIDRE: an id as newGroupID makes it.
var groupIDRE = regexp.MustCompile(`^[0-9a-f]{16}$`)

// newGroupID: a fresh id, 8 random bytes.
func newGroupID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// groupIDs: the ids of the file's groups, by the group's name, and why the
// id of any other is none (faults, by its name too): it hasn't the form, or
// several sections say it (one copied by hand), and then it is the id of none of them.
// An absent or empty one is in neither: a group made before ids has none.
func groupIDs(f *settingsfile.File) (ids, faults map[string]string) {
	ids, faults = map[string]string{}, map[string]string{}
	holders := map[string][]string{}
	for _, g := range f.Groups {
		if id := g.Values[groupIDKey].Value; id != "" {
			holders[id] = append(holders[id], g.Name)
		}
	}
	for id, groups := range holders {
		for _, g := range groups {
			switch {
			case !groupIDRE.MatchString(id):
				faults[g] = "isn't 16 digits of 0-9 and a-f"
			case len(groups) > 1:
				faults[g] = "is in several sections (" + strings.Join(groups, ", ") + ")"
			default:
				ids[g] = id
			}
		}
	}
	return ids, faults
}

// GroupIDLines: a warning for each group whose id in the file is none
// (groupIDs), A–Z by name: its line, and never what it says, which may be
// anything pasted there. No error, as nothing opens by an id, and the next
// write of the file gives the group a new one (GiveGroupIDs).
func GroupIDLines(s *Settings) []string {
	if s.from == nil {
		return nil
	}
	var lines []string
	_, faults := groupIDs(s.from)
	for _, name := range slices.Sorted(maps.Keys(faults)) {
		lines = append(lines, fmt.Sprintf("%s line %d: [group %s]'s id %s, so it counts as none. "+
			"The next change of the settings by Zonewiki gives the group a new one", ConfigName(),
			s.from.Group(name).Values[groupIDKey].Line, name, faults[name]))
	}
	return lines
}

// GiveGroupIDs writes a fresh id into f for each group of made (those a
// change makes, a renamed one's new name among them) that has none it can
// use, in a section of its own where it has none, and for each group whose
// id is none (groupIDs), in the file as f was read or as it is now: of an
// id copied by hand every holder gets another, though the change took the
// copy out, since a form opened before may mean either. Nor does a group
// made by the name of one that ended take over an id left in the file.
func GiveGroupIDs(f *settingsfile.File, made []string) error {
	read, err := ParseConfig(f.Read)
	if err != nil {
		return err
	}
	now, err := ParseConfig(f.Text())
	if err != nil {
		return err
	}
	spent := map[string]bool{} // the ids no group may keep
	_, faults := groupIDs(read)
	for name := range faults {
		spent[read.Group(name).Values[groupIDKey].Value] = true
	}
	for _, name := range made { // no group by the file as read, so an id there is of one that ended
		if g := read.Group(name); g != nil {
			spent[g.Values[groupIDKey].Value] = true
		}
	}
	delete(spent, "")
	ids, faults := groupIDs(now)
	for _, g := range now.Groups {
		if faults[g.Name] != "" || spent[ids[g.Name]] {
			ids[g.Name] = newGroupID()
			f.SetGroup(g.Name, groupIDKey, ids[g.Name])
		}
	}
	for _, name := range made {
		if ids[name] == "" {
			f.SetGroup(name, groupIDKey, newGroupID())
		}
	}
	return nil
}

// EndedGroups: the groups of the file f, which has the users
// users and whose groups include includes, that only a section with their id is left of, in its order: it says nothing
// else, and no user's groups and no group's includes names the group. Such a
// section says which group it was, not that there is one, so the settings
// don't have it (LoadSettings), and the next write takes it out.
func EndedGroups(f *settingsfile.File, users map[string]*User, includes map[string][]string) []string {
	named := map[string]bool{}
	for _, u := range users {
		for _, g := range u.Groups {
			named[g] = true
		}
	}
	for _, in := range includes {
		for _, g := range in {
			named[g] = true
		}
	}
	var out []string
	for _, g := range f.Groups {
		if _, set := g.Values[groupIDKey]; set && len(g.Values) == 1 && !named[g.Name] {
			out = append(out, g.Name)
		}
	}
	return out
}
