//go:build sqlitestore

// Opening a SQLite store (Open): its two pools of connections, the pragmas
// every connection runs, a new database made at SchemaVersion, and the
// refusal of a database this binary can't read (a newer schema, a file
// that isn't a store, a disk without WAL).

package sqlitestore

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"

	_ "modernc.org/sqlite" // the driver, registered as "sqlite"
)

// ErrNewerSchema: Open's answer for a database made by a newer Zonewiki
// (its user_version above SchemaVersion), which this one would misread:
// it is left as it is.
var ErrNewerSchema = errors.New("the database was made by a newer Zonewiki")

// readConns: how many connections read at once; with the one writer and
// 2 MiB of page cache each (cache_size), at most 10 MiB of cache.
const readConns = 4

// Options: how a store is opened. The zero value is the durable one.
type Options struct {
	// NoSync: a write is on disk when SQLite's WAL says so, not synced at
	// every commit (synchronous NORMAL, not FULL): for ZONE_SYNC off,
	// where a crash may lose the last writes but never breaks the file.
	NoSync bool
}

// Store: a wiki kept in one SQLite database; made by Open, ended by Close.
type Store struct {
	write *sql.DB // one connection; its transactions begin IMMEDIATE
	read  *sql.DB // up to readConns, query_only
}

// Open: the store in the database file at path, made there (with its
// tables, at SchemaVersion) when the file is missing or empty. It refuses,
// and changes nothing, where the database was made at another schema
// version (ErrNewerSchema for a newer one), where it holds tables and no
// version (not a store), and where WAL can't be turned on, since readers
// would then wait for the writer.
func Open(ctx context.Context, path string, o Options) (*Store, error) {
	durability := "FULL"
	if o.NoSync {
		durability = "NORMAL"
	}
	pragmas := url.Values{"_pragma": {
		"busy_timeout(5000)", "journal_mode(WAL)", "synchronous(" + durability + ")",
		"foreign_keys(1)", "cache_size(-2000)", "mmap_size(0)",
	}}
	name := "file:" + (&url.URL{Path: path}).EscapedPath() + "?"
	w, err := sql.Open("sqlite", name+pragmas.Encode()+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	s := &Store{write: w}
	if err := s.prepare(ctx); err != nil {
		w.Close()
		return nil, fmt.Errorf("sqlitestore %s: %w", path, err)
	}
	pragmas.Add("_pragma", "query_only(1)")
	if s.read, err = sql.Open("sqlite", name+pragmas.Encode()); err != nil {
		w.Close()
		return nil, err
	}
	s.read.SetMaxOpenConns(readConns)
	return s, nil
}

// Close: both pools closed; the store isn't used after.
func (s *Store) Close() error {
	return errors.Join(s.read.Close(), s.write.Close())
}

// prepare: the database checked at the writer's first connection, and
// made at SchemaVersion if it is new, in one transaction.
func (s *Store) prepare(ctx context.Context) error {
	var mode string
	if err := s.write.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("journal mode %q, not WAL: readers would wait for the writer", mode)
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version, tables int
	if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&tables); err != nil {
		return err
	}
	switch {
	case version > SchemaVersion:
		return fmt.Errorf("%w (schema %d; this one knows %d)", ErrNewerSchema, version, SchemaVersion)
	case version == SchemaVersion:
		return nil
	case version != 0 || tables != 0:
		return fmt.Errorf("schema version %d with %d tables: not a store this Zonewiki made", version, tables)
	}
	id := make([]byte, 16)
	rand.Read(id)
	for _, q := range []string{
		schemaSQL,
		fmt.Sprintf("PRAGMA user_version = %d", SchemaVersion),
		"INSERT INTO meta (key, value) VALUES ('stamp', 0), ('store', '" + hex.EncodeToString(id) + "')",
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return tx.Commit()
}
