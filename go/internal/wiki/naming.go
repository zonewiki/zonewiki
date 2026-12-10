// The naming of a wiki: its first users taken on, format 2 written last
// (nameWiki); and what a start does with the users it finds (startKind,
// nameAtStart). Format 2 means named, so a wiki in format 0 or 1 whose
// settings name users and whose history has no user's commit is one whose
// naming was cut off, or not begun (zonewiki user add): the next start
// names it.

package wiki

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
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
// format 2 in a commit of its own. A step that fails is the error, and the
// next naming begins again; each is done once (the main space's file, the
// filed tasks and noshare are left as they are). The caller puts the
// users and the spaces' files in effect after, so none is in effect, and
// no user's commit made, before the format says 2.
func (wk *Wiki) nameWiki(beforeFormat func() error) error {
	if err := wk.HadUsersBefore(); err != nil {
		return fmt.Errorf("the wiki can't be named: %w", err)
	}
	if err := wk.WriteMainSpaceUntaken("", true); err != nil {
		return fmt.Errorf("%s can't be written (%v), and the wiki's naming writes it: mend it (the folder, its owner, the disk) "+
			"and start again", people.SpaceFileName(place.MainSpaceFile), err)
	}
	if err := wk.FileInGeneral(); err != nil {
		return fmt.Errorf("the shared tasks without a list can't be given the list general, as the wiki's naming does (%v): "+
			"mend that and start again", err)
	}
	if err := beforeFormat(); err != nil {
		return err
	}
	return wk.NoteFormat(store.SpacesFormat)
}

// NamingRefused: why a first user can't be added to the wiki, asked by
// zonewiki user add before it writes anything: in a format before 2 (not
// named yet), what every naming door asks (HadUsersBefore), in the words
// a running Zonewiki and a start refuse it with; a format that can't be
// read refuses too. In format 2 (its users' file lost) a user is what it
// needs: nil.
func (wk *Wiki) NamingRefused() error {
	format, err := wk.ReadWikiFormat()
	if err != nil {
		return fmt.Errorf("%s can't be read (%v), to see whether the wiki can be named", store.FormatFileName, err)
	}
	if format >= store.SpacesFormat {
		return nil
	}
	if err := wk.HadUsersBefore(); err != nil {
		return fmt.Errorf("the wiki can't be named: %w", err)
	}
	return nil
}

// nameAtReload: a reload whose settings s, read from f, bring a wiki
// without users (old) its first ones (/setup, zonewiki user add while
// Zonewiki runs) names it (nameWiki) before they are in effect: the
// settings to put in effect instead of s (noshare's folders in spaces/
// added to f, noshareInFile), or why s can't be, and the reload keeps
// those before (ChangeSettings takes the change back). Before format 2,
// every connection and admin link from a time the wiki had users ends
// (endFormerAdminsLinks, EndGoneUsersGrants against old), and a sweep that
// fails stops the naming: once named, every later sweep looks only at who
// went since. Called by the reload, ReloadMu held (never PagesMu: a page
// write takes ReloadMu under it).
func (wk *Wiki) nameAtReload(old, s *Settings, f *settingsfile.File) (*Settings, error) {
	if old == nil || old.Users != nil || s.Users == nil {
		return s, nil
	}
	wrote := false
	err := wk.nameWiki(func() error {
		if err := errors.Join(wk.endFormerAdminsLinks(old, s), wk.EndGoneUsersGrants(old, s)); err != nil {
			return fmt.Errorf("the wiki's naming first ends every connection and admin link from a time it had users, "+
				"and that failed (%v): mend that (the file, its folder, its owner, the disk) and name it again", err)
		}
		named, err := wk.noshareInFile(s, f)
		wrote = err == nil && named != s
		s = named
		return err
	})
	if err != nil && wrote {
		wk.noshareTakenBack(f)
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// noshareTakenBack: the settings file as the reload read it, where the
// naming's noshare (noshareInFile, which wrote f) is all that changed it
// since and a later step failed: the naming leaves the file as it found
// it, so a change ChangeSettings takes back is taken back whole, and one
// a host wrote stays as written. A file changed by anyone else since is
// left; a failure is logged.
func (wk *Wiki) noshareTakenBack(f *settingsfile.File) {
	unlock, err := store.LockFile(wk.ConfigPath() + ".lock")
	if err != nil {
		oplog.Logf("%s: noshare's folders in spaces/ couldn't be taken back out after the naming failed: %v", people.ConfigName(), err)
		return
	}
	defer unlock()
	if now, err := os.ReadFile(wk.ConfigPath()); err != nil || string(now) != f.Text() {
		return
	}
	if err := settingsfile.Write(wk.ConfigPath(), f.Read); err != nil {
		oplog.Logf("%s: noshare's folders in spaces/ couldn't be taken back out after the naming failed: %v", people.ConfigName(), err)
		return
	}
	if st, err := os.Stat(wk.ConfigPath()); err == nil {
		wk.LastStat = st // as the reload read it: no look takes it again
	}
}

// startKind: what StartFromSettings asks of the wiki before git is set up:
// the temp files of a cut-off write of .zone-format dropped, its format
// (CheckWikiFormat), a move into spaces/ cut off (cutOffMove) and what the start is to do with its users
// (StartKind); an error stops the start.
func (wk *Wiki) startKind() (int, store.StartKind, error) {
	wk.DropFormatTemps()
	format, err := wk.CheckWikiFormat()
	if err != nil {
		return format, store.NotNamed, err
	}
	if err := wk.cutOffMove(); err != nil {
		return format, store.NotNamed, err
	}
	kind, err := wk.StartKind()
	return format, kind, err
}

// cutOffMove: why a start won't go on where Zonewiki 0.8's move into
// spaces/ was cut off (its journal is there, whatever the format says):
// only 0.8 finishes it. An error too where the journal can't be looked at.
func (wk *Wiki) cutOffMove() error {
	_, err := os.Lstat(wk.spacesJournal())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked at, to see whether a move into spaces/ was cut off: %v", wk.spacesJournal(), err)
	}
	return fmt.Errorf("a move of private/ and groups/ into spaces/ was cut off (%s is there): start the wiki once with Zonewiki 0.8, "+
		"which finishes it, then this release", wk.spacesJournal())
}

// nameAtStart: what MakeReady does with the users StartKind found: names
// the wiki (NameNow) and puts its spaces' files in effect, or notes a new
// wiki without users as FirstFormat; an error stops the start.
func (wk *Wiki) nameAtStart(format int, kind store.StartKind) error {
	switch {
	case kind == store.NameNow:
		if err := wk.nameWiki(wk.noshareToSpaces); err != nil {
			return err
		}
		wk.TakeSpacesNow()
	case kind == store.NotNamed && format == 0:
		return wk.NoteFormat(store.FirstFormat)
	}
	return nil
}

// spacesJournal: the file in .zone/ where Zonewiki 0.8 kept what a move
// into spaces/ that had begun does, until its commit was there; a start
// that finds it is refused (cutOffMove).
func (wk *Wiki) spacesJournal() string { return wk.StatePath("spaces-move.json") }

// noshareAdded: the noshare of s with each folder it names in private/ or
// groups/ named in spaces/ too, by name, whether or not it moved or is
// there (private/alice/x/ is spaces/~/alice/x/ too), and private/ or
// groups/ whole as spaces/ whole too, the users' and the groups' folders
// of now and of later (never fewer than before: noshare can't name all
// users' folders alone); the old names stay, for the history from before
// (pastNoshare). False when nothing is added.
func noshareAdded(s *Settings) (string, bool) {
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
			now, ok = place.TopNamesKept()[0]+"/", true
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
func (wk *Wiki) noshareToSpaces() error {
	value, added := noshareAdded(wk.Settings())
	if !added {
		return nil
	}
	if err := wk.ChangeSettings("", func(f *settingsfile.File) error {
		f.Set("", "noshare", value)
		return nil
	}); err != nil {
		return fmt.Errorf("noshare in %s names folders in private/ and groups/, and their places in spaces/ can't be added (%v), "+
			"so sharing mode would show what it hid: mend that, or set noshare yourself (zonewiki config set noshare %q), and start again", people.ConfigName(), err, value)
	}
	return nil
}

// noshareInFile: noshareAdded of s, the settings a reload is taking, added
// to f, the file TakeSettings read them from, and written, and the
// settings to take instead of s, read back from what was written; s
// itself when nothing is added. errSettingsMoved when the file changed
// since it was read: nothing is written, and the next look takes the
// newest. Called by the reload itself (nameAtReload, ReloadMu held), so it
// writes the file without reloading it: the reload takes what it returns.
func (wk *Wiki) noshareInFile(s *Settings, f *settingsfile.File) (*Settings, error) {
	value, added := noshareAdded(s)
	if !added {
		return s, nil
	}
	f.Set("", "noshare", value)
	st, moved, err := wk.saveConfig(f, "", nil)
	if moved {
		return nil, errSettingsMoved
	}
	if err != nil {
		return nil, fmt.Errorf("noshare's folders in spaces/ can't be added to %s (%v), and without them sharing mode would show what is "+
			"in spaces/ that noshare hid in private/ and groups/", people.ConfigName(), err)
	}
	wk.LastStat = st                            // what is written is taken here, not by a look at it
	parsed, err := people.ParseConfig(f.Text()) // as written: f's own values are those it was read with
	if err != nil {
		return nil, err
	}
	return people.LoadSettings(parsed)
}
