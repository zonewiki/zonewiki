// A private space made and given a title (docs/spec/spaces.md):
// MakePrivateSpaceOp and PrivateSpaceTitleOp. It is closed and reopened as
// a made one is (spaceend.go). What holds for every space operation is
// said in spaceops.go.

package spaces

import (
	"errors"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// MayMakePrivateSpace: user may make private spaces of their own: a user
// of the wiki who writes in their personal space (not a viewer, not a
// visitor, nobody in a wiki not named yet, no connection not given
// Private). No setting forbids it: MayMakeSpace, which an admin narrows
// for made spaces, isn't asked.
func (sps *Spaces) MayMakePrivateSpace(user access.Asker) bool {
	home := sps.PrivateHomeSlug(user)
	return home != "" && sps.Writes(sps.PlaceOf(home), user)
}

// PrivateSpaceFile: the file of user's private space name as
// WriteSpaceFile and LockSpaceFile name it, ~<user>/<name>.
// Open to the doors as a pure function of names.
//
//zone:door
func PrivateSpaceFile(user, name string) string { return place.UserMark + user + "/" + name }

// HomeFile: user's home as DeleteSpaceOp names it, which is no file's name
// (its title's file is ~<user>/home); "",
// no space's name, where user is no single name.
// Open to the doors as a pure function of a name.
//
//zone:door
func HomeFile(user string) string {
	if strings.Contains(user, "/") {
		return ""
	}
	return place.UserMark + user
}

// privateSpaceNameRefused: why the space's name name (SpaceName) can't be
// a new private space's (MakeablePrivateSpaceName): index, its home
// page's, or home, its user's personal space's; nil where it can.
func privateSpaceNameRefused(name string) error {
	switch {
	case !place.PrivateSpaceName(name):
		return refusal.Refuse(msgPrivateSpaceIndex)
	case !place.MakeablePrivateSpaceName(name):
		return refusal.Refuse(msgPrivateSpaceHome)
	}
	return nil
}

// ownPrivateSpace: user has the private space name, its file read, and
// may make private spaces (MayMakePrivateSpace): what changing or closing
// it asks. By the space book in effect, so another user's is none.
func (sps *Spaces) ownPrivateSpace(user access.Asker, name string) bool {
	return sps.MayMakePrivateSpace(user) && sps.Settings().Spaces().PrivateSpace(user.Name, name)
}

// ownPrivateRefused: why user can't change their own private space name
// (ownPrivateSpace): one they closed is said to be closed, to who may
// reopen it; any other, another user's too, isn't there (ErrNotFound).
func (sps *Spaces) ownPrivateRefused(user access.Asker, name string) error {
	switch {
	case sps.ownPrivateSpace(user, name):
		return nil
	case sps.reopensPrivate(user, user.Name, name):
		title := sps.Settings().Spaces().PrivateKept(user.Name, name).Title
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedClosed, title)
	}
	return refusal.ErrNotFound
}

// MakePrivateSpaceOp makes the private space nameText of user, for user
// alone (MayMakePrivateSpace): its file, .zone/spaces/~<user>/<name>,
// with the title (its name where empty). The name is a space's name, not
// index (its home's) nor home (the personal space's), and checked against
// user's own private spaces alone, never a made space's or another
// user's, so nothing said tells of another's: one that is open or closed
// refuses it, and so does whatever lies at its place, which no space
// keeps (privateKeyClaimed). The space starts with its repository (MakeStore,
// as MakeSpaceOp) and empty, its home made at the first visit
// (EnsurePrivateHome). No line in .zone/spaces.log: the file
// is its user's. Returns the name.
func (sps *Spaces) MakePrivateSpaceOp(ph shared.PagesHeld, user access.Asker, nameText, title string) (string, error) {
	if err := sps.CheckHeld(ph, "MakePrivateSpaceOp"); err != nil {
		return "", err
	}
	if !sps.MayMakePrivateSpace(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err == nil {
		err = privateSpaceNameRefused(name)
	}
	if err == nil {
		err = sps.spaceFilesAway()
	}
	if err != nil {
		return "", err
	}
	err = sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File, was people.Space) error {
		switch {
		case was.Ended:
			return refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceClosed, name)
		case strings.TrimSpace(f.Text()) != "":
			return refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceHave, name)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if key, ok := place.PrivateSpaceFolder(user.Name, name); ok {
		sps.MakeStore(storage.StoreKey(key))
	}
	return name, nil
}

// setPrivateTitle: the title (its default where empty,
// people.DefaultPrivateTitle) written into the file
// of user's private space name unless may, asked of the file as it is
// (empty where there is none), says why not, and taken up. Refused: a title that is no
// space's (SpaceTitleBad), a file there that can't be read, and a file
// to be made where its key is claimed (privateKeyClaimed: an adopt cut
// off in its switch, a folder on the disk).
func (sps *Spaces) setPrivateTitle(user, name, title string, may func(f *settingsfile.File, was people.Space) error) error {
	defer sps.TakeSpacesNow()
	return sps.writePrivateTitle(user, name, title, may, sps.privateKeyClaimed, sps.WriteSpaceFile)
}

// writePrivateTitle: setPrivateTitle, not taken up, through put
// (WriteSpaceFile, or the held one: adoptPrivateFile), claimed
// (nil: nothing) asked of the space's key, under the file's lock, where
// the file is to be made. An emptied file is there, and refused as taken.
func (sps *Spaces) writePrivateTitle(user, name, title string, may func(f *settingsfile.File, was people.Space) error, claimed func(key string) error,
	put func(file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space) error, after func()) error) error {
	if title = strings.TrimSpace(title); title == "" {
		title = people.DefaultPrivateTitle(name)
	}
	if people.SpaceTitleBad(title) {
		return refusal.Refuse(msgSpaceTitleBad)
	}
	key, keyed := place.PrivateSpaceFolder(user, name)
	read := func(path string) people.Space { return people.ReadPrivateSpace(path, user, name) }
	return put(PrivateSpaceFile(user, name), read, func(f *settingsfile.File, was people.Space) error {
		if err := may(f, was); err != nil {
			return err
		}
		if was.Broken != "" { // an emptied file is there too
			return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
		}
		if claimed != nil && keyed && strings.TrimSpace(f.Text()) == "" {
			if err := claimed(key); err != nil {
				return privateNameTaken(name, key, err)
			}
		}
		f.Set("", "title", title)
		return nil
	}, nil)
}

// privateNameTaken: the refusal of a private space name whose store key is
// taken for cut (privateKeyClaimed), which only the log says where it
// isn't what lies at its place.
func privateNameTaken(name, key string, cut error) error {
	if there := (placeKept{}); errors.As(cut, &there) {
		return refusal.RefuseAs(refusal.RefusedExists, msgPrivatePlaceTaken, name, there.key)
	}
	oplog.Logf("the private space %s isn't made, its name counts as taken: %v", key, cut)
	return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
}

// homeTitleRefused: why user can't title their personal space now: they
// make no private spaces (MayMakePrivateSpace: a viewer, who has gone, one
// whose home is being deleted, a connection not given it), and it isn't
// there (ErrNotFound); or the spaces' files can't be listed, so that the
// title wouldn't be in effect though it were written.
func (sps *Spaces) homeTitleRefused(user access.Asker) error {
	if !sps.MayMakePrivateSpace(user) {
		return refusal.ErrNotFound
	}
	if _, unread := sps.Settings().Spaces().PrivateUnread(user.Name, place.HomeSpaceName+"/"); unread {
		return refusal.RefuseAs(refusal.RefusedConflict, msgEntriesNotNow)
	}
	return nil
}

// PrivateSpaceTitleOp gives user's private space name the title (its
// default where empty), for user alone (ownPrivateRefused): one closed or
// gone meanwhile is a space that isn't there (ErrNotFound). The personal
// space, home, needs no file, so who may (homeTitleRefused) is asked again
// under the file's lock: a title that waited out the space's deletion would
// be the next user's of the name.
func (sps *Spaces) PrivateSpaceTitleOp(user access.Asker, name, title string) error {
	if name == place.HomeSpaceName {
		if err := sps.homeTitleRefused(user); err != nil {
			return err
		}
		return sps.setPrivateTitle(user.Name, name, title, func(*settingsfile.File, people.Space) error {
			return sps.homeTitleRefused(user)
		})
	}
	if err := sps.ownPrivateRefused(user, name); err != nil {
		return err
	}
	return sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File, was people.Space) error {
		if was.Ended || strings.TrimSpace(f.Text()) == "" {
			return refusal.ErrNotFound
		}
		return nil
	})
}
