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
func PrivateSpaceFile(user, name string) string { return place.UserMark + user + "/" + name }

// HomeFile: user's home as DeleteSpaceOp names it, which has no file; "",
// no space's name, where user is no single name.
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
	var have error
	err = sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File, was people.Space) bool {
		switch {
		case was.Ended:
			have = refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceClosed, name)
		case strings.TrimSpace(f.Text()) != "":
			have = refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceHave, name)
		}
		return have == nil
	})
	if have != nil {
		return "", have
	}
	if key, ok := place.PrivateSpaceFolder(user.Name, name); ok && err == nil {
		sps.MakeStore(storage.StoreKey(key))
	}
	return name, err
}

// setPrivateTitle: the title (its name where empty) written into the file
// of user's private space name where write says so of the file as it is
// (empty where there is none), and taken up. Refused: a title that is no
// space's (SpaceTitleBad), a file there that can't be read, and a file
// to be made where its key is claimed (privateKeyClaimed: an adopt cut
// off in its switch, a folder on the disk).
func (sps *Spaces) setPrivateTitle(user, name, title string, write func(f *settingsfile.File, was people.Space) bool) error {
	defer sps.TakeSpacesNow()
	return sps.writePrivateTitle(user, name, title, write, sps.privateKeyClaimed, sps.WriteSpaceFile)
}

// writePrivateTitle: setPrivateTitle, not taken up, through put
// (WriteSpaceFile, or the held one: adoptPrivateFile), claimed
// (nil: nothing) asked of the space's key, under the file's lock, where
// the file is to be made.
func (sps *Spaces) writePrivateTitle(user, name, title string, write func(f *settingsfile.File, was people.Space) bool, claimed func(key string) error,
	put func(file string, read func(path string) people.Space, edit func(f *settingsfile.File, was people.Space), after func() error) error) error {
	if title = strings.TrimSpace(title); title == "" {
		title = name
	}
	if people.SpaceTitleBad(title) {
		return refusal.Refuse(msgSpaceTitleBad)
	}
	key, keyed := place.PrivateSpaceFolder(user, name)
	var cut error
	read := func(path string) people.Space { return people.ReadPrivateSpace(path, user, name) }
	err := put(PrivateSpaceFile(user, name), read, func(f *settingsfile.File, was people.Space) {
		if !write(f, was) {
			return
		}
		if claimed != nil && keyed && strings.TrimSpace(f.Text()) == "" {
			if cut = claimed(key); cut != nil {
				return
			}
		}
		f.Set("", "title", title)
	}, nil)
	if there := (placeKept{}); errors.As(cut, &there) {
		return refusal.RefuseAs(refusal.RefusedExists, msgPrivatePlaceTaken, name, there.key)
	}
	if cut != nil {
		oplog.Logf("the private space %s isn't made, its name counts as taken: %v", key, cut)
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return err
}

// PrivateSpaceTitleOp gives user's private space name the title (its name
// where empty), for user alone (ownPrivateRefused): one closed or
// gone meanwhile is a space that isn't there (ErrNotFound).
func (sps *Spaces) PrivateSpaceTitleOp(user access.Asker, name, title string) error {
	if err := sps.ownPrivateRefused(user, name); err != nil {
		return err
	}
	gone := false
	err := sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File, was people.Space) bool {
		gone = was.Ended || strings.TrimSpace(f.Text()) == ""
		return !gone
	})
	if gone {
		return refusal.ErrNotFound
	}
	return err
}
