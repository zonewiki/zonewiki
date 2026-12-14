//go:build sqlitestore

package web

// Under the tag sqlitestore every wiki of web's tests is kept in the
// SQLite store (suiteonsqlite_sqlite_test.go): suiteOnSQLite says so.
func init() { suiteOnSQLite = true }
