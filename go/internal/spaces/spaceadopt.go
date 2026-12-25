// The host's doors for zonewiki space adopt: the checks of the name, its
// place and the people that read the spaces' book, the spaces' files and
// the wiki's state files (AdoptSpaceChecks, before the stage and again
// under the settings lock), and the space's file written under that held
// lock (AdoptSpaceFileOnHost; a personal space has none). Until adopt lists
// the key its folder has no store, so nothing here asks the stores (check
// F4). A key on .zone/repos is taken for every maker of a space (keyHeld),
// so one an adopt was cut off with stays held.

package spaces

import (
	"errors"
	"fmt"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// AdoptRefusal: one reason AdoptSpaceChecks refuses a key: its word
// (name, taken, members, format: zonewiki space adopt's refused: WORD) and why.
type AdoptRefusal struct{ Word, Text string }

// AdoptSpaceChecks: why the store key (a made space's name, ~/<user>/<name>
// or ~/<user>/home) can't be adopted with the title and entries, each
// with its word; none where it can. A made space's name is free
// (nameUnused), its entries a list that keeps an owner and its title
// without a lock (mdtext.HasLockSign); a private or
// personal space's user is the wiki's, a private one has no file, and
// neither takes entries; no deletion left open names the key
// (SequencesNaming), and its place is free (adoptPlace). The key's own
// spelling is adopt's (adopt.KeyKind); one that is no space's here is
// refused too, and any on a wiki not named yet (adoptNotNamed) or whose
// spaces' files can't be listed (spaceFilesAwayOnHost). What can't be read
// refuses. cut: the key's line of the list where an adopt was cut off once
// its repository was in place, the zero one where none was: what lies there
// is the caller's to judge (Store.AdoptedHead). In a dry run what an adopt
// was cut off with may still wait in its temp folder, which a real one has
// put in place before (Store.FinishAdopts): said only there.
func (sps *Spaces) AdoptSpaceChecks(key, title string, entries []people.SpaceEntry, dryRun bool) (cut store.RepoMade, refused []AdoptRefusal) {
	owner, ok := place.FolderOwner(key)
	if !ok || key == place.MainSpaceName || !place.IsStoreKey(key) {
		return cut, []AdoptRefusal{{Word: "name", Text: fmt.Sprintf("%q is no space's folder adopt takes", key)}}
	}
	refuse := func(word string, err error) { refused = append(refused, AdoptRefusal{Word: word, Text: err.Error()}) }
	if title != "" && people.SpaceTitleBad(strings.TrimSpace(title)) {
		refuse("name", errors.New("the title is no space's: it holds a character that turns the text or controls the terminal, or is too long"))
	}
	sps.adoptNotNamed(refuse)
	if err := sps.spaceFilesAwayOnHost(); err != nil { // its file couldn't be written once its repository is in place
		refuse("taken", err)
	}
	if err := sps.SequencesNaming(storage.StoreKey(key)); err != nil {
		refuse("taken", err)
	}
	if user, personal := owner.User(); personal {
		space, _ := owner.Space()
		sps.adoptUsersRows(key, user, space, entries, refuse)
	} else {
		if mdtext.HasLockSign(title) {
			refuse("name", refusal.Refuse(msgSpaceTitleLock))
		}
		sps.adoptMadeRows(key, entries, refuse)
	}
	return sps.adoptPlace(key, dryRun, refuse), refused
}

// adoptPlace: AdoptSpaceChecks' rows of what the list of the repositories
// Zonewiki made says of the store key and of what lies at its place, in any
// case of the name. The key's line where an adopt put it there and its
// folder is there: a made or private space's file, where it has one, refuses
// by its own row.
func (sps *Spaces) adoptPlace(key string, dryRun bool, refuse func(string, error)) (cut store.RepoMade) {
	m, listed, err := sps.RepoListed(key)
	if err != nil {
		refuse("taken", err)
		return cut
	}
	at, err := sps.StorePlaceAt(key)
	if err != nil {
		refuse("taken", err)
		return cut
	}
	list := people.StateDirName + "/" + store.ReposListName
	user, isHome := homeUser(storage.StoreKey(key))
	switch {
	case listed && at == "":
		why := "if its disk isn't mounted, mount it; "
		if dryRun {
			why += "if an adopt of it was cut off, a run without --dry-run finishes it; "
		}
		refuse("taken", fmt.Errorf("%s is on %s and its folder isn't there: %sonly if you moved the folder away on purpose, stop Zonewiki, take its line out of %s, then adopt again", key, list, why, list))
	case listed && m.How == store.RepoByAdopt: // Store.AdoptedHead refuses another's line too: the maker's commit has no parent
		return m
	case listed && isHome:
		refuse("taken", fmt.Errorf("%s is there already, as a start makes it: to adopt one in its place, stop Zonewiki, move that folder, which holds %s's pages, out of the wiki's folder, take its line out of %s, then adopt again", key, user, list))
	case listed:
		refuse("taken", fmt.Errorf("%s is on %s: Zonewiki made its repository, so it is a space's already", key, list))
	default:
		if there, _, err := sps.StorePlaceOnDisk(key); err != nil {
			refuse("taken", err)
		} else if there {
			refuse("taken", fmt.Errorf("something lies at the place of %s in the wiki's folder already, in some case of the name: move it out of the wiki's folder; a repository there is adopted from where it is then", key))
		}
	}
	return cut
}

// adoptNotNamed: AdoptSpaceChecks' row of a wiki not named yet
// (store.UnnamedIn), given to refuse: a repository taken in may hold a
// user's commits, and the naming, which asks every repository
// (HadUsersBefore), would then be refused for good. Until the naming is
// done, so with the first user added and not started since too.
func (sps *Spaces) adoptNotNamed(refuse func(string, error)) {
	switch unnamed, err := store.UnnamedIn(sps.Cfg.Data); {
	case err != nil:
		refuse("format", fmt.Errorf("%s can't be read (%v), to see whether the wiki is named", store.FormatFileName, err))
	case unnamed:
		refuse("format", fmt.Errorf("the wiki has no user yet, or wasn't started since its first one was added (%s says so): add the first "+
			"user first (zonewiki user add NAME), start Zonewiki once, then adopt", store.FormatFileName))
	}
}

// adoptMadeRows: AdoptSpaceChecks' rows of the made space key, each
// refusal given to refuse: nothing but its place takes its name
// (nameUnused), and its entries the wiki's people in a list that keeps an
// owner.
func (sps *Spaces) adoptMadeRows(key string, entries []people.SpaceEntry, refuse func(string, error)) {
	if err := sps.nameUnused(key); err != nil {
		refuse("taken", err)
	}
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		refuse("members", err)
	} else if !keepsOwner(entries) {
		refuse("members", errors.New("no entry owns the space: give one, as +alice:owns"))
	}
}

// adoptUsersRows: AdoptSpaceChecks' rows of the user's space key, their
// private space of that name, or personal one (space ""), each refusal
// given to refuse: the user is the wiki's, no entries, and a private
// space's file isn't there (nor one that can't be looked at).
func (sps *Spaces) adoptUsersRows(key, user, space string, entries []people.SpaceEntry, refuse func(string, error)) {
	if s := sps.Settings(); s == nil || s.Users[user] == nil {
		refuse("name", fmt.Errorf("%s is no user of the wiki: %s would be a user's space", user, key))
	}
	if len(entries) > 0 {
		refuse("members", fmt.Errorf("%s is %s's alone: it takes no entries", key, user))
	}
	if space == "" {
		return
	}
	if there, err := sps.SpaceFileThere(PrivateSpaceFile(user, space)); there {
		refuse("taken", fmt.Errorf("%s has a private space %s already (its file %s), or the file can't be looked at (%v)", user, space,
			people.SpaceFileName(PrivateSpaceFile(user, space)), err))
	}
}

// AdoptSpaceFileOnHost writes the space's file of the store key that
// zonewiki space adopt put in place, under the settings lock h it holds
// from its last check: a made space's (adoptMadeFile: its entries and
// title, one log line), a private space's (adoptPrivateFile: its title), a
// personal space's none. A file already there is refused, never written
// over: from the file on people read the space.
func (sps *Spaces) AdoptSpaceFileOnHost(h *store.SettingsLock, key, title string, entries []people.SpaceEntry) error {
	owner, ok := place.FolderOwner(key)
	if !ok || key == place.MainSpaceName || !place.IsStoreKey(key) {
		return fmt.Errorf("%q is no space's folder adopt takes", key)
	}
	user, personal := owner.User()
	space, private := owner.Space()
	switch {
	case !personal:
		return sps.adoptMadeFile(h, key, title, entries)
	case private:
		return sps.adoptPrivateFile(h, user, space, title)
	}
	return nil
}

// adoptMadeFile writes the file of the made space name that adopt
// took in, by the host, under the settings lock h it holds from its last
// check to this write: its entries, one of which owns, and
// the title where given, with one line in .zone/spaces.log
// (writeNewSpace's file through EditHeldSpaceFile: the shared lock that
// ChangeSpaceFile takes would wait on h for ever). Refused as taken
// where a file is there (zonewiki space adopt says it). It asks nothing
// else of the name or the entries: the caller has run AdoptSpaceChecks
// under h on these entries.
func (sps *Spaces) adoptMadeFile(h *store.SettingsLock, name, title string, entries []people.SpaceEntry) error {
	path, err := sps.HeldSpaceFile(h, name)
	if err != nil {
		return err
	}
	defer sps.TakeSpacesNow() // safe under h: see the comment on the private space's
	return sps.writeNewSpaceFile(name, strings.TrimSpace(title), entries, nil, func(edit people.SpaceEdit) error {
		return sps.EditHeldSpaceFile(path, "", name, edit)
	})
}

// adoptPrivateFile writes the file of user's private space name
// that adopt took in, under the settings lock h it holds: its title (its
// name where empty), no log line (as MakePrivateSpaceOp), written only
// where there is no file (one there refuses as taken). As
// adoptMadeFile, the caller has run AdoptSpaceChecks under h.
func (sps *Spaces) adoptPrivateFile(h *store.SettingsLock, user, name, title string) error {
	may := func(f *settingsfile.File, was people.Space) error {
		if strings.TrimSpace(f.Text()) != "" || was.Broken != "" { // an emptied one is there too
			return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
		}
		return nil
	}
	// TakeSpacesNow takes ReloadMu under h, against the order (store's
	// ShareSettings): a reload's naming and a space's deletion for good take
	// the settings lock under ReloadMu. ReloadMu is this process's own, and
	// adopt is a command's, which runs neither beside it.
	defer sps.TakeSpacesNow()
	return sps.writePrivateTitle(user, name, title, may, nil, func(file string, read func(string) people.Space,
		edit func(*settingsfile.File, people.Space) error, after func()) error {
		return sps.WriteHeldSpaceFile(h, file, read, edit, after)
	})
}

// keyHeld: why the store key is taken though nothing may show at it yet:
// a space's deletion left open names it (SequencesNaming: what is made
// there meanwhile would be in its way), or it is on the list of the
// repositories Zonewiki made: a space's, or one an adopt was cut off with,
// whose history the members of a space made there would read. What can't be
// read takes every key. Nil where neither. Takes no lock.
func (sps *Spaces) keyHeld(key string) error {
	if err := sps.SequencesNaming(storage.StoreKey(key)); err != nil {
		return err
	}
	switch _, listed, err := sps.RepoListed(key); {
	case err != nil:
		return err
	case listed:
		return fmt.Errorf("%s is on %s/%s: a repository Zonewiki made or an adopt put there", key, people.StateDirName, store.ReposListName)
	}
	return nil
}

// privateKeyClaimed: why a private space's store key, its file to be
// made, is taken: a space's deletion left open names it or it is listed
// (keyHeld), or something lies at its place, which no
// space keeps as it has no file: a folder, whoever made it, a file, a
// link, in any case of the name (FolderLies, as for a made space's name),
// or what lies there can't be told, which the log says, not the refusal.
// Nil where neither.
func (sps *Spaces) privateKeyClaimed(key string) error {
	if _, _, err := sps.PlaceOnDisk(key); err != nil {
		return err
	}
	if sps.FolderLies(key) {
		return placeKept{key}
	}
	return sps.keyHeld(key)
}

// placeKept: privateKeyClaimed's refusal of a key at whose place
// something lies that no space keeps.
type placeKept struct{ key string }

func (k placeKept) Error() string {
	return fmt.Sprintf("something lies at %s that no space keeps", k.key)
}

// folderHoldsOthersGit: the made space name's folder holds a .git, or
// one that can't be looked at, and its key isn't on the list of the
// repositories Zonewiki made (or the list can't be read): such a folder
// is adopt's to take, its history with it, never --existing-folder's
// (check S4).
func (sps *Spaces) folderHoldsOthersGit(name string) bool {
	folder := place.SpaceFolder(name)
	if there, err := sps.StoreRepoThere(folder); err == nil && !there {
		return false
	}
	_, listed, err := sps.RepoListed(folder)
	return err != nil || !listed
}
