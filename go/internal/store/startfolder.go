// The start's stores (design-6e section 2, S4's root and S5–S7): a .git
// at the root of a wiki kept in a repository per space refused
// (RootRepoError), the makings of stores and adopts a stop cut off finished or
// cleared (finishTemps), a new wiki's format file written and its main store made
// (mainstate.go says from what), and each root entry no store's said in the log (StartFolder).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// storeTempPrefix: the start of the name of the temp folder in .zone/tmp
// a store is made in (storeMadeIn), finished or
// cleared at a start (finishTemps).
const storeTempPrefix = "store-"

// adoptTempPrefix: the same of the temp folders zonewiki space adopt
// stages in, laid out as the maker's (storeTempRepo, storeTempLine).
// Only the holder of adopt's lock (AdoptLockPath) touches one: an adopt
// runs beside a server, so a start may find one in use.
const adoptTempPrefix = "adopt-"

// tempName: the names Zonewiki gave a temp folder: the prefix and the digits
// os.MkdirTemp adds; before them, in 0.9.0's, how the store
// came and its key's digest.
var tempName = regexp.MustCompile(`^(?:` + storeTempPrefix + `(?:(?:` + repoByStart + `|` + repoByWrite + `)-[0-9a-f]{32}-)?|` + adoptTempPrefix + `)[0-9]+$`)

// mainStore: the main space's store key in a store per space.
const mainStore = storage.StoreKey(place.MainSpaceName)

// RootRepoError: why a start won't take a wiki in ReposFormat, or a new
// one (no format file), which the start makes one, whose folder has a
// .git at its root: no repository holds another, and git would take the
// spaces' files for the root repository's (F13: each space's own check,
// outerRepo, doesn't see it once the space has its .git). Said once, for
// the root; for a new one in rootRepoNoWiki's words. An error too where the format file or the .git can't be
// looked at.
// Open to main, whose commands ask whether they may go on: no page.
//
//zone:door main
func (st *Store) RootRepoError() error {
	git, err := history.HasGitDir(st.Cfg.Data)
	if err != nil || !git {
		return err
	}
	n, err := st.ReadWikiFormat()
	switch {
	case err != nil || n != 0 && n != ReposFormat:
		return err // an older format: refused by the format's check
	case n == 0:
		return rootRepoNoWiki(st.Cfg.Data, nil)
	}
	return fmt.Errorf("%s has a git repository at its root; this Zonewiki keeps each space of the wiki in a "+
		"repository of its own in that folder (format %d), and no repository holds another: move the root's "+
		"repository away (it is no space's), then start again", st.Cfg.Data, ReposFormat)
}

// rootRepoNoWiki: why the folder dir, with a .git at its root and no
// format file, holding names, isn't taken as a wiki, in the one wording
// of every check (RootRepoError, filesWithoutFormatError): what works for
// it, zonewiki space adopt in a wiki elsewhere (the repository made a
// space, its history kept); an old wiki cloned without its .zone runs on
// with Zonewiki 0.8 (runsOn08); never --init, which refuses it.
func rootRepoNoWiki(dir string, names []string) error {
	holds := ""
	if len(names) > 0 {
		holds = fmt.Sprintf("; it holds files (%s)", namesShown(names))
	}
	return fmt.Errorf("%s has a git repository at its root and isn't a wiki yet (no %s)%s. A wiki keeps each space's "+
		"pages in a repository of its own (main/ the main space's) and commits into no other. To make this repository "+
		"a space of a wiki, its history kept: start Zonewiki on another folder, an empty one, and make its first user, then run "+
		"zonewiki space adopt THIS-FOLDER dev +NAME:owns for that one (ZONE_DATA); if it is a wiki of an "+
		"older Zonewiki, from before %s: %s (a clone has no %s/, where its users are: put that back from a backup first); "+
		"else set ZONE_DATA to an empty folder or to your wiki", dir, FormatFileName, holds, OldFormatFileName, runsOn08, people.StateDirName)
}

// StartFolder: the start's stores, after the folder's lock and its
// checks (the format's, StartFolderError): the stores a stop cut off on
// their making put in place or cleared (finishTemps); for a new
// wiki (no format file: the format's check let it through as new), or
// one not named yet, its format file written and main's repository made
// where they aren't yet (startNotNamed); a named one without main/
// refused (mainMissing); on a store that keeps a wiki whole (openStore:
// SQLite) startWhole's; a lost guard put back (keepFormatGuard); s put in effect and the stores read
// (StartStores), each root entry no store's said in the log (logNoOnes).
// Its error stops the start.
// Open to main for a start by who runs it on the host, to the helpers for
// a test's.
//
//zone:door main wikitest storetest
func (st *Store) StartFolder(s *Settings) error {
	if err := st.finishTemps(); err != nil {
		return err
	}
	said, err := readFormatIn(st.Cfg.Data)
	if err != nil {
		return err
	}
	switch {
	case openStore != nil:
		err = st.startWhole(said)
	case said.n == 0 || said.unnamed:
		err = st.startNotNamed(said, s)
	case said.n == ReposFormat:
		err = st.mainMissing()
	}
	if err != nil {
		return err
	}
	if said.n == ReposFormat {
		if err := st.keepFormatGuard(); err != nil {
			return err
		}
	}
	noOnes, err := st.StartStores(s)
	if err != nil {
		return err
	}
	return st.logNoOnes(noOnes)
}

// startWhole: StartFolder on a store that keeps a wiki whole (openStore:
// SQLite), whose format file says said: no repository; a new wiki's
// database made and then its format file (storeNewWiki), and one in
// ReposFormat, named or not, without its database refused (storeMissing).
func (st *Store) startWhole(said formatSaid) error {
	switch said.n {
	case 0:
		return st.storeNewWiki()
	case ReposFormat:
		return st.storeMissing()
	}
	return nil
}

// storeNewWiki: a new wiki on a store that keeps a wiki whole
// (openStore: SQLite): no repository to make; the format file written,
// saying the new paths, as TakeFolder took it already, and that the wiki
// is not named yet (WriteUnnamedIn), where the store
// holds nothing (storeNewWikiError): written before StartKind, it must
// not make a wiki that had users one in format 4 never named. The
// database made first (opened and closed), so that the format file is
// never there without it (storeMissing): a database without the file is
// known to hold nothing (storeNewWikiError), which a main/ on disk can't
// show, so there the file comes first (startNotNamed);
// a wiki.db or its -wal, -shm SQLite mustn't open refused first
// (storeNewFilesRefused), nothing written.
func (st *Store) storeNewWiki() error {
	if err := st.storeNewFilesRefused(); err != nil {
		return err
	}
	if err := st.storeNewWikiError(); err != nil {
		return err
	}
	s, err := openStore.Open(filepath.Join(st.Cfg.Data, DBName), readRules, st.Cfg.Sync)
	if err != nil {
		return fmt.Errorf("%s can't be made in %s (%v): mend that (the folder, its owner, the disk) and start again", DBName, st.Cfg.Data, err)
	}
	closeStore(s)
	return st.writeUnnamed()
}

// storeNewWikiError: why the store openStore names, in a folder without
// a format file, is no new wiki: it holds a folder (main's too) or a
// user's version (storeHeldBeyondMain), as a database copied without
// its .zone-format does; nil where it holds nothing. An error where it
// can't be read: never "nothing there".
func (st *Store) storeNewWikiError() error {
	at, err := st.storeHeldBeyondMain()
	if err == nil && at == "" {
		at, err = st.storeFirstFolder("")
	}
	switch {
	case err != nil:
		return fmt.Errorf("%s in %s can't be read (%v), to see whether it is a new wiki: make it readable", DBName, st.Cfg.Data, err)
	case at != "":
		return fmt.Errorf("%s holds %s (in %s) but has no %s, so it isn't a new wiki: put the format file back "+
			"(%d for a wiki on a space's paths) and its settings with it, or set ZONE_DATA to an empty folder",
			st.Cfg.Data, at, DBName, FormatFileName, ReposFormat)
	}
	return nil
}

// newWikiMain: a new wiki's main/ made the main space's repository in
// .zone/tmp, as any store is made (storeMadeIn), listed and
// renamed into place (putInPlace) under the settings lock shared.
func (st *Store) newWikiMain() error {
	tmp, m, err := st.storeMadeIn(mainStore, repoByStart)
	if err == nil {
		var unlock func()
		if unlock, err = st.ShareSettings(); err == nil {
			defer unlock()
			err = st.putInPlace(m, tmp)
		}
	}
	if err != nil {
		return fmt.Errorf("the main space's repository of the new wiki can't be made (%v): mend that and start again", err)
	}
	if st.Cfg.Caps.History {
		st.repoOf(mainStore).noteSetUp()
	}
	oplog.Logf("made the main space's store at %s for the new wiki", filepath.Join(st.Cfg.Data, string(mainStore)))
	return nil
}

// mainMissing: why a named wiki in ReposFormat isn't started without
// main/: it was named only once main/ was made (startNotNamed), so it
// was lost, and an empty one made would hide that.
// An error too where main/ can't be looked at.
func (st *Store) mainMissing() error {
	main := filepath.Join(st.Cfg.Data, string(mainStore))
	_, err := os.Lstat(main)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("main/ is missing in %s, a wiki in format %d, which always has the main space's repository there: "+
			"take main/ back from a backup or where it was moved, then start again", st.Cfg.Data, ReposFormat)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", main, err)
	}
	return nil
}

// storeMissing: mainMissing on a store that keeps a wiki whole
// (openStore: SQLite): a wiki in ReposFormat without its database
// refused, never started on an empty one made in its place; so is one
// whose wiki.db is no regular file with bytes in it (a symlink, which
// could reach outside the wiki's folder, a folder, an empty file, which
// SQLite would open as an empty database: a restore cut off), or whose
// wiki.db-wal or -shm is no regular file (storeSidecarsRefused).
func (st *Store) storeMissing() error {
	db := filepath.Join(st.Cfg.Data, DBName)
	fi, err := os.Lstat(db)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s is missing in %s, a wiki in format %d, which always has its database there: "+
			"take %s back from a backup or where it was moved, then start again", DBName, st.Cfg.Data, ReposFormat, DBName)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", db, err)
	case !fi.Mode().IsRegular() || fi.Size() == 0:
		return fmt.Errorf("%s is no database (a symlink, a folder or an empty file), in %s, a wiki in format %d, which always has its database there: "+
			"take %s back from a backup, then start again", db, st.Cfg.Data, ReposFormat, DBName)
	}
	return st.storeSidecarsRefused(true)
}

// storeNewFilesRefused: storeMissing for a new wiki's first start (no
// format file): no wiki.db, or a regular file (empty too: a start
// stopped before the format file leaves it so); never a symlink, which
// SQLite would open outside the wiki's folder, nor a folder; and no
// wiki.db-wal or -shm without it (storeSidecarsRefused).
func (st *Store) storeNewFilesRefused() error {
	db := filepath.Join(st.Cfg.Data, DBName)
	fi, err := os.Lstat(db)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return st.storeSidecarsRefused(false)
	case err != nil:
		return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", db, err)
	case !fi.Mode().IsRegular():
		return fmt.Errorf("%s is no database file (a symlink or a folder), in %s, a new wiki's folder: "+
			"move it away (or put the database itself there), then start again", db, st.Cfg.Data)
	}
	return st.storeSidecarsRefused(true)
}

// storeSidecarsRefused: an error where wiki.db's -wal or -shm is there
// and no regular file (a symlink SQLite would follow outside the wiki's
// folder), or is there at all where the database isn't (dbThere false:
// a stray SQLite would take up into a new database); an error too where
// one can't be looked at.
func (st *Store) storeSidecarsRefused(dbThere bool) error {
	for _, name := range DBFiles()[1:] {
		at := filepath.Join(st.Cfg.Data, name)
		fi, err := os.Lstat(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return fmt.Errorf("%s can't be looked at (%v): make it readable and start again", at, err)
		case !dbThere:
			return fmt.Errorf("%s is there without %s, in %s: move it away (or put the database it belongs to back), then start again", at, DBName, st.Cfg.Data)
		case !fi.Mode().IsRegular():
			return fmt.Errorf("%s is no regular file (a symlink or a folder), in %s: move it away, then start again", at, st.Cfg.Data)
		}
	}
	return nil
}

// storeTempsThere: whether tmp, the stores' temp folder (.zone/tmp), is
// there; an error where it isn't a folder (a symlink isn't followed:
// Zonewiki takes nothing outside the wiki's folder) or can't be looked at.
func storeTempsThere(tmp string) (bool, error) {
	fi, err := os.Lstat(tmp)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("%s can't be looked at (%v): make it readable and start again", tmp, err)
	case !fi.IsDir():
		return false, fmt.Errorf("%s isn't a folder (a symlink, or a file): Zonewiki keeps its temp folders there and takes "+
			"nothing outside the wiki's folder; make it a folder and start again", tmp)
	}
	return true, nil
}

// finishTemps: each making of a store a stop cut off (storeTempPrefix) finished
// or cleared (finishTempsOf), at the start, under the folder's lock,
// before anything judges a store as lost; then each adopt a stop cut off
// (FinishAdopts), where there is one and adopt's lock is free. Where
// another holds it, an adopt runs and looks after them; where it can't be
// had, whether one runs can't be told: left either way, said in the log.
func (st *Store) finishTemps() error {
	if err := st.finishTempsOf(storeTempPrefix); err != nil {
		return err
	}
	tmps, err := st.tempFolders(adoptTempPrefix)
	if err != nil || len(tmps) == 0 {
		return err
	}
	unlock, err := LockFileNow(AdoptLockPath(st.Cfg.Data))
	switch {
	case errors.Is(err, ErrLockTaken):
		oplog.Logf("left %s: a zonewiki space adopt is running and looks after it", strings.Join(tmps, ", "))
		return nil
	case err != nil:
		oplog.Logf("left %s, of zonewiki space adopt: whether one is running can't be told, as its lock can't be had (%v). "+
			"Mend that and start again", strings.Join(tmps, ", "), err)
		return nil
	}
	defer unlock()
	return st.FinishAdopts()
}

// FinishAdopts: each adopt a stop cut off (adoptTempPrefix) finished or
// cleared (finishTempsOf), never the maker's temp folder, which a
// running server may be using. The caller holds adopt's lock
// (AdoptLockPath), not the settings lock, and knows the folder for a wiki
// this Zonewiki serves (the start, or the command once it checked that).
//
//zone:door main
func (st *Store) FinishAdopts() error { return st.finishTempsOf(adoptTempPrefix) }

// finishTempsOf: each temp folder in .zone/tmp whose name begins with
// prefix (tempFolders) finished or cleared (finishTemp) under the settings
// lock shared; where there is none no lock is taken and no list read. The folders and
// the list are read once the lock is held: an adopt may have listed its
// key, and been killed, just before. An error where the folders can't be
// listed (tempFolders), or the list can't be read: which of them is on it
// can't be told.
func (st *Store) finishTempsOf(prefix string) error {
	if tmps, err := st.tempFolders(prefix); err != nil || len(tmps) == 0 {
		return err
	}
	unlock, err := st.ShareSettings()
	if err != nil {
		return err
	}
	defer unlock()
	tmps, err := st.tempFolders(prefix)
	if err != nil {
		return err
	}
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	for _, tmp := range tmps {
		if err := st.finishTemp(list, tmp); err != nil {
			return err
		}
	}
	return nil
}

// tempFolders: the folders in .zone/tmp of prefix that Zonewiki named
// (tempName). Any other name is not Zonewiki's to take away: someone may
// keep a folder there. An error where .zone/tmp isn't a folder (a symlink
// isn't followed) or can't be listed.
func (st *Store) tempFolders(prefix string) (tmps []string, err error) {
	root := st.StatePath("tmp")
	if there, err := storeTempsThere(root); !there {
		return nil, err
	}
	es, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("%s can't be listed, to finish what a stop cut off there: %v", root, err)
	}
	for _, e := range es {
		if e.IsDir() && strings.HasPrefix(e.Name(), prefix) && tempName.MatchString(e.Name()) {
			tmps = append(tmps, filepath.Join(root, e.Name()))
		}
	}
	return tmps, nil
}

// finishTemp: the making or adopt whose temp folder is tmp finished
// where its line is on list, the first commit included, and its repository
// not yet renamed out (finishListed), then tmp removed. One that can't be read,
// finished or removed is left and logged; only main/'s stops the start,
// which would else call main/ lost: one that says so and can't be finished,
// or one that can't be read and may be (mayBeMains). Where only the removal
// failed, main/'s goes on too, but where it is still whole (dropFinished).
func (st *Store) finishTemp(list map[string]RepoMade, tmp string) error {
	m, whole, err := readStoreTemp(tmp)
	if err != nil && m.Key == "" && st.mayBeMains(tmp) {
		return fmt.Errorf("%s can't be read (%v), and main/ isn't there: this may be the main space's folder, which a stop "+
			"cut off as it was made. Make it readable, or move it out of %s/tmp, and start again",
			tmp, err, people.StateDirName)
	}
	did, of := "", "a store"
	if m.Key != "" {
		of = fmt.Sprintf("the store %q", m.Key)
	}
	switch {
	case err != nil:
	case m.Key == "" || list[m.Key] != m:
		did = st.unlistedTemp(list, tmp, whole)
	case whole:
		did, err = st.finishListed(m, tmp)
	default:
		did = "its folder is in place already"
	}
	if err == nil {
		var left bool
		if left, err = dropFinished(m, tmp, of, did); left {
			return nil
		}
	}
	if err != nil && did != "" {
		err = fmt.Errorf("%w; before that: %s", err, did)
	}
	switch {
	case err == nil:
		oplog.Logf("took away %s, left by a stop as %s was made: %s", tmp, of, did)
		sayAdoptCutOff(list, m)
	case m.Key == string(mainStore):
		return fmt.Errorf("%s, of the main space's folder a stop cut off as it was made, can't be finished (%v): mend that and start again", tmp, err)
	default:
		oplog.Logf("left %s, of %s a stop cut off as it was made: %v. Mend that and start again", tmp, of, err)
	}
	return nil
}

// dropFinished: the temp folder tmp of m, no longer needed, removed
// (dropStoreTemp); where it can't be, left and logged (of whom it is and
// what was done with it, of and did). But an error for main/'s that still
// holds its line and its repository, or can't be read to tell: a later
// start could put that empty main/ in the place of one that is away, whose
// loss it has to say.
func dropFinished(m RepoMade, tmp, of, did string) (left bool, err error) {
	if err = dropStoreTemp(tmp); err == nil {
		return false, nil
	}
	if m.Key == string(mainStore) {
		if now, whole, unread := readStoreTemp(tmp); unread != nil || whole && now.Key == m.Key {
			return false, fmt.Errorf("it can't be removed: %w. Nothing in it is needed, but a later start could take it for main/: remove it", err)
		}
	}
	oplog.Logf("left %s, of %s a stop cut off as it was made (%s): it can't be removed (%v). Nothing in it is needed: "+
		"remove it, or mend that and start again", tmp, of, did, err)
	return true, nil
}

// sayAdoptCutOff: logged of a temp folder finished or cleared, where its
// line m was on list by an adopt: only the same command, run again, writes
// the space's file, without which nobody reads the space.
func sayAdoptCutOff(list map[string]RepoMade, m RepoMade) {
	if m.How == RepoByAdopt && list[m.Key] == m {
		oplog.Logf("an adopt of %s was cut off: run the same command again, which finishes it or says that the space is there", m.Key)
	}
}

// mayBeMains: whether the temp folder tmp, which can't be read, may be
// main/'s: main/ isn't there (on the git store, which has one), and tmp is
// no adopt's, which is never main/'s.
func (st *Store) mayBeMains(tmp string) bool {
	if openStore != nil || strings.HasPrefix(filepath.Base(tmp), adoptTempPrefix) {
		return false
	}
	_, err := os.Lstat(keyDir(st.Cfg.Data, mainStore))
	return errors.Is(err, fs.ErrNotExist)
}

// readStoreTemp: the line the temp folder tmp holds (markStoreTemp), the
// zero one where it holds none, or anything but one line of the list (an
// older Zonewiki's): it was never listed; and whether the repository is
// there, not yet renamed out (whole).
func readStoreTemp(tmp string) (m RepoMade, whole bool, err error) {
	b, err := os.ReadFile(filepath.Join(tmp, storeTempLine))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return m, false, err
	}
	key, _, _ := strings.Cut(string(b), "\t")
	list, _ := parseReposList(b)
	if m = list[key]; m.line() != string(b) {
		m = RepoMade{}
	}
	if _, err = os.Lstat(filepath.Join(tmp, storeTempRepo)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return m, false, err
	}
	return m, err == nil, nil
}

// unlistedTemp: for the log, what the temp folder tmp, its line not on the
// list, was. Zonewiki 0.9.0 renamed a store's folder into place before it
// listed it, and wrote the bare key beside it: where the repository is out
// (not whole) and one lies at that key's place, off the list, the admin is
// told what to do with it, as the scan calls it a foreign one; one on the
// list may hold pages, and nothing is said of it.
func (st *Store) unlistedTemp(list map[string]RepoMade, tmp string, whole bool) string {
	b, _ := os.ReadFile(filepath.Join(tmp, storeTempLine))
	if key := string(b); !whole && repoKeyOK(key) && list[key] == (RepoMade{}) {
		dir := keyDir(st.Cfg.Data, storage.StoreKey(key))
		if there, err := history.HasGitDir(dir); there && err == nil {
			return fmt.Sprintf("an older Zonewiki put %s in place, but was stopped before it put %q on %s/%s. "+
				"If nothing was added to that folder it holds no pages: move it away, and Zonewiki makes it anew",
				dir, key, people.StateDirName, ReposListName)
		}
	}
	return fmt.Sprintf("it holds no line of %s/%s, so nothing was put in place", people.StateDirName, ReposListName)
}

// finishListed: the store m, on the list and its repository still in the
// temp folder tmp, put in place (moveListed) where nothing is there; what
// it did, for the log. An entry that came to the place since is never
// served by m's line, which goes, unless it is m's own repository
// (notOwn: a copy of the wiki taken between the two). Made without git,
// m has no first commit to tell it from an older space of the key whose
// disk is away: neither put in place nor taken off the list, but main/
// put in place, without which the wiki doesn't start. An error where tmp
// is needed still: a link or a file on the way to the place (storeWay,
// asked before git looks there), or a line that can't be taken off.
func (st *Store) finishListed(m RepoMade, tmp string) (did string, err error) {
	if err := st.storeWay(storage.StoreKey(m.Key)); err != nil {
		return "", err
	}
	dir, list := keyDir(st.Cfg.Data, storage.StoreKey(m.Key)), people.StateDirName+"/"+ReposListName
	_, err = os.Lstat(dir)
	switch gone := errors.Is(err, fs.ErrNotExist); {
	case err != nil && !gone:
		return "", err
	case m.Sha == "" && !gone:
		return fmt.Sprintf("made without git; %s is there, and its line stays on %s", dir, list), nil
	case m.Sha == "" && m.Key != string(mainStore):
		return fmt.Sprintf("made without git, so its line stays on %s and the space closed. If it never had pages, "+
			"take that line out: its next write makes it", list), nil
	case gone:
		return st.finishMove(m, tmp, dir)
	}
	why := st.repoOf(storage.StoreKey(m.Key)).notOwn(m.Sha)
	if why == "" {
		return "its own repository is in place already", nil
	}
	return fmt.Sprintf("%s is there already and %s, so it couldn't be judged the space's own. Its line goes off %s; if the "+
			"folder is the wiki's own space, put the line back, a tab between its parts: %s %s %s", dir, why, list, m.Key, m.How, m.Sha),
		unlistRepo(st.Cfg.Data, m)
}

// finishMove: finishListed's moveListed of m to its place dir, free now.
func (st *Store) finishMove(m RepoMade, tmp, dir string) (did string, err error) {
	placed, settled, err := st.moveListed(m, tmp)
	switch {
	case !settled:
		return "", err
	case err == nil:
		return "put in place at " + dir, nil
	case placed:
		return fmt.Sprintf("put in place at %s, but the sync to disk failed (%v): check the disk", dir, err), nil
	}
	again := "Zonewiki makes it anew"
	if m.How == RepoByAdopt {
		again = "run zonewiki space adopt again"
	}
	return fmt.Sprintf("it couldn't be put in place (%v), so its line is off the list: %s", err, again), nil
}

// logNoOnes: each entry at the root of a wiki kept in a repository per
// space that is no store's place (a file, a folder of no space listed),
// said once in the log: no one's, served by no door, left as it is. The
// scan said those of noOnes already (repositories no one's); .zone (the
// format file in it), the guard (writeFormatGuard), the empty _assets/ an
// older Zonewiki makes before the guard has it refuse, the users' folder
// and the stores', and the database's own files where the store keeps the
// wiki whole (openStore: DBFiles), are no such entry.
// An error where the root can't be listed.
func (st *Store) logNoOnes(noOnes []string) error {
	keys, err := st.storeKeys()
	if err != nil {
		return err
	}
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		return fmt.Errorf("%s can't be listed, to see what in it is no store's: %v", st.Cfg.Data, err)
	}
	users := place.UsersFolder()
	for _, e := range es {
		name := e.Name()
		if name == people.StateDirName || name == OldFormatFileName || name == users ||
			name == "_assets" && emptyFolder(filepath.Join(st.Cfg.Data, name)) ||
			slices.Contains(keys, storage.StoreKey(name)) || slices.Contains(noOnes, name) ||
			openStore != nil && slices.Contains(DBFiles(), name) {
			continue
		}
		oplog.Logf("%s is no store's place (a file, or a folder of no space listed in the settings): no one's, "+
			"served by no door, left as it is", filepath.Join(st.Cfg.Data, name))
	}
	return nil
}

// emptyFolder: path is a folder with nothing in it; false where that
// can't be told.
func emptyFolder(path string) bool {
	es, err := os.ReadDir(path)
	return err == nil && len(es) == 0
}
