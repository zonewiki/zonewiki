// Who is in a place as the settings say it (docs/spec/users.md): a place's
// member list (MembersIn: MemberList), the ways of being in it
// (Membership), who a group is, and the people of each place, worked out
// once for a set of settings (Settings.People). Who is asking, and what a
// connection was given less, are the wiki's (internal/access/membership.go,
// member), which asks here.

package people

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"zonewiki/internal/asker"
	"zonewiki/internal/place"
)

// Membership: how an asker is in a place, which member answers: the
// question is who is in a place as what, so its answer names the way of
// being in one rather than saying yes or no: as a member, who sees and
// writes what is kept there, or as an owner, who also says who is in it
// (the highest role of the entries that take them in), or as a reader, who
// sees what a member sees and changes nothing there. A door asks in(),
// writes() or owns().
type Membership int

const (
	NotIn        Membership = iota // the zero value: not in the place, which is then no place of theirs
	AsReader                       // in it to read alone: as one its list takes in to read (reads), and in the space Make private ended its owner
	AsEndedOwner                   // not in it: a closed space, which nobody opens, by one its list takes in as an owner: who may reopen it (RestoredBy) and sees nothing of it until then
	AsMember                       // in it: what is kept there is theirs to see (and to write, where they write at all)
	AsOwner                        // in it as an owner: who says who is in it

	// asArchivedOwner: in an archived space as one its list takes in as
	// an owner: who manages it (OwnedBy: its list, its title, Unarchive,
	// ending it) and writes nothing in it.
	asArchivedOwner
)

// In: the asker is in the place, as whatever; a closed space's owner isn't
// (AsEndedOwner).
func (m Membership) In() bool { return m != NotIn && m != AsEndedOwner }

// Owns: the asker is in the place as an owner, an archived space's too,
// who says who is in it and writes nothing there (writes).
func (m Membership) Owns() bool { return m == AsOwner || m == asArchivedOwner }

// Writes: the asker is in the place to write there, as a member or an
// owner: not to read alone (AsReader), nor as an archived
// space's owner (asArchivedOwner).
func (m Membership) Writes() bool { return m == AsMember || m == AsOwner }

// MembershipAs: the way of being in a place that the role r gives: reads
// a reader, writes a member, owns an owner; no role none.
func MembershipAs(r SpaceRole) Membership {
	switch r {
	case SpaceReads:
		return AsReader
	case SpaceWrites:
		return AsMember
	case SpaceOwns:
		return AsOwner
	}
	return NotIn
}

// MemberEntry: one entry of a place's member list (Members): who it
// takes in (everyone, a user by name, a group's members, every user, the
// admins) and as what. Its zero value takes in no one and covers nothing.
type MemberEntry struct {
	who  entryKind
	name string    // the user (aUser) or the group (aGroup), else ""
	role SpaceRole // what it lets them do there
}

// entryKind: whom a member list's entry takes in.
type entryKind int

const (
	noEntry   entryKind = iota // the zero value: no one
	anyone                     // every asker: a user, a visitor, Zonewiki itself (the main space's everyone alone)
	aUser                      // the user of that name
	aGroup                     // who is in the group (the settings' MemberOf)
	everyUser                  // every user of the wiki, those who join later too: a made space's everyone, never a visitor
	theAdmins                  // whoever has the admin role
)

// MemberList: a place's member list (Members): its entries, and for
// a made space's and the main space's, the lookups that answer who is in
// it at the size of a company (by a user's name, by a group's), and that
// no account that can't be used is in it.
type MemberList struct {
	entries []MemberEntry
	made    bool                 // a made space's list: no one is in it whose account is disabled or waits for approval, nor anyone without one
	main    bool                 // the main space's list: no one is in it whose account is disabled or waits for approval; its everyone takes in who has none too
	closed  bool                 // an ended space's: no one is in it (MembershipIn)
	half    bool                 // one Make private ended: closed for good, its owner still reads it
	users   map[string]SpaceRole // a made space's user entries, by the name; nil for any other list
	groups  map[string]SpaceRole // a made space's group entries, by the group
	words   []MemberEntry        // the entries the lookups don't hold (everyone, admins; all of a list without them)

	// archived: an archived space's: who it takes in reads alone, its
	// owners managing it (asArchivedOwner); the one place the file's
	// archived is turned into what people may do (MembershipIn).
	archived bool
}

// Entries: the list's entries as written (Members): shared, read, never
// changed.
func (l MemberList) Entries() []MemberEntry { return l.entries }

// Closed: the list is an ended space's (closed).
func (l MemberList) Closed() bool { return l.closed }

// Archived: the list is an archived space's (archived).
func (l MemberList) Archived() bool { return l.archived }

// Role: what the entry lets whom it takes in do.
func (e MemberEntry) Role() SpaceRole { return e.role }

// Anyone: the entry takes in every asker (anyone: the main space's
// everyone).
func (e MemberEntry) Anyone() bool { return e.who == anyone }

// Fact: the entry as a move's facts write it (memberFacts): whom it takes
// in, the name and the role, as numbers and a quoted name ("2:\"bob\":1").
func (e MemberEntry) Fact() string { return fmt.Sprintf("%d:%q:%d", e.who, e.name, e.role) }

// Word: the entry as a member list writes it, without its role ("bob",
// "@family", "everyone", "admins"); "" for one that takes in no one.
func (e MemberEntry) Word() string {
	switch e.who {
	case anyone, everyUser:
		return place.EveryoneEntry
	case theAdmins:
		return place.AdminsEntry
	case aGroup:
		return "@" + e.name
	}
	return e.name
}

// fixedList: a member list of these entries alone, worked out from a
// place, without lookups.
func fixedList(entries ...MemberEntry) MemberList {
	return MemberList{entries: entries, words: entries}
}

// ListOf: a space's member list, as its file says it (spacefile.go): the
// entries that were read, each as the kind it names, with the lookups;
// none for a file that can't be read, so the space is no one's. A made
// space that is ended keeps its list as it stood, closed: no one is in it, and its
// owners alone may reopen it; of one Make private ended its owner still
// reads (MembershipIn) what it keeps (its history, its Deleted Pages) and changes
// nothing there. A made space that is archived keeps its list too, every
// entry read alone, its owners still managing it (MembershipIn); a file
// that can't be read is no one's, archived or not.
// The main space's everyone takes in every asker (anyone: a public wiki's
// visitor, Zonewiki itself) but a user whose account can't be used; a made
// space's every user of the wiki.
func ListOf(sp Space) MemberList {
	main := sp.Name == place.MainSpaceFile
	l := MemberList{made: !main, main: main, closed: sp.Ended && !main, half: sp.EndedPrivate, archived: sp.Archived && !main,
		users: map[string]SpaceRole{}, groups: map[string]SpaceRole{}}
	every := everyUser
	if main {
		every = anyone
	}
	if sp.Broken != "" {
		return l
	}
	for _, e := range sp.Entries {
		group, isGroup := strings.CutPrefix(e.Who, "@")
		switch {
		case e.Who == place.EveryoneEntry:
			l.words = append(l.words, MemberEntry{every, "", e.Role})
		case e.Who == place.AdminsEntry:
			l.words = append(l.words, MemberEntry{theAdmins, "", e.Role})
		case isGroup:
			l.entries = append(l.entries, MemberEntry{aGroup, group, e.Role})
			l.groups[group] = max(l.groups[group], e.Role)
			continue
		default:
			l.entries = append(l.entries, MemberEntry{aUser, e.Who, e.Role})
			l.users[e.Who] = max(l.users[e.Who], e.Role)
			continue
		}
		l.entries = append(l.entries, l.words[len(l.words)-1])
	}
	return l
}

// MembersIn: members under the settings s, which a whole move reads once
// (WatchesMoved).
func (s *Settings) MembersIn(p place.Place) (list MemberList, ok bool) {
	switch p.Kind {
	case place.OfEveryone:
		if s == nil { // no settings yet: a text function's test, where no one is in it
			return MemberList{main: true}, true
		}
		if k := s.spaces.MainKept(); k != nil {
			return k.list, true
		}
		return MemberList{main: true}, true
	case place.OfUser:
		return fixedList(MemberEntry{aUser, p.Name, SpaceOwns}), true
	case place.OfGuide:
		l := fixedList(MemberEntry{everyUser, "", SpaceReads}, MemberEntry{theAdmins, "", SpaceWrites})
		l.made = true
		return l, true
	case place.OfSpace:
		if k := s.spaces.Space(p.Name); k != nil {
			return k.list, true
		}
		return MemberList{made: true}, true
	case place.OfTask:
		return MemberList{}, false
	}
	return MemberList{}, true
}

// takesIn: the entry takes user in: everyone any asker (a visitor, and
// Zonewiki itself, which has no name, too); a user the asker of that name;
// every user a user of the wiki; the admins whoever is an admin (and not
// disabled). A group's entry is never asked: RoleIn looks its people up
// (the list's groups), and no list holds one among its words.
func (e MemberEntry) takesIn(s *Settings, name string) bool {
	switch e.who {
	case anyone:
		return true
	case aUser:
		return e.name == name
	case everyUser:
		return s.Users[name] != nil
	case theAdmins:
		return s.IsAdmin(name)
	}
	return false
}

// RoleIn: the highest role of the entries of l that take the user of that
// name in under the settings s, none where none does: in a made space's
// list none for whom no account of the wiki is (a visitor, Zonewiki
// itself), and in a made space's and the main space's none whose account
// is disabled or waits for approval, whatever names them. A lookup each
// for their name and their groups, and the few entries that are words.
// The settings needn't be those in effect: who a list took in before a
// change of the settings (logPeopleMoved).
func (l MemberList) RoleIn(s *Settings, name string) SpaceRole {
	switch u := s.Users[name]; {
	case l.made && (u == nil || u.Disabled), l.main && u != nil && u.Disabled:
		return 0
	}
	best := l.users[name]
	if len(l.groups) > 0 {
		for _, g := range s.GroupsOf(name) {
			best = max(best, l.groups[g])
		}
	}
	for _, e := range l.words {
		if e.takesIn(s, name) {
			best = max(best, e.role)
		}
	}
	return best
}

// peopleChange: what a change of the settings from before to after does
// to the people of the groups and to who is an admin, worked out once for
// every space's list (PeopleMoved, logPeopleMoved): every user before or
// after, A–Z, whether who is an admin changes, and the groups (by the name
// before and after, a renamed one's differing) whose people do.
type peopleChange struct {
	before, after *Settings
	users         []string
	admins        bool
	groups        map[[2]string]bool
	was, now      *settingsPeople
}

// NewPeopleChange: the change from before to after (peopleChange).
func NewPeopleChange(before, after *Settings) *peopleChange {
	c := &peopleChange{before: before, after: after, groups: map[[2]string]bool{}, was: before.People(), now: after.People()}
	seen := map[string]bool{}
	for _, s := range []*Settings{before, after} {
		for u := range s.Users {
			seen[u] = true
		}
	}
	c.users = slices.Sorted(maps.Keys(seen))
	c.admins = !slices.Equal(c.was.where(before.IsAdmin), c.now.where(after.IsAdmin))
	return c
}

// groupMoved: who is in the group old before the change isn't who is in
// the group now after it (MemberOf: the same users, who can use the wiki).
func (c *peopleChange) groupMoved(old, now string) bool {
	k := [2]string{old, now}
	moved, ok := c.groups[k]
	if !ok {
		moved = !slices.Equal(c.was.groups[old], c.now.groups[now])
		c.groups[k] = moved
	}
	return moved
}

// MovesAny: the change moves someone into or out of some group (renamed:
// old → new name, the new one compared with the old) or the admins, so a
// list may be touched; else no list is.
func (c *peopleChange) MovesAny(renamed map[string]string) bool {
	if c.admins {
		return true
	}
	for _, g := range slices.Concat(slices.Sorted(maps.Keys(c.was.groups)), slices.Sorted(maps.Keys(c.now.groups))) {
		if c.groupMoved(g, g) {
			return true
		}
	}
	for old, now := range renamed {
		if c.groupMoved(old, now) {
			return true
		}
	}
	return false
}

// PeopleMoved: whom the change c brings into a space's list, read as was
// before it and as now after it (cameIn), and whom it takes out of it
// (left), A–Z, where an entry of it that names no one user is touched: a
// group whose people change (one named, or one a group named is made of,
// as GroupsOf counts both), or admins where who is an admin changes.
// Nothing for a list whose such entries take in the same people, nor for
// one that names users alone.
func PeopleMoved(c *peopleChange, was, now Space) (cameIn, left []string) {
	touched := false
	for i, e := range now.Entries {
		g, isGroup := strings.CutPrefix(e.Who, "@")
		old, _ := strings.CutPrefix(was.Entries[i].Who, "@")
		touched = touched || isGroup && c.groupMoved(old, g) || !isGroup && e.Who == place.AdminsEntry && c.admins
	}
	if !touched {
		return nil, nil
	}
	then, list := ListOf(was), ListOf(now)
	for _, u := range c.users {
		in := c.before.Users[u] != nil && MembershipAs(then.RoleIn(c.before, u)).In()
		switch is := c.after.Users[u] != nil && MembershipAs(list.RoleIn(c.after, u)).In(); {
		case is && !in:
			cameIn = append(cameIn, u)
		case in && !is:
			left = append(left, u)
		}
	}
	return cameIn, left
}

// MembershipIn: how the list l takes in the user of that name under the
// settings s (RoleIn): what member answers once the asker's limits are
// read, and for a user asked as themselves all it answers (UserIn).
// readsOnly: to read alone at most (a connection without the main space,
// at the wiki's guide). A closed list (an ended space's) takes in no one,
// its owners told apart as who may reopen it (AsEndedOwner, not In); one
// Make private ended its owner, to read alone: on SQLite the private
// space's past lies there. An archived space's to read alone too, its owners as who manage it.
func (l MemberList) MembershipIn(s *Settings, name string, readsOnly bool) Membership {
	role := l.RoleIn(s, name)
	if readsOnly {
		role = min(role, SpaceReads)
	}
	switch m := MembershipAs(role); {
	case l.half && m.Owns():
		return AsReader
	case l.half:
		return NotIn
	case l.closed && m.Owns():
		return AsEndedOwner
	case l.closed:
		return NotIn
	case l.archived && m.Owns():
		return asArchivedOwner
	case l.archived && m.In():
		return AsReader
	default:
		return m
	}
}

// UserIn: the list l, a place's (Members), takes in the user of that name
// under the settings s, asked as themselves: member's answer for
// AsUser(name), who has every limit open, for a user the settings know.
// What a place's people are (PlaceSeers) and whom a watch follows to it
// (signedIn, WatchesMoved), so the two can't come apart.
func (l MemberList) UserIn(s *Settings, name string) bool {
	return s.Users[name] != nil && l.MembershipIn(s, name, false).In()
}

// ClosedIn: closed under the settings s.
func (s *Settings) ClosedIn(p place.Place) bool {
	list, ok := s.MembersIn(p)
	return ok && list.closed
}

// TasksClosed: under the settings s nobody sees or writes the tasks and
// lists kept at p, nor does a start file them, nor is any of its uploads
// served or written (UploadPath): p is an ended space (nobody
// sees its lists until it is reopened), or a space whose
// file can't be read, so whether it is ended isn't known.
func (s *Settings) TasksClosed(p place.Place) bool {
	if p.Kind != place.OfSpace || s == nil {
		return false
	}
	k := s.spaces.Space(p.Name)
	return k != nil && (k.Ended || k.Broken != "")
}

// ReadByNoOne: no one reads what is kept at p: its list takes in no one
// (Members): no one's (spaces/~/name of a removed user, a folder that is no
// space's), a made space without a file. A move's links aren't written
// there (LinksInto), though such a place is within a main space with
// everyone in it (Within).
func (s *Settings) ReadByNoOne(p place.Place) bool {
	list, ok := s.MembersIn(p)
	return ok && !list.main && len(list.entries) == 0
}

// UsersWhere: the users of the settings s who can sign in (not disabled)
// of whom in says yes, each asked as themselves, A–Z: of a place without a
// member list, who is in it and who writes there (PlacePeople: a task's
// files).
func UsersWhere(s *Settings, in func(user asker.Asker) bool) []string {
	return s.People().where(func(name string) bool { return in(asker.User(name)) })
}

// PeopleWhere: the people of a place without a member list under the
// settings s (PlacePeople): the users who can sign in of whom sees says
// yes, and those of them of whom writes does, each asked as themselves,
// A–Z, worked out on every call.
func PeopleWhere(s *Settings, sees, writes func(user asker.Asker) bool) PeopleOf {
	return PeopleOf{in: UsersWhere(s, sees), writers: UsersWhere(s, writes)}
}

// settingsPeople: who is in what under one set of settings, worked out
// from them once and kept on them (Settings.people): the users who can
// sign in, A–Z; each group's people (MemberOf); and each place's people,
// writers and owners (PlacePeople), each the first time it is asked. Nothing here
// is read from anywhere but the settings it was made of, the spaces' files
// as they read them (Settings.spaces) included, and the settings are never
// changed once made: a reload, a change of a space's file, a user disabled
// are new settings, with nothing worked out yet. So none of it can say
// what the settings it is asked with don't (madeOf). Where a member list
// can't be read its place takes in no one (ListOf), so its people are
// none here too.
type settingsPeople struct {
	of     *Settings           // the settings it was made of
	spaces *spaceBook          // their spaces' files, as they were then
	users  map[string]*User    // their users, as they were then
	partOf map[string][]string // their groups of groups (JoinGroups), as they were then
	count  int                 // how many users they had then
	live   []string            // the users who can sign in (not disabled), A–Z
	groups map[string][]string // each group's people (GroupsOf), A–Z

	mu     sync.Mutex
	places map[place.Place]PeopleOf // each place the settings know asked about so far (PlacePeople, kept)
}

// PeopleOf: a place's people (in), those of them whose role there writes
// (writers: members and owners, not who reads alone; an ended space's as
// its roles say, so its tasks stay whose they were) and those it takes in
// as owners (owners), A–Z, as PlacePeople gives them: shared, never changed.
type PeopleOf struct {
	in, writers, owners []string
}

// In: the place's people, A–Z: shared, read, never changed.
func (o PeopleOf) In() []string { return o.in }

// Writers: those of the place's people whose role there writes, A–Z:
// shared, read, never changed.
func (o PeopleOf) Writers() []string { return o.writers }

// Owners: those of the place's people it takes in as owners, A–Z: shared,
// read, never changed.
func (o PeopleOf) Owners() []string { return o.owners }

// peopleMemo: where the settings keep their settingsPeople, made with them
// (LoadSettings) and anew for a copy that changes them (WithSpaceBook,
// WithUsers); settings made without one work it out on every call.
type peopleMemo struct {
	mu    sync.Mutex
	facts *settingsPeople
}

// People: the settings' settingsPeople, made the first time it is asked
// for and kept (peopleMemo); made anew where what is kept wasn't made of
// these settings as they are now (madeOf: settings copied with the memo of
// another, or a test's that changed the users or groups in place).
func (s *Settings) People() *settingsPeople {
	if s.memo == nil {
		return newSettingsPeople(s)
	}
	s.memo.mu.Lock()
	defer s.memo.mu.Unlock()
	if f := s.memo.facts; f != nil && f.madeOf(s) {
		return f
	}
	s.memo.facts = newSettingsPeople(s)
	return s.memo.facts
}

// newSettingsPeople: what settingsPeople works out of s at once: the users
// who can sign in, and each group's people.
func newSettingsPeople(s *Settings) *settingsPeople {
	f := &settingsPeople{of: s, spaces: s.spaces, users: s.Users, partOf: s.partOf, count: len(s.Users),
		groups: map[string][]string{}, places: map[place.Place]PeopleOf{}}
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		if s.Users[name].Disabled {
			continue
		}
		f.live = append(f.live, name)
		for _, g := range s.GroupsOf(name) {
			f.groups[g] = append(f.groups[g], name)
		}
	}
	return f
}

// madeOf: f was made of s as s is: the same settings, with the same spaces'
// files, users and groups of groups.
func (f *settingsPeople) madeOf(s *Settings) bool {
	return f.of == s && f.spaces == s.spaces && f.count == len(s.Users) && sameMap(f.users, s.Users) && sameMap(f.partOf, s.partOf)
}

// sameMap: a and b are one map (or both nil).
func sameMap[V any](a, b map[string]V) bool {
	return reflect.ValueOf(a).UnsafePointer() == reflect.ValueOf(b).UnsafePointer()
}

// where: the users who can sign in of whom in says yes, A–Z.
func (f *settingsPeople) where(in func(name string) bool) []string {
	var out []string
	for _, name := range f.live {
		if in(name) {
			out = append(out, name)
		}
	}
	return out
}

// Place: the people of p, whose member list is list (p.MembersIn(f.of)):
// the users who can sign in whom the list takes in, asked as themselves
// (UserIn), those of them its roles let write and those it takes in as
// owners; worked out the first time p is asked about. Kept only for a place the settings know (kept), so what
// is kept can't grow with the names asked about.
func (f *settingsPeople) Place(p place.Place, list MemberList) PeopleOf {
	f.mu.Lock()
	got, ok := f.places[p]
	f.mu.Unlock()
	if ok {
		return got
	}
	got = f.Listed(list)
	if !f.Kept(p) {
		return got
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if kept, ok := f.places[p]; ok {
		return kept
	}
	f.places[p] = got
	return got
}

// Listed: the people a member list takes in (the users who can sign in,
// asked as themselves: UserIn), those of them its roles let write and
// those it takes in as owners, A–Z, worked out on every call: a place's
// (place, which keeps them) or a list not written yet (ListPeople).
func (f *settingsPeople) Listed(list MemberList) (got PeopleOf) {
	got.in = f.where(func(name string) bool { return list.UserIn(f.of, name) })
	for _, name := range got.in {
		if MembershipAs(list.RoleIn(f.of, name)).Writes() {
			got.writers = append(got.writers, name)
		}
		if list.MembershipIn(f.of, name, false).Owns() {
			got.owners = append(got.owners, name)
		}
	}
	return got
}

// Kept: p is a place the settings know, whose people are kept: the main
// space, the wiki's guide, a user's own, a space there is a file of.
func (f *settingsPeople) Kept(p place.Place) bool {
	switch p.Kind {
	case place.OfEveryone, place.OfGuide:
		return true
	case place.OfUser:
		return f.of.Users[p.Name] != nil && (p.Space == "" || f.spaces.PrivateSpace(p.Name, p.Space))
	case place.OfSpace:
		return f.spaces.Space(p.Name) != nil
	}
	return false
}

// WithinIn: Within under the settings s, which a move asks of its mover's
// (SettingsUnder: Share…'s, with the made space it moves into).
func (s *Settings) WithinIn(p, q place.Place) bool {
	outer, _ := s.MembersIn(q)
	if slices.ContainsFunc(outer.entries, func(o MemberEntry) bool { return o.who == anyone }) {
		return true
	}
	if p == q && (p.Kind == place.OfSpace || p.Kind == place.OfEveryone) {
		return true // a move inside a space's folder takes the page from no one, whatever its list says
	}
	inner, ok := s.MembersIn(p)
	if !ok || len(inner.entries) == 0 {
		return false
	}
	for _, e := range inner.entries {
		if !slices.ContainsFunc(outer.entries, func(o MemberEntry) bool { return o.covers(s, e) }) {
			return false
		}
	}
	return true
}

// covers: whoever the entry inner takes in, now or whoever joins, e takes
// in too: everyone (the main space's) covers every entry; every user (a made
// space's everyone) every entry but everyone's, which takes in visitors
// and Zonewiki itself; the admins themselves and a user while that user is
// an admin (IsAdmin); a group itself, the groups it is made of (groupIn)
// and a user while that user is in it (MemberOf); a user only themselves;
// an entry of no kind (the zero value) nothing, and only everyone covers
// it.
func (e MemberEntry) covers(s *Settings, inner MemberEntry) bool {
	switch e.who {
	case anyone:
		return true
	case everyUser:
		return slices.Contains([]entryKind{aUser, aGroup, everyUser, theAdmins}, inner.who)
	case theAdmins:
		return inner.who == theAdmins || inner.who == aUser && s.IsAdmin(inner.name)
	case aUser:
		return inner.who == aUser && inner.name == e.name
	case aGroup:
		switch inner.who {
		case aGroup:
			return inner.name == e.name || s.groupIn(inner.name, e.name)
		case aUser:
			return s.MemberOf(inner.name, e.name)
		}
	}
	return false
}
