// The host's doors for zonewiki space adopt (design-8 4.3 and 4.5): the
// checks of the name and the people that read the spaces' book, the
// spaces' files and the wiki's state files (AdoptSpaceChecks, at A1 and
// again under the settings lock at A8), and the space's file written
// under that held lock (AdoptSpaceOnHost, AdoptPrivateSpaceOnHost; a
// personal space has none). Until adopt lists the key its folder has no
// store, so nothing here asks the stores (check F4). The key of an adopt
// cut off in its switch is taken for every maker of a space
// (adoptCutOffAt, check F2).

package spaces

import (
	"errors"
	"fmt"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// AdoptRefusal: one reason AdoptSpaceChecks refuses a key: its word
// (name, taken, members: zonewiki space adopt's refused: WORD) and why.
type AdoptRefusal struct{ Word, Text string }

// AdoptSpaceChecks: why the store key (a made space's name, ~/<user>/<name>
// or ~/<user>/home) can't be adopted with the title and entries, each
// with its word; none where it can. A made space's name is free but for
// its folder (nameFreeButFolder) and its entries a list that keeps an
// owner; a private or personal space's user is the wiki's, a private
// one has no file, and neither takes entries; no key is on the list of
// the repositories Zonewiki made. The key's own spelling is adopt's
// (adopt.KeyKind); one that is no space's here is refused too. What
// can't be read refuses. resuming: the run finishes key's own adopt cut
// off in its switch, whose journal takes the name from every other
// maker (adoptCutOffAt) but not from it.
func (sps *Spaces) AdoptSpaceChecks(key, title string, entries []people.SpaceEntry, resuming bool) []AdoptRefusal {
	owner, ok := sps.Layout().FolderOwner(key)
	if !ok || key == place.MainSpaceName || !place.IsStoreKey(key) {
		return []AdoptRefusal{{Word: "name", Text: fmt.Sprintf("%q is no space's folder adopt takes", key)}}
	}
	var refused []AdoptRefusal
	refuse := func(word string, err error) { refused = append(refused, AdoptRefusal{Word: word, Text: err.Error()}) }
	if title != "" && people.SpaceTitleBad(strings.TrimSpace(title)) {
		refuse("name", errors.New("the title is no space's: it holds a character that turns the text or controls the terminal, or is too long"))
	}
	if user, personal := owner.User(); personal {
		space, private := owner.Space()
		sps.adoptUsersRows(key, user, space, private, entries, refuse)
	} else {
		var cut adoptCutOff
		if err := sps.nameFreeButFolder(key); err != nil && !(resuming && errors.As(err, &cut)) {
			refuse("taken", err)
		}
		if err := CheckSpaceEntries(sps.LatestSettings(), entries); err != nil {
			refuse("members", err)
		} else if !keepsOwner(entries) {
			refuse("members", errors.New("no entry owns the space: give one, as +alice:owns"))
		}
	}
	switch listed, err := sps.RepoListed(key); {
	case err != nil:
		refuse("taken", err)
	case listed:
		refuse("taken", fmt.Errorf("%s is on %s/%s: Zonewiki made its repository, so it is a space's already", key,
			people.StateDirName, store.ReposListName))
	}
	return refused
}

// adoptUsersRows: AdoptSpaceChecks' rows of the user's space key, their
// private space (where private) or personal one, each refusal given to
// refuse: the user is the wiki's, no entries, a private space's file
// not there (or one that can't be looked at).
func (sps *Spaces) adoptUsersRows(key, user, space string, private bool, entries []people.SpaceEntry, refuse func(string, error)) {
	if s := sps.LatestSettings(); s == nil || s.Users[user] == nil {
		refuse("name", fmt.Errorf("%s is no user of the wiki: %s would be a user's space", user, key))
	}
	if len(entries) > 0 {
		refuse("members", fmt.Errorf("%s is %s's alone: it takes no entries", key, user))
	}
	if !private {
		return
	}
	if there, err := sps.SpaceFileThere(privateSpaceFile(user, space)); there {
		refuse("taken", fmt.Errorf("%s has a private space %s already (its file %s), or the file can't be looked at (%v)", user, space,
			people.SpaceFileName(privateSpaceFile(user, space)), err))
	}
}

// AdoptSpaceOnHost writes the file of the made space name that adopt
// took in, by the host, under the settings lock h it holds from its last
// check (A8) to this write (A13): its entries, one of which owns, and
// the title where given, with one line in .zone/spaces.log
// (writeNewSpace's file through EditHeldSpaceFile: the shared lock that
// ChangeSpaceFile takes would wait on h for ever). Refused as taken
// where a file is there (zonewiki space adopt says it). It asks nothing
// else of the name or the entries: the caller has run AdoptSpaceChecks
// under h (A8) on these entries, as at A13 the key is listed and its
// folder there, which those checks refuse.
func (sps *Spaces) AdoptSpaceOnHost(h *store.SettingsLock, name, title string, entries []people.SpaceEntry) error {
	path, err := sps.HeldSpaceFile(h, name)
	if err != nil {
		return err
	}
	defer sps.TakeSpacesNow() // safe under h: see the comment on the private space's
	return sps.writeNewSpaceFile(name, strings.TrimSpace(title), entries, nil, func(edit people.SpaceEdit) error {
		return sps.EditHeldSpaceFile(path, "", name, edit)
	})
}

// AdoptPrivateSpaceOnHost writes the file of user's private space name
// that adopt took in, under the settings lock h it holds: its title (its
// name where empty), no log line (as MakePrivateSpaceOp), written only
// where there is no file (one there refuses as taken). As
// AdoptSpaceOnHost, the caller has run AdoptSpaceChecks under h (A8).
func (sps *Spaces) AdoptPrivateSpaceOnHost(h *store.SettingsLock, user, name, title string) error {
	have := false
	write := func(f *settingsfile.File) bool {
		have = strings.TrimSpace(f.Text()) != ""
		return !have
	}
	// TakeSpacesNow takes ReloadMu under h: the one taker of the settings
	// lock under ReloadMu, the reload's naming (nameAtReload), runs only
	// while the settings have no users, which adopt's spaces need (check
	// details 1), so the two never wait on each other.
	defer sps.TakeSpacesNow()
	err := sps.writePrivateTitle(user, name, title, write, nil, func(file string, read func(string) people.Space,
		edit func(*settingsfile.File, people.Space), after func() error) error {
		return sps.WriteHeldSpaceFile(h, file, read, edit, after)
	})
	if err == nil && have {
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return err
}

// adoptCutOffAt: why the store key is taken by an adopt cut off in its
// switch that names it (store.AdoptSwitchKey: its folder may be in the
// archive, Zonewiki's repository not yet in place); a journal that
// can't be read takes every key. Nil where neither.
func (sps *Spaces) adoptCutOffAt(key string) error {
	cut, err := sps.AdoptSwitchKey()
	switch {
	case err != nil:
		return err
	case cut == key:
		return adoptCutOff{key}
	}
	return nil
}

// adoptCutOff: adoptCutOffAt's refusal of the key of an adopt cut off in
// its switch, which the rerun finishing it passes over (AdoptSpaceChecks).
type adoptCutOff struct{ key string }

func (c adoptCutOff) Error() string {
	return fmt.Sprintf("an adopt of %s was cut off in its switch: zonewiki space adopt %s finishes it", c.key, c.key)
}

// privateKeyClaimed: why a private space's store key, its file to be
// made, is taken: an adopt cut off in its switch names it
// (adoptCutOffAt), or, where each space is a store, something lies at
// its folder or can't be looked at (StoreFolderThere, check F4, as
// keyFolderOnDisk for a made space) and the key isn't on the list of the
// repositories Zonewiki made, or the list can't be read (RepoListed). A
// listed folder is the space's own, kept by a removed private space or a
// Make private cut off after its move, and becomes the space as it is.
// Nil where neither.
func (sps *Spaces) privateKeyClaimed(key string) error {
	if err := sps.adoptCutOffAt(key); err != nil {
		return err
	}
	if sps.Layout() != place.SpaceStores || !sps.StoreFolderThere(key) {
		return nil
	}
	listed, err := sps.RepoListed(key)
	switch {
	case err != nil:
		return err
	case !listed:
		return fmt.Errorf("%s is there, no space's yet", key)
	}
	return nil
}

// keyFolderOnDisk: where each space is a store (SpaceStores), something
// lies at the place of the made space name's folder, or it can't be
// looked at (StoreFolderThere): a repository Zonewiki didn't make there
// has no store, so FolderLies can't see it (check F4).
func (sps *Spaces) keyFolderOnDisk(name string) bool {
	return sps.Layout() == place.SpaceStores && sps.StoreFolderThere(sps.Layout().SpaceFolder(name))
}

// folderHoldsOthersGit: the made space name's folder holds a .git, or
// one that can't be looked at, and its key isn't on the list of the
// repositories Zonewiki made (or the list can't be read): such a folder
// is adopt's to take, its history with it, never --existing-folder's
// (check S4). Only where each space is a store: in one store a space's
// folder is no store key, and adopt doesn't run there.
func (sps *Spaces) folderHoldsOthersGit(name string) bool {
	if sps.Layout() != place.SpaceStores {
		return false
	}
	folder := sps.Layout().SpaceFolder(name)
	if there, err := sps.StoreRepoThere(folder); err == nil && !there {
		return false
	}
	listed, err := sps.RepoListed(folder)
	return err != nil || !listed
}
