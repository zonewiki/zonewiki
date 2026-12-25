// Package storetest: helpers for tests of every package above the store
// (news, content, the wiki, web), turning a test's wiki to what a start
// with git makes of it.
package storetest

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// StartStores: s put in effect and st's stores read by it, as a start does
// it (StartUnmade), then the repository of each space and home s lists
// that has none made, and from now on of each one a change of the users or
// spaces adds, as the server makes them (store.KeepStoresMade; the folder
// alone while git is off: GitOn makes it a repository). Not for a test in
// which a change takes effect under the settings lock (an adopt in this
// process): the maker would wait for that lock for ever. The test fails on
// any error of the start, and where a store isn't made (allMade).
func StartStores(t testing.TB, st *store.Store, s *store.Settings) {
	t.Helper()
	StartUnmade(t, st, s)
	st.KeepStoresMade()
	allMade(t, st)
	if _, on := makes.Swap(st, true); !on {
		t.Cleanup(func() { makes.Delete(st) })
	}
}

// makes: the stores StartStores keeps made, until their test ends.
var makes sync.Map

// allMade: the test fails where st's settings list a space or home the
// maker should have made and didn't (toBeMade): no write makes it later. The
// log has why. A test that puts something else at its place passes (the
// store is closed then, not unmade), and so does one that says itself which
// stores there are (SplitStores); one that wants a space unmade starts by
// StartUnmade, or takes it away again (Unmade).
func allMade(t testing.TB, st *store.Store) {
	t.Helper()
	repos, err := st.Repositories()
	if KeptWhole() || err != nil {
		return
	}
	made := map[string]bool{}
	for _, r := range repos {
		made[string(r.Key)] = true
	}
	if !made[place.MainSpaceName] {
		return // its folder isn't taken as a store per space: nothing is made there
	}
	for _, key := range toBeMade(st.Settings()) {
		if made[key] {
			continue
		}
		if err := st.SequenceHistoryRefused(storage.StoreKey(key)); err != nil && strings.Contains(err.Error(), "isn't made yet") {
			t.Errorf("the space %s has no repository: %v", key, err)
		}
	}
}

// toBeMade: the folders of the spaces and homes s lists that the maker makes:
// none of a file that can't be read, of a space deleted for good or being so,
// or moved to a private one.
func toBeMade(s *store.Settings) []string {
	if s == nil || s.Spaces() == nil {
		return nil
	}
	var keys []string
	for _, name := range s.Spaces().Names() {
		if sp := s.Spaces().Space(name); sp.Broken == "" && !sp.Erased && !sp.EndedPrivate {
			keys = append(keys, name)
		}
	}
	for user := range s.Users {
		keys = append(keys, place.UserFolder(user))
		for _, name := range s.Spaces().PrivateKeptNames(user) {
			if key, ok := place.PrivateSpaceFolder(user, name); ok && s.Spaces().PrivateKept(user, name).Broken == "" {
				keys = append(keys, key)
			}
		}
	}
	return slices.DeleteFunc(keys, func(key string) bool {
		p, _ := place.SpaceAt(key)
		_, going := s.Spaces().Going()[p]
		return going
	})
}

// StartUnmade: s put in effect and st's stores read by it
// (store.StartStores), none made: a space or home s lists that has no
// folder stays without a repository, for a test that needs one so.
// A store that made them before (StartStores) goes on making them at each
// change.
func StartUnmade(t testing.TB, st *store.Store, s *store.Settings) {
	t.Helper()
	if _, err := st.StartStores(s); err != nil {
		t.Fatal(err)
	}
}

// ReadAgain: st's stores read again by its settings, as the next change
// does; what couldn't be told (a link or a file at a space's place) is said
// in the log.
func ReadAgain(st *store.Store) { _, _ = st.StartStores(st.Settings()) }

// Unmade: the stores keys of st, made with the wiki's others (StartStores),
// not made yet again, for a test that needs a listed space without a
// repository: their folders gone, with a user's that is left empty, and
// their lines on the list of the repositories, the stores read again. The
// next change of the users or spaces makes them, as a server does, and so
// does GitOn. Fails the test where one holds more than its .git and
// .gitignore or isn't there; nothing where the wiki is kept whole.
func Unmade(t testing.TB, st *store.Store, keys ...string) {
	t.Helper()
	if KeptWhole() {
		return
	}
	list := st.StatePath(store.ReposListName)
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(b), "\n")
	for _, key := range keys {
		dir := filepath.Join(st.Cfg.Data, filepath.FromSlash(key))
		holds, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		git, err := history.HasGitDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		holds = slices.DeleteFunc(holds, func(e os.DirEntry) bool { return e.Name() == ".gitignore" })
		if own := map[bool]int{false: 0, true: 1}[git]; len(holds) > own { // git's folder
			t.Fatalf("Unmade: %s holds more than a new repository: %v", key, holds)
		}
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if up := filepath.Dir(dir); up != filepath.Clean(st.Cfg.Data) {
			_ = os.Remove(up) // stays where it holds another space
		}
		lines = slices.DeleteFunc(lines, func(l string) bool { return strings.HasPrefix(l, key+"\t") })
	}
	if err := os.WriteFile(list, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
	StartUnmade(t, st, st.Settings())
}

// MadeAlone: st's settings in effect again with git on, the stores keys made
// repositories (GitOn) and no other: what else the settings list stays
// without one, as StartUnmade leaves it.
func MadeAlone(t testing.TB, st *store.Store, keys ...string) {
	t.Helper()
	also := make([]storage.StoreKey, len(keys))
	for i, k := range keys {
		also[i] = storage.StoreKey(k)
	}
	GitOn(t, st, also...)
}

// GitOn turns git on for st, a test's wiki made without it, as though
// the wiki had been made with git: each of its stores (Repositories) and
// each of also, without a repository yet, made one in place as a start
// makes a space's (store.MakeSpaceRepo: its files the first commit) and
// listed as made by the format (store.ListRepos, RepoByFormat), the
// stores read again (StartStores), then History on, GitSetup, and where st
// makes the stores its settings list (StartStores here), those missing
// made (allMade). A store with a repository is left as it is. Every one is listed as the
// format's, where a start lists main by "start" and the maker a
// space's by "write": a test reading .zone/repos sees that difference. A
// key of also only gets its repository: whether it is a store is the
// settings'. A key of also that names no store's folder (place.
// IsStoreKey) fails the test before anything is made, whichever store
// the wiki is kept in. Where the wiki is kept in another store (OpenerInUse),
// History on alone: that store keeps its own history, and a start of
// it sets up no git (no repository at the root, none per space). The
// test fails on any error.
func GitOn(t testing.TB, st *store.Store, also ...storage.StoreKey) {
	t.Helper()
	for _, k := range also {
		if !place.IsStoreKey(string(k)) {
			t.Fatalf("GitOn: %q names no store's folder", k)
		}
	}
	if KeptWhole() {
		st.Cfg.Caps.History = true
		return
	}
	repos, err := st.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	dirs := map[storage.StoreKey]string{}
	for _, r := range repos {
		dirs[r.Key] = r.Dir
	}
	for _, k := range also {
		dirs[k] = filepath.Join(st.Cfg.Data, filepath.FromSlash(string(k)))
	}
	gitOnMakeRepos(t, st, dirs)
	StartUnmade(t, st, st.Settings())
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	st.MakeStores()
	if _, on := makes.Load(st); on {
		allMade(t, st)
	}
}

// gitOnMakeRepos: each folder of dirs, by its store's key, that is no
// repository yet made one as a start with git makes a space's, side by
// side, then all listed.
func gitOnMakeRepos(t testing.TB, st *store.Store, dirs map[storage.StoreKey]string) {
	t.Helper()
	var mu sync.Mutex
	var made []store.RepoMade
	var failed []error
	var wg sync.WaitGroup
	for key, dir := range dirs {
		wg.Go(func() {
			there, err := history.HasGitDir(dir)
			if there && err == nil {
				return
			}
			m := store.RepoMade{Key: string(key), How: store.RepoByFormat}
			if err == nil {
				m.Sha, err = store.MakeSpaceRepo(dir, m.Key, time.Now().Unix(), store.SpaceRepoRun{Git: func(env []string, args ...string) store.GitResult {
					return gitrepo.Repo{Dir: dir, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
				}})
			}
			mu.Lock()
			defer mu.Unlock()
			made, failed = append(made, m), append(failed, err)
		})
	}
	wg.Wait()
	if err := errors.Join(failed...); err != nil {
		t.Fatal(err)
	}
	if len(made) == 0 {
		return
	}
	unlock, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := store.ListRepos(st.Cfg.Data, false, made...); err != nil {
		t.Fatal(err)
	}
}

// Commit: the files at paths (in the wiki), as a test wrote or removed
// them on disk, landed by user (the author; "": Zonewiki itself); the test
// fails where Land does.
func Commit(t testing.TB, st *store.Store, user, message string, paths ...string) {
	t.Helper()
	if _, err := st.Land(store.Landing{User: user, Message: commitwords.Subject(message), Paths: paths}); err != nil {
		t.Fatal(err)
	}
}

// GitIn: git run as Zonewiki runs it (gitrepo) in the repository of the
// store key of st (its folder in the wiki's, "main", "dev",
// "~/alice/home"), its result as git gave it. The test fails where that
// folder holds no repository of its own, so no git call falls through
// to another repository or to none and reads as "nothing there".
func GitIn(t testing.TB, st *store.Store, key string, args ...string) store.GitResult {
	t.Helper()
	dir := filepath.Join(st.Cfg.Data, filepath.FromSlash(key))
	if there, err := history.HasGitDir(dir); err != nil || !there {
		t.Fatalf("GitIn: %s holds no repository (%v)", dir, err)
	}
	return gitrepo.Repo{Dir: dir, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
}

// HeadSHA: the commit the repository of the store key of st is at
// (GitIn); the test fails where git does or prints none. Where the wiki
// is kept in another store (OpenerInUse), which keeps one history
// of the whole wiki and no repository, the newest version of it that
// changed something in the key's folder (storeHead): a write in main
// leaves dev's as it was on either. The key "" is the wiki kept whole,
// its newest version. A key that names no store's folder (place.
// IsStoreKey) fails the test on either.
func HeadSHA(t testing.TB, st *store.Store, key string) string {
	t.Helper()
	if key != "" && !place.IsStoreKey(key) {
		t.Fatalf("HeadSHA: %q names no store's folder", key)
	}
	if KeptWhole() {
		return storeHead(t, st, key)
	}
	r := GitIn(t, st, key, "rev-parse", "HEAD")
	sha := strings.TrimSpace(r.Stdout)
	if r.Code != 0 || sha == "" {
		t.Fatalf("HeadSHA of %s: git exit %d: %s", key, r.Code, strings.TrimSpace(r.Stderr))
	}
	return sha
}

// storeHead: the newest version of the wiki kept in another store
// (OpenerInUse) that changed something under the folder key ("":
// the newest of all), read through a handle of its own on its database
// (store.DBName), closed after; the test fails where it can't be read
// or there is none.
func storeHead(t testing.TB, st *store.Store, key string) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := OpenerInUse().Open(filepath.Join(st.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatalf("HeadSHA: the wiki's database can't be opened: %v", err)
	}
	if c, ok := s.(io.Closer); ok {
		defer c.Close()
	}
	var v storage.Version
	if key == "" {
		v, err = s.Head(context.Background())
	} else {
		err = s.Log(context.Background(), storage.LogAsk{In: storage.Under(key), Max: 1}, func(c storage.Change) bool { v = c.ID; return true })
	}
	if err != nil || v == "" {
		t.Fatalf("HeadSHA: the wiki's store has no version of %q (%v)", key, err)
	}
	return string(v)
}

// PagesInStores: when the test ends, each of pages (wiki rels, as a
// test's wiki maker takes them: main/x, dev/x, ~/alice/home/x) is in one
// of st's stores (Repositories), or the test fails with "name the
// page's space": a page whose space the settings never made is read by
// no one, and no test passes on it. Not where the wiki is kept in
// another store, which is never split.
func PagesInStores(t testing.TB, st *store.Store, pages map[string]string) {
	t.Helper()
	if KeptWhole() || len(pages) == 0 {
		return
	}
	t.Cleanup(func() {
		if out := pagesOutsideStores(st, pages); len(out) > 0 {
			t.Errorf("the test's pages %q are in no store: their space isn't one by the settings (WithGroups, WithUsers, ConfigWikiSpaces make one); name the page's space", out)
		}
	})
}

// pagesOutsideStores: the rels of pages in none of st's stores, sorted;
// all of them where the stores can't be told.
func pagesOutsideStores(st *store.Store, pages map[string]string) []string {
	keys := map[string]bool{}
	repos, err := st.Repositories()
	if err == nil {
		for _, r := range repos {
			keys[string(r.Key)] = true
		}
	}
	var out []string
	for rel := range pages {
		if k, _, _ := place.StoreOf(rel); !keys[k] {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}
