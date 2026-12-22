// The naming of a wiki: its first users taken on, format 2 written last
// (nameWiki); and what a start does with the users it finds (NameAtStart;
// what it finds, startKind, is start's, in startup.go). Format 2 means named, so a wiki in format 0 or 1 whose
// settings name users and whose history has no user's commit is one whose
// naming was cut off, or not begun (zonewiki user add): the next start
// names it.

package spaces

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

// nameWiki: the wiki's first users taken on: a wiki that had users before
// (a user's commit, a folder in private/ or groups/: HadUsersBefore, as a
// start asks it) is refused, nothing written; then the main space's first
// list (an empty file a cut-off write left written again), the Inbox's
// shared tasks in general (FileInGeneral), what the door does last
// (beforeFormat: at start noshare's folders in private/ and groups/ said
// in spaces/ too, noshareToSpaces; at a reload nameAtReload's), and last
// the format noted (NoteFormat: format 2 in a commit of its own; in
// ReposFormat only written, committed into no repository, which takes
// away the word that the wiki is not named yet: store.UnnamedIn). HadUsersBefore
// reads every repository's history. A step that fails is the error, and the
// next naming begins again; each is done once (the main space's file, the
// filed tasks and noshare are left as they are). The caller puts the
// users and the spaces' files in effect after, so none is in effect, and
// no user's commit made, before the format says 2.
func (sps *Spaces) nameWiki(format int, beforeFormat func() error) error {
	if err := sps.HadUsersBefore(); err != nil {
		return fmt.Errorf("the wiki can't be named: %w", err)
	}
	if err := sps.WriteMainSpaceUntaken("", true); err != nil {
		return fmt.Errorf("%s can't be written (%v), and the wiki's naming writes it: mend it (the folder, its owner, the disk) "+
			"and start again", people.SpaceFileName(place.MainSpaceFile), err)
	}
	if err := sps.FileInGeneral(); err != nil {
		return fmt.Errorf("the shared tasks without a list can't be given the list general, as the wiki's naming does (%v): "+
			"mend that and start again", err)
	}
	if err := beforeFormat(); err != nil {
		return err
	}
	return sps.NoteFormat(format)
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
// too; there: it has a file. For what zonewiki user add says once it
// saved the first user of a wiki that lost its users' file: the save took
// out the entry of an earlier user of that name.
func (sps *Spaces) MainSpaceNoOnes(text string) (noOnes, there bool) {
	s := sps.WithSpaceFiles(SettingsOf(text))
	list, _ := s.MembersIn(place.Everyone())
	for name := range s.Users {
		if list.UserIn(s, name) {
			return false, true
		}
	}
	return true, sps.MainSpaceFileThere()
}

// endAccessFromBefore: every user's connection and every admin's link
// ended (EndGoneUsersGrants, EndFormerAdminsLinks, against settings
// without a user), whoever they were: they are from a time the wiki had
// users, and one kept would open for a user named the same now. Asked
// before the first users take effect, by the naming at a reload and
// ReadyForFirstUser. An error says that some may be left.
func (sps *Spaces) endAccessFromBefore() error {
	none, err := people.LoadSettings(nil) // an empty file's: no user
	if err != nil {
		return err
	}
	return errors.Join(sps.EndFormerAdminsLinks(nil, none), sps.EndGoneUsersGrants(nil, none))
}

// nameAtReload: a reload whose settings s, read from f, bring a wiki
// not named yet (old) its first ones (/setup, zonewiki user add while
// Zonewiki runs) names it (nameWiki, in WikiFormat) before they are in
// effect: s, or why it can't be, and the reload keeps the settings before
// (ChangeSettings takes the change back). First every connection and
// admin link from a time the wiki had users ends (endAccessFromBefore), and a sweep that fails stops the
// naming: once named, every later sweep looks only at who went since.
// No noshare step (noshareInFile): a wiki in ReposFormat has no private/
// or groups/ whose folders noshare would name again in spaces/, and f is
// left as it was. Called by the reload, ReloadMu held (never the page
// lock: a page write takes ReloadMu under it).
func (sps *Spaces) nameAtReload(old, s *people.Settings, _ *settingsfile.File) (*people.Settings, error) {
	if old == nil || old.Users != nil || s.Users == nil {
		return s, nil
	}
	err := sps.nameWiki(store.WikiFormat, func() error {
		if err := sps.endAccessFromBefore(); err != nil {
			return fmt.Errorf("the wiki's naming first ends every connection and admin link from a time it had users, "+
				"and that failed (%v): mend that (the file, its folder, its owner, the disk) and name it again", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

// noshareTakenBack: no step calls it since the flip (nameAtReload in
// ReposFormat has no noshare step); kept with its tests until the old
// steps' code goes (6e-v). The settings file as the reload read it, where the
// naming's noshare (noshareInFile, which wrote f) is all that changed it
// since and a later step failed: the naming leaves the file as it found
// it, so a change ChangeSettings takes back is taken back whole, and one
// a host wrote stays as written. A file changed by anyone else since is
// left; a failure is logged.
func (sps *Spaces) noshareTakenBack(f *settingsfile.File) {
	h, err := sps.LockSettings()
	if err != nil {
		oplog.Logf("%s: noshare's folders in spaces/ couldn't be taken back out after the naming failed: %v", people.ConfigName(), err)
		return
	}
	defer h.Unlock()
	if now, there, err := h.Text(); err != nil || !there || now != f.Text() {
		return
	}
	st, err := h.Write(f.Read)
	if err != nil {
		oplog.Logf("%s: noshare's folders in spaces/ couldn't be taken back out after the naming failed: %v", people.ConfigName(), err)
		return
	}
	if st != nil {
		sps.LastStat = st // as the reload read it: no look takes it again
	}
}

// NameAtStart: what MakeReady does with the users StartKind found: names
// the wiki (NameNow; in ReposFormat, a wiki whose format file says it is
// not named yet, kept there and without noshare's step, as nameAtReload
// names it; the connections and links of before ended by
// StartFromSettings) and puts its
// spaces' files in effect, or notes a new
// wiki not named yet as FirstFormat; an error stops the start.
func (sps *Spaces) NameAtStart(format int, kind store.StartKind) error {
	switch {
	case kind == store.NameNow && format == store.ReposFormat: // as at a reload, no noshare step
		if err := sps.nameWiki(store.WikiFormat, func() error { return nil }); err != nil {
			return err
		}
		sps.TakeSpacesNow()
	case kind == store.NameNow:
		if err := sps.nameWiki(store.SpacesFormat, sps.noshareToSpaces); err != nil {
			return err
		}
		sps.TakeSpacesNow()
	case kind == store.NotNamed && format == 0:
		return sps.NoteFormat(store.FirstFormat)
	}
	return nil
}

// noshareAdded: the noshare of s with each folder it names in private/ or
// groups/ named in spaces/ too, by name, whether or not it moved or is
// there (private/alice/x/ is spaces/~/alice/x/ too), and private/ or
// groups/ whole as spaces/ whole too, the users' and the groups' folders
// of now and of later (never fewer than before: noshare can't name all
// users' folders alone); the old names stay, for the history from before.
// False when nothing is added.
func noshareAdded(s *people.Settings) (string, bool) {
	var items []string
	for _, tag := range tasksyntax.SortedKeys(s.NoshareTags) {
		items = append(items, "#"+tag)
	}
	items = append(items, s.NoshareFolder...)
	added := false
	for _, folder := range s.NoshareFolder {
		now, ok := place.FormerPathNow(folder + "x")
		now = strings.TrimSuffix(now, "x")
		if folder == place.FormerUsersFolder()+"/" || folder == place.FormerGroupsFolder()+"/" {
			now, ok = place.SpacesFolder()+"/", true
		}
		if ok && !slices.Contains(items, now) {
			items, added = append(items, now), true
		}
	}
	return strings.Join(items, ", "), added
}

// noshareToSpaces: noshareAdded, at start, written into the settings file
// and taken (ChangeSettings), when the wiki comes to format 2; what can't
// be written stops the start, as sharing mode would show what noshare hid.
func (sps *Spaces) noshareToSpaces() error {
	value, added := noshareAdded(sps.Settings())
	if !added {
		return nil
	}
	if err := sps.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("", "noshare", value)
		return nil
	}); err != nil {
		return fmt.Errorf("noshare in %s names folders in private/ and groups/, and their places in spaces/ can't be added (%v), "+
			"so sharing mode would show what it hid: mend that, or set noshare yourself (zonewiki config set noshare %q), and start again", people.ConfigName(), err, value)
	}
	return nil
}

// noshareInFile: no step calls it since the flip (nameAtReload); kept
// with its tests until the old steps' code goes (6e-v). noshareAdded of s, the settings a reload is taking, added
// to f, the file TakeSettings read them from, and written, and the
// settings to take instead of s, read back from what was written; s
// itself when nothing is added. errSettingsMoved when the file changed
// since it was read: nothing is written, and the next look takes the
// newest. Called by the reload itself (nameAtReload, ReloadMu held), so it
// writes the file without reloading it: the reload takes what it returns.
func (sps *Spaces) noshareInFile(s *people.Settings, f *settingsfile.File) (*people.Settings, error) {
	value, added := noshareAdded(s)
	if !added {
		return s, nil
	}
	f.Set("", "noshare", value)
	st, moved, err := sps.saveConfig(f, "", nil)
	if moved {
		return nil, errSettingsMoved
	}
	if err != nil {
		return nil, fmt.Errorf("noshare's folders in spaces/ can't be added to %s (%v), and without them sharing mode would show what is "+
			"in spaces/ that noshare hid in private/ and groups/", people.ConfigName(), err)
	}
	sps.LastStat = st                           // what is written is taken here, not by a look at it
	parsed, err := people.ParseConfig(f.Text()) // as written: f's own values are those it was read with
	if err != nil {
		return nil, err
	}
	return people.LoadSettings(parsed)
}
