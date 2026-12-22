//go:build sqlitestore

package main

import (
	"testing"
	"zonewiki/internal/store"
)

// On the SQLite store too, zonewiki user add on a wiki that lost its
// settings ends the access from before, and writes the main space's first
// list only where the wiki isn't named yet.
func TestSQLiteUserAddAfterLostSettings(t *testing.T) {
	store.UseStore(sqliteOpener)
	t.Cleanup(func() { store.UseStore(nil) })
	userAddLostEnds(t, userAddLostWiki(t))
	userAddLostMainList(t, true)
	userAddLostLinks(t)
	userAddLostNoOnes(t)
	userAddLostRestored(t)
}

// A wiki.db whose .zone was lost (userAddLostState).
func TestSQLiteUserAddWithoutTheFormatFile(t *testing.T) {
	store.UseStore(sqliteOpener)
	t.Cleanup(func() { store.UseStore(nil) })
	userAddLostState(t)
}
