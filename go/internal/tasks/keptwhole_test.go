package tasks

import (
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A git store has a history once it has its repository, and none where
// that can't be told; one store that keeps
// the wiki whole (SQLite) has it from the start, with no repository to
// lack. Without a history in what the wiki's store can do, neither has.
func TestWhichStoresHaveAHistoryOnEveryStore(t *testing.T) {
	foldersOnStores(t, func(t *testing.T, cn *Tasks) {
		if store.OpenerInUse() != nil {
			if cn.Cfg.Caps.History = true; !cn.hasHistory("") {
				t.Error("the one store has none")
			}
		} else {
			cn.Cfg.Caps.History = true
			if cn.hasHistory("main") {
				t.Error("main has one without a repository")
			}
			storetest.GitOn(t, cn.Store)
			if !cn.hasHistory("main") {
				t.Error("main has none with its repository")
			}
			if cn.hasHistory("Main/x") {
				t.Error("a key of no store has one")
			}
		}
		cn.Cfg.Caps.History = false
		for _, key := range []storage.StoreKey{"", "main"} {
			if cn.hasHistory(key) {
				t.Errorf("%q has one where the wiki keeps none", key)
			}
		}
	})
}
