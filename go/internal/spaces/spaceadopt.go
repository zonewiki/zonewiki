// The host's doors for zonewiki space adopt (design-8 4.3 and 4.5): the
// checks of the name and the people that read the spaces' book, the
// spaces' files and the wiki's state files (AdoptSpaceChecks, at A1 and
// again under the settings lock at A8), and the space's file written
// under that held lock (AdoptSpaceFileOnHost; a personal space has
// none). Until adopt lists the key its folder has no
// store, so nothing here asks the stores (check F4). The key of an adopt
// cut off in its switch is taken for every maker of a space
// (adoptCutOffAt, check F2).

package spaces

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// AdoptResume: how far the adopt of a key got before the run that
// AdoptSpaceChecks judges, by its journal: nowhere (a first run, or one
// whose stage is staged again); cut off in its switch, whose journal
// takes the key from every other maker but not from the rerun that
// finishes it; or cut off once A13 began, so the key on the list and
// the space's file (or a private space's) are the adopt's own writes.
type AdoptResume int

const (
	// AdoptFirst: no adopt of the key was cut off before this run.
	AdoptFirst AdoptResume = iota
	// AdoptInSwitch: the run finishes the key's adopt cut off in its
	// switch, before A13: the journal's hold on the key isn't a taker's.
	AdoptInSwitch
	// AdoptListing: the run finishes the key's adopt cut off once A13
	// began: the key on the list and the space's file are its own too.
	AdoptListing
)

// AdoptRefusal: one reason AdoptSpaceChecks refuses a key: its word
// (name, taken, members, format: zonewiki space adopt's refused: WORD) and why.
type AdoptRefusal struct{ Word, Text string }

// AdoptSpaceChecks: why the store key (a made space's name, ~/<user>/<name>
// or ~/<user>/home) can't be adopted with the title and entries, each
// with its word; none where it can. A made space's name is free but for
// its folder (nameFreeButFolder) and its entries a list that keeps an
// owner; a private or personal space's user is the wiki's, a private
// one has no file, and neither takes entries; no key is on the list of
// the repositories Zonewiki made. The key's own spelling is adopt's
// (adopt.KeyKind); one that is no space's here is refused too, and any
// on a wiki not named yet (adoptNotNamed) or whose spaces' files can't be
// listed (spaceFilesAwayOnHost). What
// can't be read refuses. at: how far key's own adopt got before (a
// rerun's journal, AdoptResume), whose writes these rows don't count as
// a taker's; at AdoptListing with the space's file there, the file names
// the members, and the entries and the user aren't asked (adoptKindRows).
func (sps *Spaces) AdoptSpaceChecks(key, title string, entries []people.SpaceEntry, at AdoptResume) []AdoptRefusal {
	owner, ok := sps.Layout().FolderOwner(key)
	if !ok || key == place.MainSpaceName || !place.IsStoreKey(key) {
		return []AdoptRefusal{{Word: "name", Text: fmt.Sprintf("%q is no space's folder adopt takes", key)}}
	}
	var refused []AdoptRefusal
	refuse := func(word string, err error) { refused = append(refused, AdoptRefusal{Word: word, Text: err.Error()}) }
	if title != "" && people.SpaceTitleBad(strings.TrimSpace(title)) {
		refuse("name", errors.New("the title is no space's: it holds a character that turns the text or controls the terminal, or is too long"))
	}
	if at == AdoptFirst {
		sps.adoptNotNamed(refuse)
		if err := sps.spaceFilesAwayOnHost(); err != nil { // its file couldn't be written once its repository is in place
			refuse("taken", err)
		}
	}
	listed, err := sps.RepoListed(key)
	sps.adoptKindRows(key, owner, entries, at, listed && err == nil, refuse)
	switch {
	case at == AdoptListing:
	case err != nil:
		refuse("taken", err)
	case listed:
		refuse("taken", fmt.Errorf("%s is on %s/%s: Zonewiki made its repository, so it is a space's already", key,
			people.StateDirName, store.ReposListName))
	}
	return refused
}

// adoptNotNamed: AdoptSpaceChecks' row of a wiki not named yet
// (store.UnnamedIn), given to refuse: a repository taken in may hold a
// user's commits, and the naming, which asks every repository
// (HadUsersBefore), would then be refused for good. Until the naming is
// done, so with the first user added and not started since too. Not asked
// of a run that finishes a switch: half a switch helps no one.
func (sps *Spaces) adoptNotNamed(refuse func(string, error)) {
	switch unnamed, err := store.UnnamedIn(sps.Cfg.Data); {
	case err != nil:
		refuse("format", fmt.Errorf("%s can't be read (%v), to see whether the wiki is named", store.FormatFileName, err))
	case unnamed:
		refuse("format", fmt.Errorf("the wiki has no user yet, or wasn't started since its first one was added (%s says so): add the first "+
			"user first (zonewiki user add NAME), start Zonewiki once, then adopt", store.FormatFileName))
	}
}

// adoptKindRows: AdoptSpaceChecks' rows of the store key by its kind,
// owner (a made space's, adoptMadeRows; a user's, adoptUsersRows), each
// refusal given to refuse. None at AdoptListing once the run cut off
// wrote what rules the space (adoptListingWritten); listed: the key is
// on .zone/repos, read without error.
func (sps *Spaces) adoptKindRows(key string, owner taskmodel.Owner, entries []people.SpaceEntry, at AdoptResume, listed bool, refuse func(string, error)) {
	user, personal := owner.User()
	space, private := owner.Space()
	switch {
	case at == AdoptListing && sps.adoptListingWritten(key, owner, listed):
	case personal:
		sps.adoptUsersRows(key, user, space, private && at != AdoptListing, entries, refuse)
	default:
		sps.adoptMadeRows(key, entries, at, refuse)
	}
}

// adoptListingWritten: what rules the space of the store key, owner
// its kind, is there, written by the run cut off at A13: a made or
// private space's file, which names the members, so the journal's
// entries and user are moot (a user or entry removed since can't keep
// the adopt cut off for ever), and a grant or watch naming the live
// space is its own; a personal space's key on .zone/repos (it has no
// file), from where a removed user's home is any removed user's: listed,
// which AdoptSpaceChecks read (a list that can't be read is no listing).
func (sps *Spaces) adoptListingWritten(key string, owner taskmodel.Owner, listed bool) bool {
	user, personal := owner.User()
	space, private := owner.Space()
	switch {
	case !personal:
		return sps.adoptFileThere(key)
	case private:
		return sps.adoptFileThere(privateSpaceFile(user, space))
	}
	return listed
}

// adoptFileThere: the space's file (a made space's name, or a private
// one's ~user/name) is there and could be looked at; one that can't be
// is not, so its rows still run and refuse.
func (sps *Spaces) adoptFileThere(file string) bool {
	there, err := sps.SpaceFileThere(file)
	return there && err == nil
}

// adoptMadeRows: AdoptSpaceChecks' rows of the made space key, its file
// not there (or not at AdoptListing), each refusal given to refuse: its
// name free but for its folder (nameFreeButFolder; the journal's own
// hold passed on a rerun, AdoptInSwitch or AdoptListing), and its
// entries the wiki's people in a list that keeps an owner.
func (sps *Spaces) adoptMadeRows(key string, entries []people.SpaceEntry, at AdoptResume, refuse func(string, error)) {
	var cut adoptCutOff
	if err := sps.nameFreeButFolder(key); err != nil && !(at != AdoptFirst && errors.As(err, &cut)) {
		refuse("taken", err)
	}
	if err := CheckSpaceEntries(sps.LatestSettings(), entries); err != nil {
		refuse("members", err)
	} else if !keepsOwner(entries) {
		refuse("members", errors.New("no entry owns the space: give one, as +alice:owns"))
	}
}

// adoptUsersRows: AdoptSpaceChecks' rows of the user's space key, their
// private space or personal one, each refusal given to refuse: the user
// is the wiki's, no entries, and where fileFree, a private space's file
// not there (or one that can't be looked at) and no space's move left
// open that names the key (SequencesNaming).
func (sps *Spaces) adoptUsersRows(key, user, space string, fileFree bool, entries []people.SpaceEntry, refuse func(string, error)) {
	if s := sps.LatestSettings(); s == nil || s.Users[user] == nil {
		refuse("name", fmt.Errorf("%s is no user of the wiki: %s would be a user's space", user, key))
	}
	if len(entries) > 0 {
		refuse("members", fmt.Errorf("%s is %s's alone: it takes no entries", key, user))
	}
	if !fileFree {
		return
	}
	if there, err := sps.SpaceFileThere(privateSpaceFile(user, space)); there {
		refuse("taken", fmt.Errorf("%s has a private space %s already (its file %s), or the file can't be looked at (%v)", user, space,
			people.SpaceFileName(privateSpaceFile(user, space)), err))
	}
	if err := sps.SequencesNaming(storage.StoreKey(key)); err != nil {
		refuse("taken", err)
	}
}

// AdoptSpaceFileOnHost writes the space's file of the store key that
// zonewiki space adopt took in (design-8 4.5, A13), under the settings
// lock h it holds from its last check (A8): a made space's
// (adoptMadeFile: its entries and title, one log line), a private
// space's (adoptPrivateFile: its title), a personal space's none. A file
// already there (the run's own before it was cut off, or another's) is
// left as it is, no error: left says of it, for the caller to say
// (adoptFileLeft); "" where the file is written or there is none.
func (sps *Spaces) AdoptSpaceFileOnHost(h *store.SettingsLock, key, title string, entries []people.SpaceEntry) (left string, err error) {
	owner, ok := sps.Layout().FolderOwner(key)
	if !ok || key == place.MainSpaceName || !place.IsStoreKey(key) {
		return "", fmt.Errorf("%q is no space's folder adopt takes", key)
	}
	user, personal := owner.User()
	space, private := owner.Space()
	file := key
	switch {
	case !personal:
		err = sps.adoptMadeFile(h, key, title, entries)
	case private:
		file = privateSpaceFile(user, space)
		err = sps.adoptPrivateFile(h, user, space, title)
	}
	if rf, ok := refusal.RefusalOf(err); ok && rf.Kind == refusal.RefusedExists {
		return sps.adoptFileLeft(file, entries), nil
	}
	return "", err
}

// adoptFileLeft: what AdoptSpaceFileOnHost says of the space's file it
// left (a made space's name, or a private one's ~user/name): that it
// can't be read, that its members differ from the adopt's entries (a
// file written by hand), or that they are the adopt's (the run's own
// before it was cut off). The file's members rule, whichever.
func (sps *Spaces) adoptFileLeft(file string, entries []people.SpaceEntry) string {
	sp := sps.ReadSpace(file)
	if sp.Broken != "" {
		return fmt.Sprintf("it can't be read (%s)", sp.Broken)
	}
	words := func(es []people.SpaceEntry) []string {
		out := make([]string, len(es))
		for i, e := range es {
			out[i] = e.String()
		}
		return slices.Sorted(slices.Values(out))
	}
	have, want := words(sp.Entries), words(entries)
	if slices.Equal(have, want) {
		return "its members are the adopt's"
	}
	said := func(w []string) string {
		if len(w) == 0 {
			return "none"
		}
		return strings.Join(w, ", ")
	}
	return fmt.Sprintf("its members %s differ from the adopt's entries %s", said(have), said(want))
}

// adoptMadeFile writes the file of the made space name that adopt
// took in, by the host, under the settings lock h it holds from its last
// check (A8) to this write (A13): its entries, one of which owns, and
// the title where given, with one line in .zone/spaces.log
// (writeNewSpace's file through EditHeldSpaceFile: the shared lock that
// ChangeSpaceFile takes would wait on h for ever). Refused as taken
// where a file is there (zonewiki space adopt says it). It asks nothing
// else of the name or the entries: the caller has run AdoptSpaceChecks
// under h (A8) on these entries, as at A13 the key is listed and its
// folder there, which those checks refuse.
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
// adoptMadeFile, the caller has run AdoptSpaceChecks under h (A8).
func (sps *Spaces) adoptPrivateFile(h *store.SettingsLock, user, name, title string) error {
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

// keyHeld: why the store key is taken though nothing may show at it yet:
// a space's move left open (Share…, Make private) goes to it or leaves it
// (SequencesNaming; its next start would put the space there, whoever's
// the key is then), or an adopt cut off names it (adoptCutOffAt). What
// can't be read takes every key. Nil where neither. Takes no lock.
func (sps *Spaces) keyHeld(key string) error {
	if err := sps.SequencesNaming(storage.StoreKey(key)); err != nil {
		return err
	}
	return sps.adoptCutOffAt(key)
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
// made, is taken: a space's move left open or an adopt cut off in its
// switch names it (keyHeld), or something lies at its folder that no store
// keeps or can't be looked at (PlaceOnDisk, check F4, as FolderLies for a
// made space; a wiki kept whole, SQLite's too, asks no disk) and the key
// isn't on the list of the
// repositories Zonewiki made, or the list can't be read (RepoListed). A
// listed folder is the space's own, kept by a removed private space or a
// Make private cut off after its move, and becomes the space as it is.
// Nil where neither.
func (sps *Spaces) privateKeyClaimed(key string) error {
	if err := sps.keyHeld(key); err != nil {
		return err
	}
	if there, _, err := sps.PlaceOnDisk(key); err != nil || !there {
		return err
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
