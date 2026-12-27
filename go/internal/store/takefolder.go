// The wiki's folder taken (TakeFolder): its config set, the folder
// checked as the start checks it (folderRefusal); then the table of its stores read from the folders, judged by the
// registry (scanStores, design-6e section 3). A store listed whose folder
// has no repository is a key that can't be opened (unopenableErr): never
// read as an empty history.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// TakeFolder: the wiki's folder cfg names taken by the store: Cfg set,
// its table refusing every read and write until the settings are in
// effect and scanStores reads it (errNotScanned), a new wiki's too.
// Where the folder is refused (folderRefusal), its error, and the
// table refuses with it: nothing of a folder taken before stays with
// the new Cfg. An import (Importing) is told nothing of an older format
// (IsOlderFormat: one cut off left it there, or its own check of the
// folder refuses it), but the table refuses it too. With SplitStores (a
// test's) the one setter of the table's stores.
// The pages opened before are closed first, so that ones still held keep
// their keys and say so, never read the table that refuses or the new
// one; then Cfg is set under both tables' locks (pageStore's first), the
// table refusing (errTaking) with gen bumped, in one step: a scan reads
// the folder and gen together (one of the folder before writes nothing),
// and no reader sees the new folder with the old table while its files
// are read.
// Open to main for a start or a command on the host, to web and mcp for
// their tests alone (the folder taken anew, so that no part of the wiki
// can be told), to wikitest for a test's wiki.
//
//zone:door main web mcp wikitest
func (st *Store) TakeFolder(cfg *Config) error {
	st.pageStore.Lock()
	st.dropPagesLocked()
	st.repos.Lock()
	st.Cfg = cfg
	st.repos.refused = errTaking
	st.repos.gen++
	st.repos.Unlock()
	st.pageStore.Unlock()
	err := st.folderRefusal()
	switch {
	case err != nil:
		st.setStores(nil, false, false, err)
		if st.Importing && IsOlderFormat(err) && st.UnfinishedImport() != nil {
			return nil
		}
	case openStore != nil:
		// A store that keeps a wiki whole: its one store "" (StoreOf), no
		// scan, as no folder is a store.
		st.setStores([]storage.StoreKey{""}, false, false, nil)
	default:
		st.setStores(nil, false, true, errNotScanned)
	}
	return err
}

// stepScanRead: a scan has read the folders and not yet put what it
// read (scanStores): a test's write there makes a store meanwhile.
const stepScanRead Step = "scan-read"

// errNotTaken: why the table of a store that took no folder yet (New)
// refuses every read and write: never an empty list of stores.
var errNotTaken = errors.New("no wiki's folder is taken yet: its stores aren't told")

// errNotScanned: why a wiki kept in a store per space refuses every read
// and write between TakeFolder and its first scan (scanStores).
var errNotScanned = errors.New("the wiki's stores aren't read yet: they are read from its folders once its settings are in effect")

// errTaking: why the table refuses every read and write while TakeFolder
// reads the folder it takes.
var errTaking = errors.New("the wiki's folder is being taken: its stores aren't told yet")

// olderFormat: folderRefusal's refusal of a git wiki in format 1, 2 or 3,
// in its own words (IsOlderFormat).
type olderFormat struct{ error }

// IsOlderFormat: err is TakeFolder's refusal of a git wiki in format 1, 2
// or 3, which the start tells after a move cut off there (startRefusal)
// and an import passes over (Importing). Not that of a store that keeps a
// wiki whole: no wiki of its was ever kept so.
func IsOlderFormat(err error) bool { return errors.As(err, new(olderFormat)) }

// folderRefusal: why the wiki's folder isn't taken, nil where it is: an import
// that didn't finish there refused first (UnfinishedImport; not for the
// import that starts over, Importing), as every other check would judge
// the half wiki it left for something else; the other store's wiki next
// (OtherStoreError), before anything is read; a change of format not
// finished (formatUnfinishedIn) next, so no command takes such a folder and
// its words come before any check that would speak of the .git the
// change moved away; an adopt 0.9.0 was cut off in (AdoptCutOffIn), for
// the start and every command; a command's FormatRefusal (a format not served:
// format 3 and older), so it refuses before it reads anything; then its
// format: ReposFormat is taken, and none (a new wiki) where the
// folder shows no store per space (splitWikiErrorIn; not asked by a store
// that keeps a wiki whole, openStore: SQLite); any other format refused.
func (st *Store) folderRefusal() error {
	if !st.Importing {
		if err := st.UnfinishedImport(); err != nil {
			return err
		}
	}
	if err := st.OtherStoreError(); err != nil {
		return err
	}
	n, err := formatUnfinishedIn(st.Cfg.Data)
	if err != nil {
		return err
	}
	if err := AdoptCutOffIn(st.Cfg.Data); err != nil {
		return err
	}
	if st.FormatRefusal != nil {
		if err := st.FormatRefusal(st.Cfg.Data); err != nil {
			return err
		}
	}
	switch {
	case n == ReposFormat, n == 0 && openStore != nil:
		return nil
	case n == 0:
		return splitWikiErrorIn(st.Cfg.Data)
	case n < ReposFormat && openStore == nil:
		return olderFormat{formatNotServed(n)}
	}
	return formatNotServed(n)
}

// splitWikiErrorIn: why the folder data, without a format file, isn't
// taken as one store, the one check of it that the start's folderRefusal
// and the commands' FormatRefusalIn share: it holds the users' folder of a store per space (~/) or a
// store's folder with its own repository (main/.git, a space's), as a
// wiki in ReposFormat whose format file went away does (main/ alone too:
// what makes a wiki writes the file first, startNotNamed). Taken as one
// store, its spaces would read as not there and a start would make one
// repository of them all, and an older Zonewiki would make one at the
// root over the spaces' own. An error too where a folder can't be looked at.
func splitWikiErrorIn(data string) error {
	if at, err := storeRepoIn(data, ""); at != "" || err != nil {
		return formatMissing(data, at, err)
	}
	return nil
}

// storeRepoIn: the first entry of the folder data that says it keeps a
// store per space: the users' folder (~/), or a store's
// folder at its top with its own repository (main/.git, a space's); ""
// where none does; the store except's folder ("": none) and a regular
// file named as a store (a stray file) are not looked at. An error, with the entry, where one can't be looked at: never read
// as none.
func storeRepoIn(data, except string) (string, error) {
	users := place.UsersFolder()
	if _, err := os.Lstat(filepath.Join(data, filepath.FromSlash(users))); !errors.Is(err, fs.ErrNotExist) {
		return users, err
	}
	top, err := os.ReadDir(data)
	if err != nil {
		return ".", err
	}
	stray := map[string]bool{}
	for _, e := range top {
		stray[e.Name()] = e.Type().IsRegular()
	}
	for _, f := range storeFoldersIn(top, "", "") {
		if f.key == except || stray[f.key] {
			continue
		}
		if git, err := history.HasGitDir(filepath.Join(data, filepath.FromSlash(f.key))); git || err != nil {
			return f.key, err
		}
	}
	return "", nil
}

// formatMissing: splitWikiErrorIn's words for the folder data whose entry
// at says it keeps a store per space (or couldn't be looked at: err): a
// store's history not on .zone/repos (none there too) is told what is
// said of it anywhere (foreignRepoErr), for main/ what --init says
// (initForeignMain: the person's own repository never served as main's,
// and --init takes a folder without the file); a list that can't be
// read is said so; any other is told to write the format file.
func formatMissing(data, at string, err error) error {
	if err != nil {
		return fmt.Errorf("%s has no %s, and %s in it can't be looked at (%v), so whether it is a wiki kept in a "+
			"repository per space can't be told: make it readable", data, FormatFileName, at, err)
	}
	if repoKeyOK(at) {
		list, err := readReposList(data)
		if err != nil {
			return err
		}
		dir := filepath.Join(data, filepath.FromSlash(at))
		switch _, listed := list[at]; {
		case !listed && at == string(mainStore):
			return initForeignMain(dir)
		case !listed:
			return foreignRepoErr(at, dir)
		}
	}
	return fmt.Errorf("%s has no %s, but %s in it is a store of a wiki kept in a repository per space: write %d into %s "+
		"rather than start the wiki as one store", data, FormatFileName, at, ReposFormat, FormatFileName)
}

// StartStores: s put in effect (StartSettings), then the wiki's stores
// read from its folders by the settings (scanStores), the one way both are done:
// the scan's error, and the folders holding a repository that no space
// or user in s has (noOnes, A–Z within each listing). A start leaves
// those as they are (the scan logs them); an export refuses them, as its
// archive would leave them out.
// Open to main for the commands on a stopped wiki, to storetest for a
// test's start.
//
//zone:door main storetest
func (st *Store) StartStores(s *Settings) (noOnes []string, err error) {
	st.StartSettings(s)
	return st.scanStores()
}

// scanStores: the table of the wiki's stores read from its folders
// (storesOnDisk), judged by the settings in effect (the registry), and
// the folders of repositories no one's (noOnes); nothing where the table
// isn't its (scanBegins). It runs once the settings are in effect, as the registry (the
// spaces' files: StartSettings) is read with them, and again after
// anything that makes or ends a store. A first scan that fails leaves
// the table refusing, with its why. A later one never leaves no stores:
// a key the settings no longer list leaves the table all the same, a
// listed one whose folder fails keeps what it had (none, if it was no
// key), and where the registry itself can't be read the table is kept
// as it was. The pages opened before go on, on the table as it is now (a
// store become unopenable reads and lands no more: servedWay); a scan the folder
// was taken again or a store made during (gen) puts nothing and reads
// again (scanTries), setting up each store it found once. One scan at a time
// (scanMu), each reading the settings in effect once it runs, so the
// table is that of the last settings change, never an older scan's put
// over a newer one's. A store a later scan finds openable that wasn't
// (its own repository back: stillLost, or a space newly listed) is set up as GitSetup
// sets up one it finds (foundSetUp), before the put serves it: a
// committer the host's config names is kept, Zonewiki's given where
// there is none.
func (st *Store) scanStores() (noOnes []string, err error) {
	st.scanMu.Lock()
	defer st.scanMu.Unlock()
	var setUp []storage.StoreKey // set up on an earlier read: a retry says each once
	for try := 1; ; try++ {
		at, ok := st.scanBegins()
		if !ok {
			return nil, nil
		}
		stamp := reposStampOf(at.data) // before the list is read: a write meanwhile is seen by the next look
		read := storesOnDisk(at, st.Settings())
		st.stillLost(at, &read)
		if st.Steps != nil {
			_ = st.Steps(stepScanRead, Landing{}) // a test's write meanwhile; a scan has no stop
		}
		for _, key := range opening(at, read) { // before the put: none is served before it is set up
			if !slices.Contains(setUp, key) {
				st.checkAtNextStart(key)
				st.repoOf(key).foundSetUp()
				setUp = append(setUp, key)
			}
		}
		err := st.scanPut(at, read)
		if !errors.Is(err, errTableChanged) {
			st.reposSeen, st.reposScanned = stamp, true
		}
		switch {
		case errors.Is(err, errTableChanged) && try < scanTries:
			continue // read again: the settings in effect now, the table as it is now
		case err != nil:
			return nil, err
		}
		return read.noOnes, nil
	}
}

// scanTries: how often scanStores reads the folders when the table
// changed while it read them (errTableChanged), before it gives up and
// says so. Each change is one of those errTableChanged names, none of
// which comes often (a store made waits for the scan: placeMade), so a few
// reads suffice.
const scanTries = 5

// errTableChanged: why a scan put nothing: the table changed while it
// read (its gen); scanStores reads again.
var errTableChanged = errors.New("the table of the wiki's stores changed while they were read (the folder taken again, " +
	"a store gone, or one found without its repository): what was read is put nowhere")

// rescanStores: the wiki's stores read again from its folders by the
// settings now in effect (scanStores), after every change of them
// (PutInEffect: a command from outside, a hand edit, a space ended, a
// user removed). A scan that fails is said in the log, with what became
// of the table (scanStores' rules): never no stores.
func (st *Store) rescanStores() {
	if _, err := st.scanStores(); err != nil {
		oplog.Logf("the wiki's stores can't all be read again by the settings now in effect (%v): a store whose "+
			"folder fails keeps what it had, one no longer listed leaves the table; where the registry can't be "+
			"read, the table is kept as it was", err)
	}
}

// scanStart: what a scan begins from, read together under the table's
// lock: the table's gen, the folder it reads, whether git keeps a
// history (Cfg.Caps.History), and the table before (keys, unopenable;
// served: it refused nothing; none where it refused).
type scanStart struct {
	gen        uint64
	data       string
	history    bool
	served     bool
	keys       []storage.StoreKey
	unopenable map[storage.StoreKey]error
	closed     map[storage.StoreKey]error
}

// scanRead: what a scan read (storesOnDisk): the table's keys, why each
// that can't be opened can't, the closed ones (closedStores; nil where the
// registry can't judge: those before stay), the folders no one's; why it
// failed (failed: each folder's that failed, its key kept as it was in
// keys), and whole where nothing was read (the registry can't judge, or the
// list of the repositories can't be read).
type scanRead struct {
	keys       []storage.StoreKey
	unopenable map[storage.StoreKey]error
	closed     map[storage.StoreKey]error
	noOnes     []string
	failed     error
	whole      bool
}

// scanBegins: where a scan begins (scanStart); false where the table's
// keys aren't found in the wiki's folders (repos.found), which no scan
// replaces: the folder refused, a store that keeps the wiki whole, or a
// test's table, set by hand (SplitStores).
func (st *Store) scanBegins() (scanStart, bool) {
	st.repos.Lock()
	defer st.repos.Unlock()
	if !st.repos.found {
		return scanStart{}, false
	}
	at := scanStart{gen: st.repos.gen, data: st.Cfg.Data, history: st.Cfg.Caps.History, served: st.repos.refused == nil}
	if at.served {
		at.keys, at.unopenable, at.closed = slices.Clone(st.repos.keys), maps.Clone(st.repos.unopenable), maps.Clone(st.repos.closed)
	}
	return at, true
}

// scanPut: what a scan begun at at read put in the table, by
// scanStores' rules: nothing where the table changed since (gen); a
// first scan's failure kept as the why of a table that refuses, a later
// one's that read nothing (whole) leaving it as it was but for the closed
// stores, any other put, gen bumped. The scan's error, or why it put nothing.
func (st *Store) scanPut(at scanStart, read scanRead) error {
	err := read.failed
	st.repos.Lock()
	defer st.repos.Unlock()
	switch {
	case st.repos.gen != at.gen:
		err = errTableChanged
	case err != nil && (read.whole || !at.served):
		if st.repos.refused != nil {
			st.repos.refused = err
		} else if read.closed != nil {
			st.repos.closed = read.closed
		}
	default:
		st.repos.unopenable, st.repos.closed, st.repos.refused = read.unopenable, read.closed, nil
		st.putKeysLocked(read.keys)
	}
	return err
}

// opening: the keys read makes openable that at's table, a served one,
// had not (newly listed, or unopenable before), git keeping a history:
// those a later scan sets up (foundSetUp) before it puts them.
func opening(at scanStart, read scanRead) []storage.StoreKey {
	var keys []storage.StoreKey
	for _, k := range read.keys {
		if at.served && at.history && read.unopenable[k] == nil && (!slices.Contains(at.keys, k) || at.unopenable[k] != nil) {
			keys = append(keys, k)
		}
	}
	return keys
}

// storesOnDisk: the stores whose folders lie at the wiki's top (at's
// folder), in ~/ and in each ~/<user>/ (one listing each), as section 3
// of design-6e judges them, the list of the repositories Zonewiki made
// (readReposList; one that can't be read fails it whole) with it: a
// folder listed in s (storeListed) is a key, where it holds a repository
// only one on the list;
// one listed without a repository, git installed, a key that can't be
// opened (its why in unopenable); a repository no one's is logged, its
// folder in noOnes; one on the list whose folder isn't there a key that
// can't be opened too (goneOnDisk); anything else is no key. Never fewer stores where
// something can't be told: a folder that can't be looked at keeps its
// key as at had it (keptAsBefore), a listing that fails keeps every key
// of at in that folder that s still lists (keptListed: a user's folder that
// user's alone, the top or ~ all), and a registry that can't be
// read fails it whole (registryError); each failure in failed. Whatever s
// lists and is no key then is closed, or not made yet (closedStores).
func storesOnDisk(at scanStart, s *Settings) scanRead {
	if err := registryError(s); err != nil {
		return scanRead{failed: err, whole: true}
	}
	made, err := readReposList(at.data)
	if err != nil {
		return scanRead{failed: err, whole: true, closed: at.closedStores(s, made, scanRead{keys: at.keys}, unread{"": err}.failures(s))}
	}
	found, unlisted := storeFolders(at.data)
	read := scanRead{unopenable: map[storage.StoreKey]error{}}
	keptListed(at, s, unlisted, &read)
	failures := unlisted.failures(s)
	failed := unlisted.errs()
	for _, f := range found {
		dir := filepath.Join(at.data, filepath.FromSlash(place.StoreFolder(f.key)))
		if f.userNoFolder {
			read.keys = append(read.keys, userNoFolder(s, f, dir, read.unopenable)...)
			continue
		}
		key, noOne, err := at.storeOnDisk(s, made, f, dir, read.unopenable)
		switch {
		case err != nil:
			failed = append(failed, err)
			failures[storage.StoreKey(f.key)] = err
			keptAsBefore(at, storage.StoreKey(f.key), &read)
		case key:
			read.keys = append(read.keys, storage.StoreKey(f.key))
		case noOne:
			read.noOnes = append(read.noOnes, f.key)
		}
	}
	read.failed = errors.Join(append(failed, goneOnDisk(at, s, made, found, unlisted, &read)...)...)
	read.closed = at.closedStores(s, made, read, failures)
	return read
}

// goneOnDisk: each key of made, the list of the repositories Zonewiki
// made, that s lists and that has no entry among found, the folders there
// (its volume not mounted, moved away): in read a key that can't be opened
// (goneRepoErr), so that its names and task ids aren't free and no write
// makes a repository in its place. A space not made yet isn't on made: the
// maker makes it (MakeStores). A deletion for good or a move cut off between
// its folder and its line reads so until it is finished, which takes the
// line along. A key of which s can't say whether it lists it is kept as at
// had it, its error among those returned; one in a folder that couldn't be
// listed (unlisted) isn't judged. A space deleted for good or moved
// to a private space is no key (storeAwaited).
func goneOnDisk(at scanStart, s *Settings, made map[string]RepoMade, found []storeFolder, unlisted unread, read *scanRead) (failed []error) {
	there := map[string]bool{}
	for _, f := range found {
		there[f.key] = true
	}
	for name := range made {
		key := storage.StoreKey(name)
		if there[name] || unlisted.of(key) != nil || slices.Contains(read.keys, key) { // in read.keys already: userNoFolder's
			continue
		}
		switch awaited, err := storeAwaited(s, key); {
		case err != nil:
			failed = append(failed, err)
			keptAsBefore(at, key, read)
		case awaited:
			why := goneRepoErr(key, keyDir(at.data, key))
			read.keys = append(read.keys, key)
			read.unopenable[key] = why
			if was := at.unopenable[key]; was == nil || was.Error() != why.Error() {
				oplog.Logf("%v", why)
			}
		}
	}
	slices.Sort(read.keys)
	return failed
}

// keptAsBefore: the key, whose folder failed, in read as at had it: a
// key (unopenable where it was), or none where it was none.
func keptAsBefore(at scanStart, key storage.StoreKey, read *scanRead) {
	if !slices.Contains(at.keys, key) {
		return
	}
	read.keys = append(read.keys, key)
	if why := at.unopenable[key]; why != nil {
		read.unopenable[key] = why
	}
}

// keptListed: in read the keys of at in a folder that couldn't be listed
// (unlisted) that s still lists, or can't say it doesn't (storeListed), as
// at had them.
func keptListed(at scanStart, s *Settings, unlisted unread, read *scanRead) {
	for _, k := range at.keys {
		if unlisted.of(k) == nil {
			continue
		}
		if listed, err := storeListed(s, keyFolder(k)); listed || err != nil {
			keptAsBefore(at, k, read)
		}
	}
}

// keyFolder: the store key as storeFolders lists its folder (a folder):
// at the wiki's top, or a user's in ~/<user>/.
func keyFolder(key storage.StoreKey) storeFolder {
	users := place.UsersFolder()
	rest, ok := strings.CutPrefix(string(key), users+"/")
	if !ok {
		return storeFolder{key: string(key), dir: true}
	}
	user, name, _ := strings.Cut(rest, "/")
	return storeFolder{key: string(key), dir: true, user: user, name: name}
}

// storeOnDisk: f, at dir, is a key (storesOnDisk's rules), its why in
// unopenable where it can't be opened (git keeping a history: at's),
// or a repository no one's (noOne): one of no space or user listed, or
// one listed whose repository isn't on made, the list of those Zonewiki
// made (foreignRepoErr; git installed or not); an error where it can't
// be told.
func (at scanStart) storeOnDisk(s *Settings, made map[string]RepoMade, f storeFolder, dir string, unopenable map[storage.StoreKey]error) (key, noOne bool, err error) {
	listed, err := storeListed(s, f)
	switch {
	case err != nil:
		return false, false, err
	case listed && !f.dir:
		return false, false, at.neverOurs(made, storage.StoreKey(f.key), fmt.Errorf("%s, the folder of the store %q, is no folder: move it away", dir, f.key))
	case !f.dir:
		return false, false, nil
	}
	return at.folderOnDisk(listed, made, f, dir, unopenable)
}

// folderOnDisk: storeOnDisk for f, a folder at dir, listed or not: by
// whether it holds a repository and whether that is on made.
func (at scanStart) folderOnDisk(listed bool, made map[string]RepoMade, f storeFolder, dir string, unopenable map[storage.StoreKey]error) (key, noOne bool, err error) {
	git, err := history.HasGitDir(dir)
	switch {
	case err != nil && !listed: // no key whatever its .git: never kept by an error
		oplog.Logf("%s is of no space or user listed in the settings, and whether it is a repository can't be told (%v): left as it is", dir, err)
		return false, false, nil
	case err != nil:
		return false, false, err
	case listed && !git && at.history:
		unopenable[storage.StoreKey(f.key)] = at.noRepositoryFound(made, storage.StoreKey(f.key), dir)
		oplog.Logf("%v", unopenable[storage.StoreKey(f.key)])
	case !listed && git:
		oplog.Logf("%s is a repository of no space or user listed in the settings: no one's, left as it is", dir)
	case git && made[f.key] == (RepoMade{}):
		oplog.Logf("%v", foreignRepoErr(f.key, dir))
		return false, true, nil
	}
	return listed, !listed && git, nil
}

// storeFolder: an entry of the wiki's folders whose name is a store's
// key (key), whether it is a folder, and in a user's folder the user's
// name and the entry's (user, name; "" at the wiki's top).
type storeFolder struct {
	key          string
	dir          bool
	user, name   string
	userNoFolder bool // the user's folder itself is no folder (a link, a file): key their personal space's
}

// storeFolders: the entries at the wiki's top (data), in its users'
// folder (UsersFolder: ~/) and in each user's there (PrivateStoresFolder)
// whose names are a store's key in a store per space (place.IsStoreKey), A–Z
// within each listing, and a user's there that is no folder (a link, a
// file: userNoFolder); with those that can't be listed: a user's by its
// user, the top or the users' folder, and then nothing found, by "" (a
// users' folder not there: no user's stores).
func storeFolders(data string) ([]storeFolder, unread) {
	top, err := os.ReadDir(data)
	if err != nil {
		return nil, unread{"": err}
	}
	unlisted := unread{}
	found := storeFoldersIn(top, "", "")
	usersFolder := place.UsersFolder()
	users, err := os.ReadDir(filepath.Join(data, filepath.FromSlash(usersFolder)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, unread{"": err}
	}
	for _, u := range users {
		folder, ok := place.PrivateStoresFolder(u.Name())
		switch {
		case !ok || !place.UserNameRE.MatchString(u.Name()):
			if low := strings.ToLower(u.Name()); low != u.Name() && place.UserNameRE.MatchString(low) {
				oplog.Logf("%s differs from a user's folder (%s) in case alone: no store's, left as it is",
					path.Join(usersFolder, u.Name()), path.Join(usersFolder, low))
			}
			continue
		case !u.IsDir():
			found = append(found, storeFolder{key: place.UserFolder(u.Name()), user: u.Name(), userNoFolder: true})
			continue
		}
		entries, err := os.ReadDir(filepath.Join(data, filepath.FromSlash(folder)))
		if err != nil {
			unlisted[u.Name()] = err
			continue
		}
		found = append(found, storeFoldersIn(entries, folder, u.Name())...)
	}
	return found, unlisted
}

// StoreFolderOnDisk: an entry a scan reads (storeFolders), whoever's
// the settings say it is or not: its key (a user's folder itself where
// it is no folder), whether it is a folder, and its user ("" at the
// wiki's top).
// For access's strays alone: it names users' private spaces, which no one
// else may see.
type StoreFolderOnDisk struct {
	Key, User string
	Folder    bool
}

// StoreFoldersOnDisk: the entries a scan of the folder st reads finds
// (storeFolders), listed or not: what no space or user lists is told by
// them, never by the table, which leaves it out. An error where any
// listing fails, or the folder was refused or none taken: never none.
func (st *Store) StoreFoldersOnDisk() ([]StoreFolderOnDisk, error) {
	st.repos.Lock()
	cfg, refused, scans := st.Cfg, st.repos.refused, st.repos.found
	st.repos.Unlock()
	if refused != nil && !scans { // a scan that failed or is to come leaves the folder's to be told
		return nil, fmt.Errorf("the stores' folders aren't read: %w", refused)
	}
	data := cfg.Data
	found, unlisted := storeFolders(data)
	if err := errors.Join(unlisted.errs()...); err != nil {
		return nil, fmt.Errorf("the stores' folders in %s can't all be listed: %w", data, err)
	}
	out := make([]StoreFolderOnDisk, 0, len(found))
	for _, f := range found {
		out = append(out, StoreFolderOnDisk{Key: f.key, User: f.user, Folder: f.dir})
	}
	return out, nil
}

// StorePlaceOnDisk: whether something lies on the disk at the store key's
// folder in a store per space, or at key, the folder a user's stores lie in
// (~/alice: PrivateStoresFolder), its name and each on its way in any case
// (strings.EqualFold, as a store's Taken folds them), whether a store
// keeps it or not: there, and notFolder where all that lies there is no
// folder (a file, a link). An error where a folder on the way can't be
// listed or is none (a link, a file): never "nothing there".
func (st *Store) StorePlaceOnDisk(key string) (there, notFolder bool, err error) {
	dirs := []string{st.dataDir()}
	parts := strings.Split(place.StoreFolder(key), "/")
	for i, part := range parts {
		var below []string
		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return false, false, fmt.Errorf("what lies at %s can't be told: %w", key, err)
			}
			for _, e := range entries {
				switch {
				case !strings.EqualFold(e.Name(), part):
				case e.IsDir():
					below = append(below, filepath.Join(dir, e.Name()))
				case i < len(parts)-1:
					return false, false, fmt.Errorf("%s, on the way to %s, is no folder", filepath.Join(dir, e.Name()), key)
				default:
					there = true
				}
			}
		}
		dirs = below
	}
	return there || len(dirs) > 0, there && len(dirs) == 0, nil
}

// StorePlaceAt: what lies on the disk at exactly the store key's folder
// in a store per space, by its path there, "" where nothing does: for what is
// left at a place, where StorePlaceOnDisk's any case is for whether its
// name is free (a disk that ignores case finds the other case's here
// too). An error where a folder on the way can't be entered or is none
// (a link, a file): never "nothing there".
func (st *Store) StorePlaceAt(key string) (at string, err error) {
	at = st.dataDir()
	parts := strings.Split(place.StoreFolder(key), "/")
	for i, part := range parts {
		at = filepath.Join(at, part)
		fi, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return "", nil
		case err != nil:
			return "", fmt.Errorf("what lies at %s can't be told: %w", key, err)
		case i < len(parts)-1 && !fi.IsDir():
			return "", fmt.Errorf("%s, on the way to %s, is no folder", at, key)
		}
	}
	return at, nil
}

// storeFoldersIn: those of entries, a listing of the folder ("" the
// wiki's top, or the user's PrivateStoresFolder), whose names there are
// a store's key.
func storeFoldersIn(entries []os.DirEntry, folder, user string) []storeFolder {
	var out []storeFolder
	for _, e := range entries {
		key := path.Join(folder, e.Name())
		if place.IsStoreKey(key) {
			out = append(out, storeFolder{key: key, dir: e.IsDir(), user: user, name: e.Name()})
		} else if low := strings.ToLower(e.Name()); low != e.Name() && place.IsStoreKey(path.Join(folder, low)) {
			oplog.Logf("%s differs from a store's folder (%s) in case alone: no store's, left as it is", key, path.Join(folder, low))
		}
	}
	return out
}

// userNoFolder: the keys of f's user, whose folder (dir's parent) is no
// folder: their personal space's and their private spaces' that s lists
// (closed ones too),
// each unopenable with why; none, logged, for a user s doesn't list.
func userNoFolder(s *Settings, f storeFolder, dir string, unopenable map[storage.StoreKey]error) []storage.StoreKey {
	folder := filepath.Dir(dir)
	if s.Users[f.user] == nil {
		oplog.Logf("%s is no folder, and of no user listed in the settings: left as it is", folder)
		return nil
	}
	keys := []storage.StoreKey{storage.StoreKey(f.key)}
	for _, name := range s.Spaces().PrivateKeptNames(f.user) {
		if k, ok := place.PrivateSpaceFolder(f.user, name); ok {
			keys = append(keys, storage.StoreKey(k))
		}
	}
	for _, k := range keys {
		unopenable[k] = fmt.Errorf("the store %q can't be opened: %s, the folder of %s's stores, is no folder "+
			"(a link or a file). Put the folder back", k, folder, f.user)
		oplog.Logf("%v", unopenable[k])
	}
	return keys
}

// storeListed: the store of f is listed in s, the registry: main always,
// a made space where the spaces' files keep its file, a user's personal
// space where the user is one of s's, a private space where the user is
// and their file of it is kept. A file kept that can't be read lists its
// space still: who may read it is access's question (no one). An error
// where the book can't say (PrivateUnread: the user's files can't be
// listed, or their folder is none), naming that folder: never not listed.
func storeListed(s *Settings, f storeFolder) (bool, error) {
	book := s.Spaces()
	switch {
	case f.user == "":
		return f.key == place.MainSpaceName || book.Space(f.key) != nil, nil
	case s.Users[f.user] == nil:
		return false, nil
	case f.key == place.UserFolder(f.user), book.PrivateKept(f.user, f.name) != nil:
		return true, nil
	}
	if _, unread := book.PrivateUnread(f.user, path.Join(f.name, "x")); unread {
		return false, fmt.Errorf("the spaces' files of %s can't be listed, so which of their spaces are stores can't be told: "+
			"make %s/%s/~%s a folder Zonewiki can read (a link: put the folder itself there)",
			f.user, people.StateDirName, people.SpaceFilesDir, f.user)
	}
	return false, nil
}

// storeAwaited: the store key, on the list of the repositories Zonewiki
// made, has a folder by the settings s, so one not there is lost: listed
// (storeListed), and no made space whose file alone is left, deleted for
// good or moved to a private space. The one rule of a scan (goneOnDisk), of
// ReposAway and of ListedRepos; storeListed's error where s can't say.
func storeAwaited(s *Settings, key storage.StoreKey) (bool, error) {
	f := keyFolder(key)
	if f.user == "" {
		if sp := s.Spaces().Space(f.key); sp != nil && (sp.Erased || sp.EndedPrivate) {
			return false, nil
		}
	}
	return storeListed(s, f)
}

// registryError: why the registry in s can't judge the stores: no
// settings, the spaces' files not read with them, or their folder that
// can't be listed (people's Unreadable names it: every made space would
// be no one's, so its store none). A space file that can't be read is no
// such reason (storeListed lists its space).
func registryError(s *Settings) error {
	if s == nil || s.Spaces() == nil {
		return errors.New("the spaces' files are not read, so which stores the wiki has can't be told")
	}
	dir := people.StateDirName + "/" + people.SpaceFilesDir
	if slices.Contains(s.Spaces().Unreadable(), dir) {
		return fmt.Errorf("%s can't be listed, so which stores the wiki has can't be told: make it readable", dir)
	}
	return nil
}

// noRepositoryErr: why the store key, listed, can't be opened: its
// folder dir has no repository.
func noRepositoryErr(key storage.StoreKey, dir string) error {
	return fmt.Errorf("the store %q has no repository in its folder %s. "+
		"Restore it from a backup, or move the folder away", key, dir)
}

// madeByHandErr: why the store key, listed, can't be opened whose folder
// dir Zonewiki didn't make, nor ever a repository for the key, as the list
// says, which may be older than the space: so what to do then too.
func madeByHandErr(key storage.StoreKey, dir string) error {
	return fmt.Errorf("the store %q has no repository in its folder %s, and by %s/%s Zonewiki never made one there. Move the folder "+
		"away: the next change of the users or spaces, or a start, then makes the space's own if it is listed. If the space had pages, take the folder with its repository and "+
		"%s/%s back from a backup instead", key, dir, people.StateDirName, ReposListName, people.StateDirName, ReposListName)
}

// goneRepoErr: why the store key can't be opened whose folder dir is empty
// or not there, though Zonewiki made its repository: the way out for who
// removed it on purpose too, but main's, without which there is no wiki.
func goneRepoErr(key storage.StoreKey, dir string) error {
	onPurpose := ""
	if key != mainStore {
		onPurpose = ". If you removed it on purpose, stop Zonewiki and take the space's line out of that file: the next start then makes it an empty one if the space is still listed"
	}
	return fmt.Errorf("%s: Zonewiki made a repository for this space (%s/%s), and its folder %s is empty or gone: "+
		"mount it again, or restore it from a backup%s", key, people.StateDirName, ReposListName, dir, onPurpose)
}

// unopenableErr: why the store key can't be opened (scanStores: listed,
// its folder without a repository, or gone); nil for any other.
func (st *Store) unopenableErr(key storage.StoreKey) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	return st.repos.unopenable[key]
}
