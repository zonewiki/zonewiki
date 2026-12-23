// Package storetest: helpers for tests of every package above the store
// (news, content, the wiki, web), turning a test's wiki to what a start
// with git makes of it.
package storetest

import (
	"context"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// GitOn turns git on for st, a test's wiki made without it, as though
// the wiki had been made with git: each of its stores (Repositories) and
// each of also, without a repository yet, made one in place as a start
// makes a space's (store.MakeSpaceRepo: its files the first commit) and
// listed as made by the format (store.ListRepos, RepoByFormat), the
// stores read again (StartStores), then History on and GitSetup. A store
// with a repository is left as it is. Every one is listed as the
// format's, where a start lists main by "start" and a space's first
// write by "write": a test reading .zone/repos sees that difference. A
// key of also only gets its repository: whether it is a store is the
// settings'. A key of also that names no store's folder (place.
// IsStoreKey) fails the test before anything is made, whichever store
// the wiki is kept in. Where the wiki is kept whole (one store), History on and GitSetup alone, which make or find the one
// repository. Where it is kept in another store (store.OpenerInUse),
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
	if store.OpenerInUse() != nil {
		st.Cfg.Caps.History = true
		return
	}
	if st.Layout() == place.SpaceStores {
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
		for k, dir := range dirs {
			gitOnMakeRepo(t, st, k, dir)
		}
		if _, err := st.StartStores(st.Settings()); err != nil {
			t.Fatal(err)
		}
	}
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
}

// gitOnMakeRepo: the folder dir of the store key made a repository and
// listed, as a start with git makes a space's, unless it has one.
func gitOnMakeRepo(t testing.TB, st *store.Store, key storage.StoreKey, dir string) {
	t.Helper()
	if there, err := history.HasGitDir(dir); err != nil || there {
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	run := store.SpaceRepoRun{Git: func(env []string, args ...string) store.GitResult {
		return gitrepo.Repo{Dir: dir, Env: env, Sync: st.Cfg.Sync}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout}, args...)
	}}
	sha, err := store.MakeSpaceRepo(dir, string(key), time.Now().Unix(), run)
	if err != nil {
		t.Fatal(err)
	}
	unlock, err := st.ShareSettings()
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if err := store.ListRepos(st.Cfg.Data, false, store.RepoMade{Key: string(key), How: store.RepoByFormat, Sha: sha}); err != nil {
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
// is kept in another store (store.OpenerInUse), which keeps one history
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
	if store.OpenerInUse() != nil {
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
// (store.OpenerInUse) that changed something under the folder key ("":
// the newest of all), read through a handle of its own on its database
// (store.DBName), closed after; the test fails where it can't be read
// or there is none.
func storeHead(t testing.TB, st *store.Store, key string) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenerInUse().Open(filepath.Join(st.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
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
	if store.OpenerInUse() != nil || len(pages) == 0 {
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
		if k, _, _ := place.StoreOf(place.SpaceStores, rel); !keys[k] {
			out = append(out, rel)
		}
	}
	slices.Sort(out)
	return out
}
