module zonewiki

go 1.27.5

require (
	github.com/yuin/goldmark v1.8.6
	golang.org/x/text v0.43.0
)

// The SQLite store's driver and what it needs, linked only into a build
// with the tag sqlitestore (go/sqlitestore.go, internal/sqlitestore): the
// released binaries hold none of it (TestOnlyTheTaggedBuildHasTheDriver,
// and ./run.sh binaries' go version -m check). modernc.org/libc is the
// version the driver's own go.mod names.
require modernc.org/sqlite v1.64.0

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sys v0.49.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

// Zonewiki's own files (zonefiles.go at the repository's root: the browser
// code, the docs, the licenses), built into the binary. A module of its
// own, since go:embed reaches only below its package's folder.
require zonefiles v0.0.0

replace zonefiles => ../
