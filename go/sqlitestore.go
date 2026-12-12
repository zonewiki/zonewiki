// The SQLite store in the build with the tag sqlitestore (go build -tags
// sqlitestore), never in Zonewiki's own build: this file and
// internal/sqlitestore alone name the store and its driver
// (TestOnlyTheTaggedBuildHasTheDriver). It links the store in, so that the
// tagged build is built and tested as the store grows; nothing opens it
// yet.

//go:build sqlitestore

package main

import _ "zonewiki/internal/sqlitestore"
