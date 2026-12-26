package guards

import "slices"

// storeGrants: the words a //zone:door mark in package store may have, each
// with who may then name the marked name as store.X; a mark without a word
// opens it to every folder. Why a name is open its doc comment says, which
// a marked name must have; here is what each word is for. No name that
// makes, opens or writes a store is open to every door, and the package
// exports no variable (TestTheDoorsListsHold/Store), so a door can't write
// the store's state through one.
var storeGrants = []doorsGrant{
	// Package main, its tests included: what its commands ask with no Store of
	// their own, and the opener it sets once at its start (UseStore), not the
	// web's or the tools' code. Not SettingsLock: adopt writes the space's file
	// on the lock it took (wk.Store.LockSettings) where it took it, so main never
	// names the type, and no lock made by a literal (which the held doors would
	// trust) reaches a space's file.
	{list: "main", dir: "."},
	// Main's tests: what adopt's plant to be refused, and a landing's steps, at
	// which they stop it.
	{list: "main_test", dir: ".", only: "_test.go"},
	// Adopt's checks, which have no Store of their own.
	{list: "adopt", dir: "internal/adopt"},
	// Test helpers, which land a test's pages and set up its store.
	{list: "wikitest", dir: "internal/wiki/wikitest"},
	{list: "storetest", dir: "internal/store/storetest"},
	{list: "accesstest", dir: "internal/access/accesstest"},
	// A door's test built only with the tag sqlitestore, which runs its package
	// on the SQLite store; not its package's code, nor a test every build runs.
	// Any test may set the opener through storetest, which product code may not
	// import. tagged: a file the faultpoints build doesn't take. That it is one
	// only the tag sqlitestore builds rests on checkLayerFolderWithTests, whose
	// Fatal refuses an unbuilt file importing zonewiki/ unless
	// sqliteTaggedTestMayImport finds its //go:build sqlitestore line
	// (sqliteTagged): loosen that and this grant opens with it.
	{list: "sqlite_test", only: "_sqlite_test.go", tagged: true},
}

// storeMemberGrants: the same for the fields and methods of Store, which the
// web and the tools use too (wk.Store.X). Each says who uses it: a member
// has no mark without a word. One is opened only if it gives no access (a
// setting, a stamp, a fact of git), or to tests' helpers. Only the words a
// member has are here: one for another folder is a decision of its own.
var storeMemberGrants = []doorsGrant{
	{list: "main", dir: "."},
	{list: "web", dir: "internal/web"},
	{list: "mcp", dir: "internal/mcp"},
	{list: "wikitest", dir: "internal/wiki/wikitest"},
	{list: "storetest", dir: "internal/store/storetest"},
	{list: "accesstest", dir: "internal/access/accesstest"},
}

// storeLayerFolders: the store and the layers above it, which hold the
// one store and may name all of package store.
var storeLayerFolders = slices.Concat(wikiFolders, []string{"internal/access", "internal/search", "internal/news", "internal/spaces"})
