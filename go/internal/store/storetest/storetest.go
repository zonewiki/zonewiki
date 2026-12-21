// Package storetest: helpers for tests of every package above the store
// (news, content, the wiki, web), turning a test's wiki to what a start
// with git makes of it.
package storetest

import (
	"context"
	"path/filepath"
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
// with a repository is left as it is. Where the wiki is kept whole (one
// store) or in another store (store.OpenerInUse), History on and
// GitSetup alone, which make or find the one repository. The test fails
// on any error.
func GitOn(t testing.TB, st *store.Store, also ...storage.StoreKey) {
	t.Helper()
	if store.OpenerInUse() == nil && st.Layout() == place.SpaceStores {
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
