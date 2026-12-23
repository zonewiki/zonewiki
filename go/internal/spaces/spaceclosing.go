// Which space a Close or a Reopen is of (spaceend.go), a made one or a
// private one, and what differs by its kind: who closes it, who reopens
// it, how its file is written, what it is called to whom.

package spaces

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// closing: the space a Close or a Reopen is of: a made one, the main one
// among them (user ""), or user's private space name.
type closing struct{ user, name string }

// closingOf: the space whose file is named file as LockSpaceFile names it
// (garden, ~alice/journal); ok false for what names none, and for a
// private one the layout gives no folder (home, the personal space's).
func (sps *Spaces) closingOf(file string) (c closing, ok bool) {
	of, private := strings.CutPrefix(file, place.UserMark)
	if !private {
		_, ok := managedPlace(file)
		return closing{name: file}, ok
	}
	user, name, _ := strings.Cut(of, "/")
	_, ok = sps.Layout().PrivateSpaceFolder(user, name)
	return closing{user, name}, ok && user != "" && place.MakeablePrivateSpaceName(name)
}

// file: the space's file as LockSpaceFile names it.
func (c closing) file() string {
	if c.user != "" {
		return PrivateSpaceFile(c.user, c.name)
	}
	return c.name
}

// theirs: it is a private space of another user than user, who is told its
// name and whose it is, and nothing else.
func (c closing) theirs(user access.Asker) bool { return c.user != "" && c.user != user.Name }

// closingPlace: the place of the space c.
func (sps *Spaces) closingPlace(c closing) place.Place { return sps.OwnerPlace(c.owner()) }

// owner: whose the space's lists and tasks are.
func (c closing) owner() access.Owner {
	if c.user != "" {
		return taskmodel.PrivateSpaceOwner(c.user, c.name)
	}
	return taskmodel.SpaceOwner(c.name)
}

// key: the space's store key, as an open sequence names it.
func (c closing) key(l place.StoreLayout) string {
	if key, ok := l.PrivateSpaceFolder(c.user, c.name); ok && c.user != "" {
		return key
	}
	return c.name
}

// called: what the space sp is called to user in a refusal: its title, but
// another user's private space by its name and theirs, all an admin is told.
func (c closing) called(user access.Asker, sp people.Space) string {
	if c.theirs(user) {
		return msgPrivateSpaceOf.With(c.name, c.user).String()
	}
	return sp.Title
}

// spaceToClose: the space c as its file says, for user, who may close it:
// a made one who manages it (spaceToManage), never the main space; a
// private one its user alone (ownPrivateRefused): to an admin too it isn't
// there while it is open.
func (sps *Spaces) spaceToClose(user access.Asker, c closing) (people.Space, error) {
	switch {
	case c.user == "":
		sp, _, err := sps.spaceToManage(user, c.name)
		if err == nil && c.name == place.MainSpaceFile {
			err = refusal.Refuse(msgSpaceMainEnds)
		}
		return sp, err
	case c.theirs(user):
		return people.Space{}, refusal.ErrNotFound
	}
	if err := sps.ownPrivateRefused(user, c.name); err != nil {
		return people.Space{}, err
	}
	return people.Space{Name: c.name, Title: sps.PrivateSpaceTitle(user, c.name)}, nil
}

// reopens: user reopens the closed space c (RestoresSpace, reopensPrivate).
func (sps *Spaces) reopens(user access.Asker, c closing) bool {
	if c.user != "" {
		return sps.reopensPrivate(user, c.user, c.name)
	}
	return sps.RestoresSpace(user, c.name)
}

// reopensPrivate: user reopens owner's closed private space name: owner,
// or an admin, each who may make private spaces (MayMakePrivateSpace: no
// viewer, no connection that only reads or wasn't given Private), an admin
// not through a connection that reaches less than they do (ReachesLess);
// asked under the settings in effect and a change waiting (UnderBoth).
// False where it isn't closed, its file can't be read, or owner is no user
// of the wiki: only a user added again gets theirs back.
func (sps *Spaces) reopensPrivate(user access.Asker, owner, name string) bool {
	return sps.UnderBoth(user, func(u access.Asker) bool {
		s := sps.SettingsUnder(u)
		k := s.Spaces().PrivateKept(owner, name)
		if s.Users[owner] == nil || k == nil || k.Broken != "" || !k.Ended || !sps.MayMakePrivateSpace(u) {
			return false
		}
		return !(closing{owner, name}).theirs(u) || sps.AdminWrites(u) && !sps.ReachesLess(u)
	})
}

// changeClosing: edit made to the file of the space c under its lock and
// taken up at once, or nothing written where edit returns why not. A made
// space's change has its line in .zone/spaces.log, by user; a private
// one's has none, as its file is its user's, and one whose file is gone
// meanwhile isn't there (ErrNotFound). Nor is another user's (theirs) whose
// file can't be read: why not may quote it, so only the log says it.
func (sps *Spaces) changeClosing(user access.Asker, c closing, edit func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error) error {
	var refused, err error
	if c.user == "" {
		err = sps.ChangeSpaceFile(user.Name, c.name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
			refused = edit(f, was, line)
		})
		return pages.ErrOrElse(refused, err)
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	read, looked := func(path string) people.Space { return people.ReadPrivateSpace(path, c.user, c.name) }, false
	err = sps.WriteSpaceFile(c.file(), read, func(f *settingsfile.File, was people.Space) {
		looked = true
		if refused = refusal.ErrNotFound; strings.TrimSpace(f.Text()) != "" {
			refused = edit(f, was, &people.SpaceLogLine{})
		}
	}, nil)
	if err != nil && !looked && c.theirs(user) {
		oplog.Logf("the private space %s isn't reopened by %s: %v", c.file(), user.Name, err)
		return refusal.ErrNotFound
	}
	return pages.ErrOrElse(refused, err)
}

// PrivateClosed: another user's closed private space, or any of a removed
// user's (Name "" their home), as an admin is shown it: whose it is and its
// name, and nothing else, as it has no field for it.
type PrivateClosed struct{ User, Name string }

// ClosedPrivate: the closed private spaces Closed on Spaces shows rq's
// user, each one they reopen (reopensPrivate): their own, by title and
// name, A–Z by name, and to an admin the other users', by user and name;
// none in sharing mode.
func (sps *Spaces) ClosedPrivate(rq *shared.Req) (own []people.Space, others []PrivateClosed) {
	if rq.Sharing {
		return nil, nil
	}
	s := sps.Settings()
	var owners []string
	for name := range s.Users {
		if name == rq.User.Name || s.IsAdmin(rq.User.Name) {
			owners = append(owners, name)
		}
	}
	slices.Sort(owners)
	for _, owner := range owners {
		for _, name := range s.Spaces().PrivateKeptNames(owner) {
			c, ok := sps.closingOf(PrivateSpaceFile(owner, name))
			switch {
			case !ok || !sps.reopens(rq.User, c):
			case !c.theirs(rq.User):
				own = append(own, people.Space{Name: name, Title: s.Spaces().PrivateKept(owner, name).Title})
			default:
				others = append(others, PrivateClosed{User: owner, Name: name})
			}
		}
	}
	return own, others
}

// RemovedPrivate: the private spaces, closed or not, and the homes (Name "")
// of users the settings no longer have, as Closed on Spaces shows them to
// rq's user, an admin who may delete them for good (deletes); by user, the
// home first; none to anyone else and in sharing mode. A home is known by
// its folder and the list of the repositories made: none is told where the
// folders can't be listed or that list can't be read (err).
func (sps *Spaces) RemovedPrivate(rq *shared.Req) (rows []PrivateClosed, err error) {
	if rq.Sharing || !sps.AdminWrites(rq.User) {
		return nil, nil
	}
	s := sps.Settings()
	folders, err := sps.StrayPrivate()
	for _, folder := range folders {
		home := PrivateClosed{User: path.Base(folder)}
		if rows = append(rows, home); s.Users[home.User] == nil && err == nil {
			_, _, err = sps.RepoFirstCommit(storage.StoreKey(closing{user: home.User}.key(sps.Layout())))
		}
	}
	for _, owner := range s.Spaces().PrivateOwners() {
		for _, name := range s.Spaces().PrivateKeptNames(owner) {
			rows = append(rows, PrivateClosed{User: owner, Name: name})
		}
	}
	rows = slices.DeleteFunc(rows, func(p PrivateClosed) bool {
		return s.Users[p.User] != nil || !sps.deletes(rq.User, closing{p.User, p.Name})
	})
	slices.SortFunc(rows, func(a, b PrivateClosed) int {
		return cmp.Or(strings.Compare(a.User, b.User), strings.Compare(a.Name, b.Name))
	})
	return rows, err
}
