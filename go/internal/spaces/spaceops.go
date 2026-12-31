// Making, managing, leaving and closing a space (docs/spec/users.md, Making
// and managing a space): the operations the Spaces page (/spaces, spacesweb.go) and the
// command zonewiki space ask, each with the place it changes. Whoever may
// write makes a space and owns it; its owners, and an admin who isn't in
// it, change its member list and title and close it; its owners alone mark
// it listed (SpaceListedOp); whoever its list names leaves it. Every one of these is a write, so a viewer who owns, or a
// connection that only reads, changes nothing. A space keeps an owner: no
// change leaves its list without an entry that owns. A change that takes
// the space from anyone, or shows it to anyone new, is asked first
// (AskError), and so are closing it and reopening it.
//
// A space's name is its folder (dev/, a repository of its own where each space is a store) and the path its history is read under, so
// it is taken for good (SpaceNameTaken): a closed space keeps its file,
// with ended = yes, its list as it stood (ListOf) and everything in it, and
// nobody opens it, until an owner of it or an admin reopens it
// (RestoreSpaceOp). The file is written first and
// the folder after, so a stop in between leaves a space without pages,
// never pages without their space. To anyone who isn't in a space and
// isn't an admin it is not there: every refusal about one reads as for a
// space that isn't.
//
// This file says who manages a space (ManagesSpace, spaceToManage, and
// spaceToEdit under its file's lock) and changes its title, whether it is
// listed and whether it is archived. Its name is spacename.go's, making it
// spacemake.go's, its member list, and leaving it, spacemembers.go's.
// The file itself, its lookups and the log are access/spacefile.go's; who an
// entry takes in access/membership.go's. Closing and reopening a space is
// spaceend.go's; a private space made, renamed and removed
// spaceprivate.go's.

package spaces

import (
	"cmp"
	"fmt"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// spaceNamedMost: up to how many people a question about a space names;
// more are said by their number ("14 people").
const spaceNamedMost = 8

// peopleSaid: people by their names, more than spaceNamedMost by their
// number, none as nobody.
func peopleSaid(names []string) fmt.Stringer {
	switch {
	case len(names) == 0:
		return access.MsgPlaceWhoNobody.With()
	case len(names) > spaceNamedMost:
		return shared.MsgPeopleCount.With(len(names))
	}
	return tasksyntax.NameList(strings.Join(names, ", "))
}

// managedPlace: the place of the space name as managing it asks: the main
// space's for main (main/), a made space's for a name
// one can have (SpaceName); ok false for any other name.
func managedPlace(name string) (place.Place, bool) {
	switch {
	case name == place.MainSpaceFile:
		return place.Everyone(), true
	case place.SpaceName(name):
		return access.SpacePlace(name), true
	}
	return place.Place{}, false
}

// spaceOf: the space name's file as read: the main space's for main
// (MainSpace), a made space's for any other name (Space).
func (sps *Spaces) spaceOf(name string) (people.Space, bool) {
	if name == place.MainSpaceFile {
		return sps.MainSpace()
	}
	return sps.Space(name)
}

// ManagesSpace: user changes the space name's member list and title and
// ends it: one of its owners (OwnedBy), or an admin, who manages every
// space without being in it, through a connection only the spaces it
// reaches (AdminAt). An ended space is managed by no one: its
// list stays as it stood until it is reopened (RestoreSpaceOp), and
// asked as a write is (UnderBoth).
func (sps *Spaces) ManagesSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	if !ok || !there || sp.Ended {
		return false
	}
	return sps.UnderBoth(user, func(u access.Asker) bool {
		s := sps.SettingsUnder(u)
		list, _ := s.MembersIn(p)
		return !list.Closed() && (sps.AdminAt(u, p) || sps.OwnedBy(p, u))
	})
}

// spaceToManage: the space name as its file says and its place, for user,
// who manages it (ManagesSpace) and may write; to anyone else who isn't in
// it there is no such space, and to one who is but doesn't manage it, or
// changes nothing, the refusal says so. A closed space is said to be closed
// to who may reopen it (RestoresSpace); to its other members it isn't
// there. The space, its title and what user is to it are of one
// set of settings (UnderOneSet).
func (sps *Spaces) spaceToManage(user access.Asker, name string) (sp people.Space, p place.Place, err error) {
	p, _ = managedPlace(name)
	sps.UnderOneSet(user, func(s *people.Settings) {
		var there bool
		sp, there = sps.spaceOf(name)
		if sps.ManagesSpace(user, name) {
			err = sps.CapRefused(user, p)
			return
		}
		switch err = refusal.ErrNotFound; {
		case !there || s.Users[user.Name] == nil:
		case sps.RestoresSpace(user, name):
			err = refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedClosed, sp.Title)
		case sps.Sees(p, user):
			err = refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, sp.Title)
		}
	})
	if err != nil {
		return people.Space{}, place.Place{}, err
	}
	return sp, p, nil
}

// thereAndOpen: nil where the space, whose file is being written, is there
// and open as its file has it (was), read under its lock; else there is no
// such space to change: its file is gone since the settings in effect read
// it, so writing it would make one that holds the change alone, or it was
// closed or deleted for good. An empty file is refused as one that can't be
// read: it may have said that the space is deleted for good, and the change
// alone would read as a whole file; only a list mends it, where the space
// wasn't deleted (mendedByList). The main space is asked as any: what makes its first file
// (WriteMainSpace) doesn't come here.
func (sps *Spaces) thereAndOpen(was people.Space) error {
	switch there, err := sps.SpaceFileThere(was.Name); {
	case err != nil:
		return err
	case !there, was.Ended:
		return refusal.ErrNotFound
	case was.Broken != "":
		return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(was.Name), was.Broken)
	}
	return nil
}

// spaceToEdit: why user doesn't change the space whose file is being
// written, nil where they do: spaceToManage, and asked of the space as its
// file has it too (was), read under its lock: another's change written and
// not in effect yet may have lowered them, taken them off or closed it
// (thereAndOpen). An admin manages it whatever its list says (AdminAt).
func (sps *Spaces) spaceToEdit(user access.Asker, was people.Space) error {
	sp, p, err := sps.spaceToManage(user, was.Name)
	if err == nil {
		err = sps.thereAndOpen(was)
	}
	switch {
	case err != nil:
		return err
	case sps.AdminAt(user, p), sps.inAsRead(user, was).Owns():
		return nil
	case sps.inAsRead(user, was).In():
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, sp.Title)
	}
	return refusal.ErrNotFound
}

// inAsRead: how the list of the space was, as its file has it, takes user
// in, whether it is ended or not; which limits a connection has is asked of
// the settings in effect (spaceToManage, reopens).
func (sps *Spaces) inAsRead(user access.Asker, was people.Space) people.Membership {
	was.Ended = false
	return people.ListOf(was).MembershipIn(sps.Settings(), user.Name, false)
}

// SpaceTitleOp gives the space name the title (its name where empty), for
// user, who manages it.
func (sps *Spaces) SpaceTitleOp(user access.Asker, name, title string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	return sps.SetSpaceTitle(user.Name, name, title, func(was people.Space) error { return sps.spaceToEdit(user, was) })
}

// OwnsSpace: user is one of the owners of the made space name (OwnedBy),
// asked as a write is (UnderBoth), and it isn't ended: who marks it listed. An admin outside it doesn't.
func (sps *Spaces) OwnsSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	if !ok || !there || sp.Ended || name == place.MainSpaceFile {
		return false
	}
	return sps.UnderBoth(user, func(u access.Asker) bool {
		list, _ := sps.SettingsUnder(u).MembersIn(p)
		return !list.Closed() && sps.OwnedBy(p, u)
	})
}

// ListingOn: the wiki shows listed spaces to who isn't in them
// (listed-spaces), under the settings in effect.
func (sps *Spaces) ListingOn() bool {
	s := sps.Settings()
	return s != nil && s.ListedSpaces
}

// SpaceListedOp marks the space name listed, or not, for user, one of its
// owners (OwnsSpace), while the wiki lists spaces (ListingOn). To anyone
// else it is refused as managing it is (spaceToManage), and to an admin
// outside it as for owners only.
func (sps *Spaces) SpaceListedOp(user access.Asker, name string, listed bool) error {
	if err := sps.listedRefused(user, name); err != nil {
		return err
	}
	return sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if err := cmp.Or(sps.spaceToEdit(user, was), sps.listedRefused(user, name)); err != nil {
			return err
		}
		if !sps.inAsRead(user, was).Owns() { // an admin
			return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceListedOwners, was.Title)
		}
		if listed {
			f.Set("", "listed", "yes")
		} else {
			f.Unset("", "listed")
		}
		line.Listed = &listed
		return nil
	})
}

// listedRefused: why user doesn't mark the space name listed, or not
// (SpaceListedOp); nil where they do.
func (sps *Spaces) listedRefused(user access.Asker, name string) error {
	sp, _, err := sps.spaceToManage(user, name)
	switch {
	case err != nil:
		return err
	case name == place.MainSpaceFile:
		return refusal.Refuse(msgSpaceListedMain)
	case !sps.OwnsSpace(user, name):
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceListedOwners, sp.Title)
	case !sps.ListingOn():
		return refusal.Refuse(msgSpaceListingOff)
	}
	return nil
}

// SpaceArchiveOp archives the space name (archived) or brings it back,
// for user, who manages it (ManagesSpace): its file's archived, which its
// member list turns into what its people may do (ListOf), its roles kept
// as they are for Unarchive to give back. Not the main space, which a
// whole wiki writes in (and a personal space's file says a title alone).
// One ended meanwhile is no space to change, as for its list.
func (sps *Spaces) SpaceArchiveOp(user access.Asker, name string, archived bool) error {
	sp, _, err := sps.spaceToManage(user, name)
	if err != nil {
		return err
	}
	if name == place.MainSpaceFile {
		return refusal.Refuse(msgSpaceMainStays, sp.Title)
	}
	return sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if err := sps.spaceToEdit(user, was); err != nil {
			return err
		}
		if archived {
			f.Set("", "archived", "yes")
		} else {
			f.Unset("", "archived")
		}
		line.Archived = &archived
		return nil
	})
}

// SpaceTitleOnHost gives the space name (main: the main space) the title,
// for zonewiki space title, by the host; one gone or ended meanwhile is no
// space to change (thereAndOpen).
func (sps *Spaces) SpaceTitleOnHost(name, title string) error {
	if sp, ok := sps.spaceOf(name); !ok || sp.Ended {
		return refusal.ErrNotFound
	}
	return sps.SetSpaceTitle("", name, title, sps.thereAndOpen)
}

// SpaceOnHost: the space name's file as read (main: the main space's),
// for the commands on the host.
func (sps *Spaces) SpaceOnHost(name string) (people.Space, bool) { return sps.spaceOf(name) }

// SpacePeople: the users the space name takes in (main: the main space),
// A–Z, for the commands on the host.
func (sps *Spaces) SpacePeople(name string) []string {
	p, ok := managedPlace(name)
	if !ok {
		return nil
	}
	return sps.PlaceSeers(p)
}
