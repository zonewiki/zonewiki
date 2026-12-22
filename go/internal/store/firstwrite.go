// A store's repository made on its first write (design-6e section 4):
// a landing whose rels lie in a store the table lacks makes it where the
// registry lists it (storesMadeFor), in a temp folder under .zone/tmp
// through MakeSpaceRepo, renamed into place, its parent synced, then the
// key into the table (makeStore); a folder already at the place is judged
// as the scan judges it (storeOnDisk), never renamed over. A key the
// registry doesn't list keeps the refusal (storage.ErrBadName).

package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// stepMakeStore: a store's repository made in .zone/tmp on its first
// write, not yet renamed into place (makeStore): a test's stop there
// (Steps) leaves no folder at the place.
const stepMakeStore Step = "make-store"

// stepSyncStore: a store's repository made on its first write renamed
// into place, its folders not yet synced and its key not in the table
// (placeStore): a test's stop or the fault point there leaves the folder
// at the place, which the next write takes as the scan would.
const stepSyncStore Step = "sync-store"

// firstWriteStores: the stores l's rels (its Writes', Expects', Paths'
// and Also's) lie in that the table lacks made (storesMadeFor), before
// its co-writers are read and it is routed (landWrites; one: only where
// they lie in one store) or cut by its stores (LandSequence); a landing
// whose files on disk (Paths) lie in a listed store not made yet refused
// first (pathsUnmade), nothing made; nothing more for a landing
// LandWrites answers for itself (files on disk alone, a path outside the
// wiki).
func (st *Store) firstWriteStores(l Landing, one bool) error {
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return nil
	}
	if err := st.pathsUnmade(l.Message, also[:len(l.Paths)]); err != nil || !l.places() {
		return err
	}
	return st.storesMadeFor(l, storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also}, one)
}

// pathsUnmade: why a landing with message is refused whose files on disk
// (their rels) lie in a store the table lacks that the registry lists:
// they were written in its folder before the landing was handed over,
// where the repository made on a first write can't go (makeStore never
// renames over a folder), so the space's first write is a page's; nil
// where they lie in no such store (one not listed keeps its refusal). An
// error where the registry can't judge.
func (st *Store) pathsUnmade(message string, rels []string) error {
	missing := st.storesMissing(storage.Landing{Also: rels}, false)
	if len(missing) == 0 {
		return nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	for _, key := range missing {
		if listed, err := storeListed(s, storeFolderOf(key, true)); err != nil || listed {
			return cmp.Or(err, fmt.Errorf("commit %q: the repository of %s isn't made yet, so files written in its folder "+
				"don't land there: write a page there first; nothing landed", message, key))
		}
	}
	return nil
}

// storesMadeFor: the stores the rels of sl (l as the store is handed it)
// lie in that the table lacks (storesMissing), each made (makeStore)
// where every one of them is listed in the registry (storeListed); else
// none, and the landing is refused as before. An error where the
// registry can't judge (registryError, storeListed) or a store can't be
// made: never read as not listed. None is made at a key an open space's
// deletion names (spaceNamed), nor for a landing across stores one of which
// keeps no history (acrossKeepsHistory).
func (st *Store) storesMadeFor(l Landing, sl storage.Landing, one bool) error {
	missing := st.storesMissing(sl, one)
	if len(missing) == 0 {
		return nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	for _, key := range missing {
		listed, err := storeListed(s, storeFolderOf(key, true))
		if err != nil || !listed {
			return err
		}
	}
	if err := st.spaceNamed(missing); err != nil {
		return err
	}
	if err := st.acrossKeepsHistory(sl); err != nil {
		return err
	}
	for _, key := range missing {
		if err := st.makeStore(key, repoByWrite, l); err != nil {
			return err
		}
	}
	return nil
}

// acrossKeepsHistory: the refusal of a landing whose rels (sl) lie in
// more than one store where one of them keeps no history
// (SequenceHistoryRefused), asked before a store is made for it, as
// beginSequence would refuse it after; nil for one in a single store.
func (st *Store) acrossKeepsHistory(sl storage.Landing) error {
	var keys []storage.StoreKey
	for _, rel := range landingRels(sl) {
		if key, _, ok := st.StoreOf(rel); ok && !slices.Contains(keys, key) {
			keys = append(keys, key)
		}
	}
	if len(keys) < 2 {
		return nil
	}
	for _, key := range keys {
		if err := st.SequenceHistoryRefused(key); err != nil {
			return err
		}
	}
	return nil
}

// madeOnFirstWrite: the store key, which the table lacks, is one a
// landing's first write in it makes (storesMadeFor): the table the
// wiki's folders give, and the registry lists it. An error where the
// registry can't judge.
func (st *Store) madeOnFirstWrite(key storage.StoreKey) (bool, error) {
	st.repos.Lock()
	table := st.repos.refused == nil && st.repos.found && st.repos.layout == place.SpaceStores
	st.repos.Unlock()
	if !table {
		return false, nil
	}
	s := st.Settings()
	if err := registryError(s); err != nil {
		return false, err
	}
	return storeListed(s, storeFolderOf(key, true))
}

// unmadePath: the folder of the store key, which the table lacks, where
// its first write makes it (madeOnFirstWrite) and nothing is at its place
// yet: the wiki's folder resolved, then each part of the store's folder
// below it judged by an lstat (unmadeWay). The pages' router's PagePath
// gives a page's file there (router.Unmade), so the name of the first
// page of a space or a home passes the gate before anything is made; it
// makes nothing, and takes repos's lock only inside madeOnFirstWrite.
// storage.ErrNotExist where the registry doesn't list it or the table
// isn't the folders'; an error, never the folder, where the registry
// can't judge or something is on the way or at the place (unmadeSaid
// logs it).
func (st *Store) unmadePath(key storage.StoreKey) (string, error) {
	listed, err := st.madeOnFirstWrite(key)
	switch {
	case err != nil:
		scope := storeFolderOf(key, true).user
		if registryError(st.Settings()) != nil {
			scope = ""
		}
		st.unmadeSaid(key, err, &scope)
		return "", err
	case !listed:
		st.unmadeSaid(key, nil, nil)
		return "", fmt.Errorf("the store %q isn't listed: %w", key, storage.ErrNotExist)
	}
	root, err := st.unmadeWay(key)
	st.unmadeSaid(key, err, nil)
	return root, err
}

// unmadeWay: the folder of the store key below the wiki's folder (its
// links resolved, as a made git store's root is: gitstore.Open), each
// part of the way judged by an lstat (walkWay): the folder where a part
// isn't there; an error where a part is a link or a file (a file's wraps
// syscall.ENOTDIR, a link's doesn't, as storeWay's), the last part is
// there already (a folder Zonewiki didn't make, or a make a stop cut off,
// which the start's scan finishes), or a part can't be looked at.
func (st *Store) unmadeWay(key storage.StoreKey) (string, error) {
	data, err := filepath.Abs(st.dataDir())
	if err == nil {
		data, err = filepath.EvalSymlinks(data)
	}
	if err != nil {
		// %v, not %w: a folder gone is no "nothing there" (unmadeRead).
		return "", fmt.Errorf("the wiki's folder can't be looked at, so the store %q can't be made: %v", key, err)
	}
	folder := filepath.Join(data, filepath.FromSlash(place.StoreFolder(string(key))))
	there, blocked, link, err := walkWay(data, key)
	switch {
	case err != nil:
		return "", fmt.Errorf("the store %q isn't made, and its way can't be looked at: %w", key, err)
	case link:
		return "", fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a link: move it away", key, blocked)
	case blocked != "":
		return "", fmt.Errorf("the store %q isn't made, and %s on its way is no folder but a file: move it away: %w",
			key, blocked, syscall.ENOTDIR)
	case there:
		return "", fmt.Errorf("the store %q isn't made, but %s is there: move it away, or start Zonewiki "+
			"again where a first write was cut off", key, folder)
	}
	return folder, nil
}

// storeWay: nil where the way to the store key's folder below the wiki's
// folder (Cfg.Data, a link itself or not) has no link or file on it, its
// parts there or not (one not there is unmadeWay's question, or the
// store's open's); an error where one has (no store is read through a
// link: the way a git store judges below its root, judged above it), or
// a part can't be looked at; never storage.ErrNotExist. A file's wraps
// syscall.ENOTDIR, as a file on a page's way below the root does (no page
// can be there: storage.NoPageFile); a link's doesn't: what it leads to
// may hold the pages. nil for "", a
// wiki kept whole (Data itself is resolved: config). It follows nothing.
func (st *Store) storeWay(key storage.StoreKey) error {
	if key == "" {
		return nil
	}
	_, blocked, link, err := walkWay(st.dataDir(), key)
	switch {
	case err != nil:
		// %v, not %w: a part that can't be looked at is no "nothing there".
		return fmt.Errorf("the way to the store %q can't be looked at: %v", key, err)
	case link:
		return fmt.Errorf("%s is a link, no folder: Zonewiki reads no store through a link", blocked)
	case blocked != "":
		return fmt.Errorf("%s is a file, no folder: %w", blocked, syscall.ENOTDIR)
	}
	return nil
}

// walkWay: each part of the store key's folder below data judged by an
// lstat, from the top (~, ~/alice, ~/alice/home): there, whether every
// part is; blocked, the first that is a link (link) or a file; err, an lstat's
// error other than not there. A part not there ends the walk (nothing
// below it can be). It follows no link but data itself.
func walkWay(data string, key storage.StoreKey) (there bool, blocked string, link bool, err error) {
	p := data
	for _, part := range strings.Split(place.StoreFolder(string(key)), "/") {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false, "", false, nil
		case err != nil:
			return false, "", false, err
		case fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir():
			return false, p, fi.Mode()&fs.ModeSymlink != 0, nil
		}
	}
	return true, "", false, nil
}

// unmadeSaid: err, why unmadePath refused the store key, logged where it
// differs from the last one logged in its slot (once per cause, not per
// request). A registry's error comes before the listing, so for any key
// a request names: its slot is its scope, not the key, "" where the
// spaces' files can't judge any store, the user where only theirs can't
// be listed (registryError, storeListed), so the slots stay as few as
// the users. A way's or a place's error, which only listed keys reach,
// is kept by key (registry nil). A nil forgets the key's slot and the
// scopes the registry has just answered for, "" and the key's user, so
// the same cause after a fix is logged anew.
func (st *Store) unmadeSaid(key storage.StoreKey, err error, registry *string) {
	said := &st.unmadeLog
	said.Lock()
	defer said.Unlock()
	if err == nil {
		delete(said.last, key)
		delete(said.registry, "")
		delete(said.registry, storage.StoreKey(storeFolderOf(key, true).user))
		return
	}
	slots, slot := &said.last, key
	if registry != nil {
		slots, slot = &said.registry, storage.StoreKey(*registry)
	}
	if (*slots)[slot] == err.Error() {
		return
	}
	if *slots == nil {
		*slots = map[storage.StoreKey]string{}
	}
	(*slots)[slot] = err.Error()
	oplog.Logf("a page's name in the store %q not made yet is refused: %v", key, err)
}

// storesMissing: the stores the rels of sl lie in that the table lacks,
// under a table the wiki's folders give (TakeFolder: SpaceStores, found);
// none where a rel lies in no store's folder, or, one, where the rels lie
// in more than one store.
func (st *Store) storesMissing(sl storage.Landing, one bool) []storage.StoreKey {
	st.repos.Lock()
	table := st.repos.refused == nil && st.repos.found && st.repos.layout == place.SpaceStores
	have := slices.Clone(st.repos.keys)
	st.repos.Unlock()
	if !table {
		return nil
	}
	var all, missing []storage.StoreKey
	for _, rel := range landingRels(sl) {
		key, _, ok := st.StoreOf(rel)
		switch {
		case !ok:
			return nil
		case !slices.Contains(all, key):
			all = append(all, key)
			if !slices.Contains(have, key) {
				missing = append(missing, key)
			}
		}
	}
	if one && len(all) > 1 {
		return nil
	}
	return missing
}

// landingRels: the rels of sl that say its store, as router.For reads
// them: each write's and where it moves from, each Expect's, Also.
func landingRels(sl storage.Landing) []string {
	var rels []string
	for _, w := range sl.Writes {
		rels = append(rels, w.Rel)
		if w.From != "" {
			rels = append(rels, w.From)
		}
	}
	for _, e := range sl.Expect {
		rels = append(rels, e.Rel)
	}
	return append(rels, sl.Also...)
}

// storeFolderOf: the storeFolder of the store key under SpaceStores, as
// storeFolders lists it (in a user's folder, PrivateStoresFolder, the
// user's name and the entry's), a folder or not (dir).
func storeFolderOf(key storage.StoreKey, dir bool) storeFolder {
	f := storeFolder{key: string(key), dir: dir}
	parent := path.Dir(f.key)
	if folder, ok := place.SpaceStores.PrivateStoresFolder(path.Base(parent)); ok && folder == parent {
		f.user, f.name = path.Base(parent), path.Base(f.key)
	}
	return f
}

// makeStore: the store key, listed, made and into the table, under its
// repository's making lock (one make of a key at a time; another's done
// meanwhile is kept): a folder at its place judged as the scan judges it
// (storeThere), never renamed over; one on the list of those Zonewiki made
// whose folder isn't there never made anew, but a key that can't be opened
// (goneRepoErr), as a scan finds it; else its repository made in a temp
// folder (storeMadeIn), then under the settings lock shared asked again
// and put in place and on the list of those Zonewiki made, how it came by
// how (placeListed), and the key into the table (keyMade). In place
// before it is listed, so a scan in between sees a repository off the
// list (no key); a stop in between, or a listing that fails, leaves its
// temp folder, which the next start finishes (listPlacedStores).
func (st *Store) makeStore(key storage.StoreKey, how string, l Landing) error {
	r := st.repoOf(key)
	r.making.Lock()
	defer r.making.Unlock()
	if keys, err := st.storeKeys(); err != nil || slices.Contains(keys, key) {
		return err
	}
	dir := r.dir()
	if info, err := os.Lstat(dir); err == nil {
		if _, err := st.listPlacedStores(key); err != nil {
			return err
		}
		return st.storeThere(key, dir, info.IsDir())
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if _, listed, err := st.RepoFirstCommit(key); err != nil {
		return err
	} else if listed { // made before, its folder gone since the last scan
		return st.keyMade(key, goneRepoErr(key, dir))
	}
	tmp, made, sha, err := st.storeMadeIn(key, how, l)
	unlisted := false
	if err == nil {
		unlisted, err = st.placeListed(RepoMade{Key: string(key), How: how, Sha: sha}, made, dir, l)
	}
	if err == nil {
		err = st.keyMade(key, nil)
	}
	if !unlisted { // in place and off the list: its temp folder is what lists it later
		os.RemoveAll(tmp) //nolint:errcheck // a temp folder left is the start's to clear (.zone/tmp)
	}
	if err != nil {
		return err
	}
	if st.Cfg.Caps.History {
		r.noteSetUp()
	}
	oplog.Logf("made the store %q at %s on its first write", key, dir)
	return nil
}

// storeMadeIn: the store key's repository made in made, a new folder
// (its mode as any store folder's) in a new temp folder tmp in .zone/tmp
// (refused where that is no folder, a symlink too: storeTempsThere),
// named by how it comes and its key (storeTempName) (MakeSpaceRepo: by
// Zonewiki now; the folder alone without git), the key then written
// beside it (markStoreTemp), then the test's stop asked (stepMakeStore);
// tmp, to be removed once made is put in place and listed or err isn't
// nil ("" where none was made); its first commit (sha, "" without git).
func (st *Store) storeMadeIn(key storage.StoreKey, how string, l Landing) (tmp, made, sha string, err error) {
	root := st.StatePath("tmp")
	if _, err := storeTempsThere(root); err != nil {
		return "", "", "", err
	}
	if err := os.MkdirAll(root, 0o777); err != nil {
		return "", "", "", err
	}
	if tmp, err = os.MkdirTemp(root, storeTempName(how, key)+"*"); err != nil {
		return "", "", "", err
	}
	made = filepath.Join(tmp, "store")
	run := SpaceRepoRun{}
	if st.Cfg.Caps.History {
		run.Git = func(env []string, args ...string) GitResult {
			return gitrepo.Repo{Dir: made, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
		}
	}
	if sha, err = MakeSpaceRepo(made, string(key), time.Now().Unix(), run); err != nil {
		return tmp, made, sha, err
	}
	if err = markStoreTemp(tmp, key); err != nil {
		return tmp, made, sha, err
	}
	return tmp, made, sha, st.landStep(stepMakeStore, l)
}

// listMade: m on the list of the repositories Zonewiki made (ListRepos),
// under the settings lock shared (ShareSettings: a settings command or a
// format holds it exclusively meanwhile, and an adopt) and the list's own.
func (st *Store) listMade(m RepoMade) error {
	unlock, err := st.ShareSettings()
	if err != nil {
		return err
	}
	defer unlock()
	return ListRepos(st.Cfg.Data, false, m)
}

// placeListed: the store m.Key's made repository put in place (placeStore)
// and put on the list of the repositories Zonewiki made (ListRepos),
// under the settings lock shared (ShareSettings: a settings command, a
// format or an adopt holds it exclusively meanwhile) and the list's own,
// once asked under it whether the key is listed still (storeUnlisted),
// no adopt's switch holds it (AdoptSwitchKey: its folder may lie in the
// archive, its repository not yet in place) and its place is free
// (placeStore), as every maker of a space asks (design-8 S6, F2);
// unlisted where it was put in place but the list failed.
func (st *Store) placeListed(m RepoMade, made, dir string, l Landing) (unlisted bool, err error) {
	unlock, err := st.ShareSettings()
	if err != nil {
		return false, err
	}
	defer unlock()
	if err := st.storeUnlisted(storage.StoreKey(m.Key)); err != nil {
		return false, err
	}
	switch cut, err := st.AdoptSwitchKey(); {
	case err != nil:
		return false, err
	case cut == m.Key:
		return false, fmt.Errorf("the store %q can't be made: an adopt of it was cut off in its switch (zonewiki space adopt %s finishes it)", m.Key, m.Key)
	}
	placed, err := st.placeStore(storage.StoreKey(m.Key), made, dir, l)
	if !placed {
		return false, err
	}
	if lerr := ListRepos(st.Cfg.Data, false, m); lerr != nil {
		return true, errors.Join(err, lerr)
	}
	return false, err
}

// storeTempName: the start of the name of the temp folder in .zone/tmp
// the store key's repository is made in, how it comes by how: the
// prefix, how, the key's digest (storeKeyDigest; storeTempOf reads them
// back), of one length whatever the key's (a name has 255 bytes at most).
func storeTempName(how string, key storage.StoreKey) string {
	return storeTempPrefix + how + "-" + storeKeyDigest(key) + "-"
}

// storeKeyDigest: the store key's digest in a temp folder's name
// (storeTempName): the first 16 bytes of its SHA-256, in hex.
func storeKeyDigest(key storage.StoreKey) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:16])
}

// storeTempOf: how and the key's digest a temp folder's name
// (storeTempName) holds; not ok where it holds none (an older name).
func storeTempOf(name string) (how, digest string, ok bool) {
	rest, found := strings.CutPrefix(name, storeTempPrefix)
	if !found {
		return "", "", false
	}
	f := strings.SplitN(rest, "-", 3)
	if len(f) != 3 || !repoHowOK(f[0]) || len(f[1]) != 2*16 {
		return "", "", false
	}
	return f[0], f[1], true
}

// storeTempKeyFile: the file in a first write's temp folder holding its
// store key, written once its repository is made there (markStoreTemp).
const storeTempKeyFile = "key"

// markStoreTemp: the store key written into its temp folder tmp
// (storeTempKeyFile), durable, so that once the repository beside it is
// renamed out, the folder says which key to list (placedStoreOf).
func markStoreTemp(tmp string, key storage.StoreKey) error {
	return atomicfile.WriteDurable(filepath.Join(tmp, storeTempKeyFile), string(key), 0o600)
}

// placedStoreOf: the key whose repository the temp folder tmp (its
// name's digest digest) saw made and renamed out (placed): its one entry
// the key file, holding a key of that digest, and a .git at the key's
// folder. Not placed where it holds anything else or nothing (the
// repository not made, or not renamed out) or the folder no .git; an
// error where tmp, the file or the .git can't be read, or the file names
// a key not of the name (nothing listed by it).
func (st *Store) placedStoreOf(tmp, digest string) (key storage.StoreKey, placed bool, err error) {
	es, err := os.ReadDir(tmp)
	if err != nil || len(es) != 1 || es[0].Name() != storeTempKeyFile || !es[0].Type().IsRegular() {
		return "", false, err
	}
	b, err := os.ReadFile(filepath.Join(tmp, storeTempKeyFile))
	if err != nil {
		return "", false, err
	}
	if key = storage.StoreKey(b); !repoKeyOK(string(key)) || storeKeyDigest(key) != digest {
		return "", false, fmt.Errorf("%s names %q, no store of its name's", tmp, b)
	}
	placed, err = history.HasGitDir(filepath.Join(st.Cfg.Data, filepath.FromSlash(place.StoreFolder(string(key)))))
	return key, placed, err
}

// firstCommitOf: the first commit of the store key's repository, as its
// line on the list names it (RepoMade): "" where its history has several
// beginnings (one joined by hand), so none can be told to be Zonewiki's;
// an error where git can't say, or isn't installed.
func (st *Store) firstCommitOf(key storage.StoreKey) (string, error) {
	if !st.Cfg.Caps.History {
		return "", fmt.Errorf("the first commit of the store %q can't be read: git isn't installed", key)
	}
	res := st.repoOf(key).RunGit("rev-list", "--max-parents=0", "HEAD")
	if res.Code != 0 {
		return "", fmt.Errorf("the first commit of the store %q can't be read: %s", key, strings.TrimSpace(res.Stderr))
	}
	if roots := strings.Fields(res.Stdout); len(roots) == 1 {
		return roots[0], nil
	}
	return "", nil
}

// cutOffUnread: why the store key, whose folder holds a repository off
// the list, isn't on it, where a temp folder of its cut-off first write
// is kept because git can't read its first commit (listPlacedStores): it
// is Zonewiki's own, so nothing is to be adopted or moved. Nil where no
// such folder is, or git can read it.
func (st *Store) cutOffUnread(key string) error {
	root := st.StatePath("tmp")
	if there, _ := storeTempsThere(root); !there {
		return nil // what is wrong there the start says (listPlacedStores)
	}
	es, _ := os.ReadDir(root)
	for _, e := range es {
		_, digest, ok := storeTempOf(e.Name())
		if !ok || digest != storeKeyDigest(storage.StoreKey(key)) {
			continue
		}
		k, placed, err := st.placedStoreOf(filepath.Join(root, e.Name()), digest)
		if err != nil || !placed {
			continue
		}
		if _, err := st.firstCommitOf(k); err != nil {
			return fmt.Errorf("%s holds the repository Zonewiki made for the store %q; a stop came before it was put on "+
				"%s/%s, and it isn't opened until it is there: %w. Leave the folder where it is, mend git and start again",
				st.repoOf(k).dir(), key, people.StateDirName, ReposListName, err)
		}
	}
	return nil
}

// foreignRepo: foreignRepoErr of the store key's folder dir, or why its
// own repository isn't on the list yet (cutOffUnread).
func (st *Store) foreignRepo(key, dir string) error {
	return cmp.Or(st.cutOffUnread(key), foreignRepoErr(key, dir))
}

// foreignMain: initForeignMain, or why main/'s own repository isn't on
// the list yet (cutOffUnread).
func (st *Store) foreignMain() error {
	main := string(mainStore)
	return cmp.Or(st.cutOffUnread(main), initForeignMain(filepath.Join(st.Cfg.Data, main)))
}

// listPlacedStores: each store a stop or a failed listing cut off on its
// first write between its rename into place and its listing (makeStore)
// put on the list now, only key's where key isn't "" (the start: all):
// its temp folder in .zone/tmp placed (placedStoreOf), its .git one the
// list doesn't hold, by its first commit (firstCommitOf; a key on the
// list isn't asked for it). The temp folder removed once
// listed, so a folder put there later is never taken for it. An error
// where .zone/tmp is no folder (storeTempsThere) or it or the list
// can't be read, or the list not written;
// a temp folder that can't be judged (it, its key file, the key's .git
// or its first commit can't be read) is an error where key isn't "", else left, logged
// and among kept (the start's dropStoreTemps leaves it too).
func (st *Store) listPlacedStores(key storage.StoreKey) (kept map[string]bool, err error) {
	root := st.StatePath("tmp")
	if there, err := storeTempsThere(root); !there {
		return nil, err
	}
	es, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("%s can't be listed, to finish what a stop cut off there: %v", root, err)
	}
	var list map[string]RepoMade // read once a placed temp is found
	kept = map[string]bool{}
	for _, e := range es {
		how, digest, ok := storeTempOf(e.Name())
		if !ok || key != "" && digest != storeKeyDigest(key) {
			continue
		}
		tmp := filepath.Join(root, e.Name())
		why, err := st.listPlacedTemp(&list, tmp, how, digest)
		switch {
		case err != nil:
			return nil, err
		case why != nil && key != "":
			return nil, why
		case why != nil:
			kept[e.Name()] = true
			oplog.Logf("left %s, of a store a stop may have cut off on its first write: %v", tmp, why)
		}
	}
	return kept, nil
}

// listPlacedTemp: listPlacedStores for the temp folder tmp, whose name
// holds how and digest: where placed, its key put on the list if it isn't
// there, then tmp removed; why it can't be judged (tmp then left as it
// is), or the error that ends the listing. list as onListOnce's.
func (st *Store) listPlacedTemp(list *map[string]RepoMade, tmp, how, digest string) (why, err error) {
	key, placed, why := st.placedStoreOf(tmp, digest)
	if why != nil || !placed {
		return why, nil
	}
	listed, err := st.onListOnce(list, string(key))
	if err != nil {
		return nil, err
	}
	if !listed {
		first, why := st.firstCommitOf(key)
		if why != nil {
			return why, nil
		}
		if err := st.listMade(RepoMade{Key: string(key), How: how, Sha: first}); err != nil {
			return nil, err
		}
		oplog.Logf("put the store %q on %s/%s: a stop cut its first write off after it was in place", key,
			people.StateDirName, ReposListName)
	}
	return nil, os.RemoveAll(tmp)
}

// onListOnce: key is on the list of the repositories Zonewiki made, read
// into *list first where it isn't yet (a start with no placed temp
// folder never reads it).
func (st *Store) onListOnce(list *map[string]RepoMade, key string) (listed bool, err error) {
	if *list == nil {
		if *list, err = readReposList(st.Cfg.Data); err != nil {
			return false, err
		}
	}
	_, listed = (*list)[key]
	return listed, nil
}

// storeUnlisted: nil where the settings in effect now list the store key
// (storeListed); else why it can't be made: a space or user removed while
// it was made, or the registry that can't tell (registryError).
func (st *Store) storeUnlisted(key storage.StoreKey) error {
	s := st.Settings()
	if err := registryError(s); err != nil {
		return err
	}
	listed, err := storeListed(s, storeFolderOf(key, true))
	if err == nil && !listed {
		err = fmt.Errorf("the store %q can't be made: no space or user lists it any more", key)
	}
	return err
}

// placeStore: the made folder renamed to the store key's place dir, the
// user's folder made where needed, never over an entry there (one that
// came meanwhile refuses), then synced up to the wiki's folder
// (Config.Sync), the test's stop asked first (stepSyncStore); placed
// once the rename is done, whatever follows.
func (st *Store) placeStore(key storage.StoreKey, made, dir string, l Landing) (placed bool, err error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o777); err != nil {
		return false, err
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("the store %q can't be made: %s came while it was made (%v); nothing renamed over it", key, dir, err)
	}
	if err := os.Rename(made, dir); err != nil {
		return false, err
	}
	if err := st.landStep(stepSyncStore, l); err != nil {
		return true, err
	}
	if !st.Cfg.Sync {
		return true, nil
	}
	return true, atomicfile.SyncDirs(st.Cfg.Data, dir)
}

// storeThere: the store key's place dir holds an entry already (a
// folder: dir), judged as the scan judges it (storeOnDisk): a key, one
// that can't be opened where it is a folder without a repository and
// git is installed (keyMade with why); an error where it is no folder,
// or no key: a repository not on the list of those Zonewiki made
// (foreignRepo), or a list that can't be read. Nothing at dir is
// renamed over or changed, and no git runs in another's repository.
func (st *Store) storeThere(key storage.StoreKey, dir string, isDir bool) error {
	made, err := readReposList(st.Cfg.Data)
	if err != nil {
		return err
	}
	unopenable := map[storage.StoreKey]error{}
	at := scanStart{history: st.Cfg.Caps.History, foreign: st.foreignRepo}
	isKey, noOne, err := at.storeOnDisk(st.Settings(), made, storeFolderOf(key, isDir), dir, unopenable)
	switch {
	case err != nil:
		return err
	case noOne:
		return st.foreignRepo(string(key), dir)
	case !isKey:
		return fmt.Errorf("the store %q can't be made: %s is there and no store's", key, dir)
	}
	return st.keyMade(key, unopenable[key])
}

// keyMade: the store key into the table (its keys A–Z), with why it
// can't be opened (nil: it can), under the table's lock and its
// generation bumped (putKeysLocked), where the settings in effect list it
// still (storeUnlisted, asked under it: a space removed before is
// refused, its key left out). The pages opened before have it from their
// next call on, so the landing that made the store lands in it (lander).
func (st *Store) keyMade(key storage.StoreKey, why error) error {
	st.repos.Lock()
	defer st.repos.Unlock()
	if err := st.storeUnlisted(key); err != nil {
		return err
	}
	keys := slices.Clone(st.repos.keys)
	if !slices.Contains(keys, key) {
		keys = append(keys, key)
		slices.Sort(keys)
	}
	st.putKeysLocked(keys)
	if why != nil {
		st.setUnopenableLocked(key, why)
	}
	return nil
}
