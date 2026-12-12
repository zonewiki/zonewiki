//go:build sqlitestore

// Package sqlitestore is the wiki kept in one SQLite database instead of
// files and git, built only with the tag sqlitestore (go build -tags
// sqlitestore), so that Zonewiki's own build holds none of it: not this
// package, not the driver (modernc.org/sqlite, SQLite's C translated to
// Go, no cgo). TestOnlyTheTaggedBuildHasTheDriver (go/) and ./run.sh
// binaries' go version -m check keep it so. Not released, and nothing
// opens it yet but its tests and the tagged build of package main
// (go/sqlitestore.go).
//
// Start reading at schema.go (the tables, and what each is for) and
// open.go (Open: the connections, their pragmas, and the schema's version,
// which a newer database than this binary knows refuses), then pages.go
// (the page reads, Size, Taken) and land.go (Land: one transaction, all
// or none). It is a storage.Store, held to the contract every store holds
// (storagetest.RunPages, RunStore); of Zonewiki it imports the interface
// and leaves alone.
package sqlitestore
