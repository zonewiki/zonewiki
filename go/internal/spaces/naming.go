// The naming of a wiki: its first users taken on, the word that it isn't
// named yet taken out of the format file last (nameWiki); and what a start
// does with the users it finds (NameAtStart; what it finds, startKind, is
// start's, in startup.go). A wiki whose format file still says the word
// beside users in its settings is one whose naming was cut off, or not
// begun (zonewiki user add): the next start names it.

package spaces

import (
	"errors"
	"fmt"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// nameWiki: the wiki's first users taken on: a wiki that had users before
// (a user's commit: HadUsersBefore, as a
// start asks it) is refused, nothing written; then the main space's first
// list (an empty file a cut-off write left written again), what the door
// does last (beforeFormat: at a reload nameAtReload's), and last the format
// noted (NoteFormat, which takes away the word that the wiki is not named
// yet: store.UnnamedIn). HadUsersBefore reads every repository's history. A
// step that fails is the error, and the next naming begins again; each is
// done once (the main space's file is left as it is). The caller puts the
// users and the spaces' files in effect after, so none is in effect, and no
// user's commit made, before the format file says that the wiki is named.
func (sps *Spaces) nameWiki(beforeFormat func() error) error {
	if err := sps.HadUsersBefore(); err != nil {
		return fmt.Errorf("the wiki can't be named: %w", err)
	}
	if err := sps.WriteMainSpaceUntaken("", true); err != nil {
		return fmt.Errorf("the wiki can't be named, as the main space's first list can't be written: %w. "+
			"Mend that (the file it names, its folder, its owner, the disk) and start again", err)
	}
	if err := beforeFormat(); err != nil {
		return err
	}
	return sps.NoteFormat()
}

// NamingRefused: why a first user can't be added to the wiki, asked by
// zonewiki user add and /setup before they write anything: on a wiki not
// named yet (store.NotNamedYet), what every naming door asks
// (HadUsersBefore), in the words a running Zonewiki and a start refuse it
// with; a format that can't be read, or lost with a wiki there, refuses
// too. On a named one (its
// users' file lost) a user is what it needs: nil.
func (sps *Spaces) NamingRefused() error {
	notNamed, err := sps.NotNamedYet()
	if err != nil {
		return err
	}
	if !notNamed {
		return nil
	}
	if err := sps.HadUsersBefore(); err != nil {
		return fmt.Errorf("the wiki can't be named: %w", err)
	}
	return nil
}

// ReadyForFirstUser: what zonewiki user add does on the wiki before it
// saves the first user; on an error nothing may be saved. A wiki not
// named yet gets the main space's first list, so that they are in it
// (before the naming the file is asked nothing). A named one lost its
// users' file (lost): every connection and every link from before ends,
// the host's own too (under the settings lock), else one opened
// for a user added under the same name, as its next start ends only those
// of who is no user then; and no list is written, as the one it lost may
// have been narrower (MainSpaceNoOnes tells). links: how many ended.
// read: the settings file as the caller read it, without a user: one
// changed since (put back while a password was asked) may name users,
// whose access isn't from before, so nothing ends and it is an error
// (settingsMovedError).
func (sps *Spaces) ReadyForFirstUser(read string) (lost bool, links int, err error) {
	notNamed, err := sps.NotNamedYet()
	if err != nil {
		return false, 0, err
	}
	if notNamed {
		return false, 0, sps.WriteMainSpace("")
	}
	if _, err := sps.SpaceFileThere(place.MainSpaceFile); err != nil {
		return true, 0, err // the save couldn't take the new user's name out of it
	}
	h, err := sps.LockSettings()
	if err != nil {
		return true, 0, err
	}
	defer h.Unlock()
	if now, _, err := h.Text(); err != nil {
		return true, 0, err
	} else if now != read {
		return true, 0, settingsMovedError()
	}
	links, err = sps.endEveryLink()
	if err := errors.Join(err, sps.endAccessFromBefore()); err != nil {
		return true, links, fmt.Errorf("the wiki lost its users' file, so every connection and link from before ends before a user is added, "+
			"and that failed (%v): mend that (the file, its folder, its owner, the disk) and try again. No user was added", err)
	}
	return true, links, nil
}

// MainSpaceNoOnes: whether the main space, by its file as it is now, lets
// in none of the users the settings text names, a file that can't be read
// too; there: it has a file, err: whether it has, or what it says, can't be
// told (mainUnread). For what zonewiki user add says once it
// saved a wiki's first user: the save took out the entry of an earlier user
// of that name. lost: the wiki lost its users' file; on one not named yet a
// list that waits (mainWaits) isn't no one's.
func (sps *Spaces) MainSpaceNoOnes(text string, lost bool) (noOnes, there bool, err error) {
	s := sps.WithSpaceFiles(SettingsOf(text))
	list, _ := s.MembersIn(place.Everyone())
	for name := range s.Users {
		if list.UserIn(s, name) {
			return false, true, nil
		}
	}
	if !lost && sps.mainWaits(s) {
		return false, true, nil
	}
	there, err = sps.SpaceFileThere(place.MainSpaceFile)
	if why := mainUnread(s); err == nil && why != "" {
		err = errors.New(why)
	}
	return true, there, err
}

// mainWaits: the main space's file, as s has it, needs nobody's hand on a
// wiki not named yet, though it lets no user in so far: a list prepared by
// hand for users still to come, or an empty file the naming gives the first
// list (SpaceFileCutOff). What can't be told doesn't wait.
func (sps *Spaces) mainWaits(s *people.Settings) bool {
	if k := s.Spaces().MainKept(); k != nil && k.Broken == "" && len(k.Entries) > 0 {
		return true
	}
	cutOff, err := sps.SpaceFileCutOff(place.MainSpaceFile)
	return err == nil && cutOff
}

// NobodyInMainNow: people's NobodyInMain by the main space's file as it is
// now and the settings text, for a command, which has no settings in effect
// after its save. A door of a running wiki asks Settings.NobodyInMain.
func (sps *Spaces) NobodyInMainNow(text string) bool {
	return sps.WithSpaceFiles(SettingsOf(text)).NobodyInMain()
}

// mainUnread: why whom the main space lets in can't be told by s, as its
// file, or the spaces' files' folder, can't be read; "" where it is read,
// isn't there or is empty: only then may who runs the wiki be told to
// write it.
func mainUnread(s *people.Settings) string {
	b := s.Spaces()
	if _, all := b.MadeUnread(); all {
		return "the spaces' files couldn't be listed"
	}
	if k := b.MainKept(); k != nil && k.Broken != people.MsgSpaceFileEmpty {
		return k.Broken
	}
	return b.SpaceFileUnseen(place.MainSpaceFile)
}

// endAccessFromBefore: every user's connection and every admin's link
// ended (EndGoneUsersGrants, EndFormerAdminsLinks, against settings
// without a user), and every share link (EndAllShares), whoever they were:
// they are from a time the wiki had users, and one kept would open for a
// user named the same now, or on their right. Asked before the first users
// take effect, by the naming at a reload and ReadyForFirstUser. An error
// says that some may be left.
func (sps *Spaces) endAccessFromBefore() error {
	none, err := people.LoadSettings(nil) // an empty file's: no user
	if err != nil {
		return err
	}
	_, sharesErr := sps.EndAllShares()
	return errors.Join(sps.EndFormerAdminsLinks(nil, none), sps.EndGoneUsersGrants(nil, none), sharesErr)
}

// nameAtReload: a reload whose settings s bring a wiki not named yet
// (old) its first users (/setup, zonewiki user add while Zonewiki runs)
// names it (nameWiki) before they are in effect; the error is why it
// can't be, and the reload keeps the settings before (ChangeSettings takes
// the change back). A format that can't be read or isn't served
// (NotNamedYet), changed since the start, is refused, and its file stays
// as it is. First every connection and admin link from a time the
// wiki had users ends (endAccessFromBefore), and a sweep that fails stops
// the naming: once named, every later sweep looks only at who went since.
// The settings file is left as it was written. Called by the reload,
// ReloadMu held (never the page lock: a page write takes ReloadMu under
// it).
func (sps *Spaces) nameAtReload(old, s *people.Settings) error {
	if old == nil || old.Users != nil || s.Users == nil {
		return nil
	}
	if _, err := sps.NotNamedYet(); err != nil {
		return err
	}
	return sps.nameWiki(func() error {
		if err := sps.endAccessFromBefore(); err != nil {
			return fmt.Errorf("the wiki's naming first ends every connection and admin link from a time it had users, "+
				"and that failed (%v): mend that (the file, its folder, its owner, the disk) and name it again", err)
		}
		return nil
	})
}

// NameAtStart: what MakeReady does with the users StartKind found: names
// the wiki (NameNow, as nameAtReload names one; the connections and links
// of before ended by StartFromSettings) and puts its spaces' files in
// effect; nothing for one named, or not named yet. An error stops the
// start.
func (sps *Spaces) NameAtStart(kind store.StartKind) error {
	if kind != store.NameNow {
		return nil
	}
	if err := sps.nameWiki(func() error { return nil }); err != nil {
		return err
	}
	sps.TakeSpacesNow()
	return nil
}
