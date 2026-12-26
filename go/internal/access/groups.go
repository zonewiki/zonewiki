// Groups (docs/spec/users.md, Groups): a group is a named set of people
// and nothing else: it has no folder, no pages and no lists of its own. A
// space's member list may name it (@dev), and then whoever is in it is in
// that space (spacefile.go, membership.go). Whoever may write makes one, of
// named people, without an admin: they are its owner (owners in its
// [group …] section), and its owners say who is in it and what it is
// called. An admin manages every group there, also what it includes (a
// group made of groups). Who is in a group is still said in one place, on
// the users (groups in their sections): an owner's change writes it there,
// for their group alone, as an admin's does for any. A rename carries the
// group's name into every space's list that names it, and an end takes it
// out of them, in the same change of the settings file (saveConfig,
// spaces' spaceentries.go). This file says who may and which names are
// taken; the operations are spaces' groupops.go's, the Groups page
// (/groups) groupsweb.go's.

package access

import (
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/tasksyntax"
)

// KnownGroups: every group there is: someone is in it, it has a section
// (what it includes, its owners, even with nobody in it), or a group is
// said to include it. What a field takes as a group's name is one of these
// (GroupsNamed).
// Open to the doors: the names a group's field completes from, which are no
// secret among users.
//
//zone:door
func KnownGroups(s *people.Settings) []string {
	out := s.Groups()
	more := tasksyntax.SortedKeys(s.Owners)
	for _, in := range s.Includes {
		more = append(more, in...)
	}
	for _, g := range more {
		if !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return out
}

// GroupsNamed: the groups text names, each one of those given (a field
// takes only a group there is), or why not.
// Open to the doors: it reads what was typed into a field, and gives
// nothing.
//
//zone:door
func GroupsNamed(text string, known []string) ([]string, error) {
	named, bad := people.ParseGroups(text)
	if bad != "" {
		return nil, refusal.RefuseSaid(refusal.RefusedInvalid, people.GroupNameWhy(bad))
	}
	for _, g := range named {
		if !slices.Contains(known, g) {
			return nil, refusal.Refuse(msgNoGroup, g)
		}
	}
	return named, nil
}

// MayMakeGroup: user may make a group: a user who may write (no viewer,
// not disabled).
// Open to the doors: the question itself of who may make a group.
//
//zone:door
func (ac *Access) MayMakeGroup(s *people.Settings, user Asker) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !ac.IsViewer(s, user.Name)
}

// GroupNameTaken: a group goes by the name already, so a new group (or one
// renamed) can't take it: someone is in it, it has a section, or a group
// is said to include it (KnownGroups). Nothing else keeps a group's name:
// a group has no folder, so neither a folder in spaces/ nor its history is
// the group's, and what the history holds there is read by who is in the
// made space of that name (HistoryPlaceOf), whichever groups there are. An
// entry of a space's list that already names it is taken out when the
// group is made (saveConfig), so the new group is in no space by its name
// alone. The names of the groups are no secret among a wiki's users (a
// field completes from them), so saying "taken" tells nothing new.
// Open to the doors: the names of groups are no secret, so a form may say
// one is taken.
//
//zone:door
func GroupNameTaken(s *people.Settings, name string) bool {
	return slices.Contains(KnownGroups(s), name)
}

// GroupTakenMsg: what who asks for a name that is taken is told.
// Open to the doors: the words of a form's refusal.
//
//zone:door
func GroupTakenMsg(name string) said.Said {
	return msgGroupNameTaken.With(name)
}

// OneGroupName: the one group's name text names, or why it is none: also
// a name no group may have (GroupNameKept).
// Open to the doors: it reads what was typed into a field, and gives
// nothing.
//
//zone:door
func OneGroupName(text string) (string, error) {
	named, bad := people.ParseGroups(text)
	if people.NoGroupsName(bad) {
		return "", refusal.RefuseSaid(refusal.RefusedInvalid, people.GroupNameWhy(bad))
	}
	if bad != "" || len(named) != 1 {
		return "", refusal.Refuse(people.MsgGroupNameInvalid, strings.TrimSpace(text), people.MsgGroupNameRule.With())
	}
	if people.GroupNameKept(named[0]) {
		return "", refusal.RefuseAs(refusal.RefusedInvalid, MsgGroupNameKept, named[0])
	}
	return named[0], nil
}

// UsersNamed: the users text names, or the first that is none.
func UsersNamed(s *people.Settings, text string) ([]string, error) {
	names, bad := people.ParseNames(text)
	if bad == "" {
		for _, n := range names {
			if s.Users[n] == nil {
				bad = n
				break
			}
		}
	}
	if bad != "" {
		return nil, refusal.Refuse(MsgGroupNotUser, bad)
	}
	return names, nil
}

// MayLeave: user may take themselves out of group: its name is on them
// (who is in it by way of a group it includes leaves that one), it has
// owners (a group without is an admin's, and who is in it is the admin's
// to say), and they don't manage it (who does has Manage…, where a group
// keeps an owner). A viewer changes nothing.
// Open to the doors: the question itself of who may leave a group.
//
//zone:door
func (ac *Access) MayLeave(s *people.Settings, user Asker, group string) bool {
	u := s.Users[user.Name]
	return u != nil && !u.Disabled && !user.ReadOnly && !ac.IsViewer(s, user.Name) && slices.Contains(u.Groups, group) &&
		len(s.Owners[group]) > 0 && !ac.ManagesGroup(s, user.Name, group)
}

// GroupKept: why the group can't be removed by user yet (nil: it can):
// another group includes it and user is no admin (what a group is made of
// is an admin's), under s and the sets a write is asked under (AdminWrites).
// Open to the doors: the question itself of whether a group may be removed,
// answered with why not.
//
//zone:door
func (ac *Access) GroupKept(s *people.Settings, user Asker, group string) error {
	if s.IsAdmin(user.Name) && ac.AdminWrites(user) {
		return nil
	}
	for _, g := range tasksyntax.SortedKeys(s.Includes) {
		if slices.Contains(s.Includes[g], group) {
			return refusal.RefuseAs(refusal.RefusedConflict, msgGroupIncludedIn, g, group, g)
		}
	}
	return nil
}
