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
	"io/fs"
	"net/url"
	"os"
	"strings"
	"time"
	"zonewiki/internal/storage"

	_ "modernc.org/sqlite" // the driver, registered as "sqlite"
)

// ErrNewerSchema: Open's answer for a database made by a newer Zonewiki
// (its user_version above SchemaVersion), which this one would misread:
// it is left as it is.
var ErrNewerSchema = errors.New("the database was made by a newer Zonewiki")

// ErrLostRows: Open's answer for a store that lost versions it had made
// (rows of versions gone: the newest, or one between), which its history
// would read as never made; it is refused and left as it is, never
// repaired at open. A lost row of a version's changes isn't told (no
// count of them is kept per version): that version reads as changing
// fewer files, a limit of the store's contract.
var ErrLostRows = errors.New("the database lost versions it had made")

// readConns: how many connections read at once; with the one writer and
// 2 MiB of page cache each (cache_size), at most 10 MiB of cache.
const readConns = 4

// Options: how a store is opened. The zero value is the durable one.
type Options struct {
	// NoSync: a write is on disk when SQLite's WAL says so, not synced at
	// every commit (synchronous NORMAL, not FULL): for ZONE_SYNC off,
	// where a crash may lose the last writes but never breaks the file.
	NoSync bool
	// Hooks: what Land calls after each version (storage.Hooks).
	Hooks storage.Hooks
	// busy: how long a write waits for another process's lock before
	// ErrBusy; zero: busyWait. A test's, to see ErrBusy without waiting.
	busy time.Duration
}

// busyWait: how long a write waits for another's lock (busy_timeout).
const busyWait = 5 * time.Second

// Store: a wiki kept in one SQLite database; made by Open, ended by Close.
// It is a storage.Store.
type Store struct {
	write *sql.DB // one connection; its transactions begin IMMEDIATE
	read  *sql.DB // up to readConns, query_only
	rules storage.NameRules
	hooks storage.Hooks
	path  string   // the database's file; its log is path + "-wal"
	id    [2]int64 // meta's 'store', the first two numbers of every stamp
}

// Open: the store in the database file at path, holding to rules on every
// method (an error where rules has no page rule: every name would be
// refused), made there (with its
// tables, at SchemaVersion) when the file is missing or empty. It refuses,
// and changes nothing, where the database was made at another schema
// version (ErrNewerSchema for a newer one), where it holds tables and no
// version (not a store), where it is at SchemaVersion without the tables
// and meta's rows a store has, where it lost versions it had made
// (ErrLostRows), and where WAL can't be turned on, since
// readers would then wait for the writer. What it refuses it asks on a
// read-only connection without pragmas (probe), so the file isn't
// switched to WAL or locked for writing first.
func Open(ctx context.Context, path string, rules storage.NameRules, o Options) (*Store, error) {
	if rules.Page == nil {
		return nil, errors.New("sqlitestore: no page name rule")
	}
	name := "file:" + (&url.URL{Path: path}).EscapedPath() + "?"
	fresh, err := probe(ctx, path, name)
	if err != nil {
		return nil, fmt.Errorf("sqlitestore %s: %w", path, err)
	}
	durability := "FULL"
	if o.NoSync {
		durability = "NORMAL"
	}
	busy := o.busy
	if busy == 0 {
		busy = busyWait
	}
	pragmas := url.Values{"_pragma": {
		fmt.Sprintf("busy_timeout(%d)", busy.Milliseconds()), "journal_mode(WAL)", "synchronous(" + durability + ")",
		"foreign_keys(1)", "cache_size(-2000)", "mmap_size(0)",
	}}
	w, err := sql.Open("sqlite", name+pragmas.Encode()+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	s := &Store{write: w, rules: rules, hooks: o.Hooks, path: path}
	if err := s.prepare(ctx, fresh); err != nil {
		w.Close()
		return nil, fmt.Errorf("sqlitestore %s: %w", path, err)
	}
	pragmas.Add("_pragma", "query_only(1)")
	if s.read, err = sql.Open("sqlite", name+pragmas.Encode()); err != nil {
		w.Close()
		return nil, err
	}
	s.read.SetMaxOpenConns(readConns)
	if s.id, err = readID(ctx, s.read); err != nil {
		s.Close()
		return nil, fmt.Errorf("sqlitestore %s: %w", path, err)
	}
	return s, nil
}

// readID: meta's 'store', 32 hex digits, as the two numbers every stamp
// of the store begins with; an error for anything else.
func readID(ctx context.Context, db *sql.DB) ([2]int64, error) {
	var text string
	if err := db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'store'").Scan(&text); err != nil {
		return [2]int64{}, err
	}
	b, err := hex.DecodeString(text)
	if err != nil || len(b) != 16 {
		return [2]int64{}, fmt.Errorf("the store's id %q is no 32 hex digits", text)
	}
	var id [2]int64
	for i, x := range b {
		id[i/8] = id[i/8]<<8 | int64(x)
	}
	return id, nil
}

// Close: both pools closed; the store isn't used after.
func (s *Store) Close() error {
	return errors.Join(s.read.Close(), s.write.Close())
}

// storeTables: the tables a store has, which probe asks for in a database
// at SchemaVersion.
var storeTables = []string{"meta", "blobs", "chunks", "entries", "versions", "changes", "space_moves"}

// probe: whether the database at path (name: its URI, ending in "?") is
// new, missing or empty, to be made; nil for a store at SchemaVersion with
// its tables, meta's stamp and id and its versions whole; else why it is
// refused. Asked on a
// connection that only reads (mode=ro) and sets no pragma, so a file
// refused is left byte for byte.
func probe(ctx context.Context, path, name string) (fresh bool, err error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	db, err := sql.Open("sqlite", name+"mode=ro")
	if err != nil {
		return false, err
	}
	defer db.Close()
	var version, tables, ours, rows int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return false, err
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema").Scan(&tables); err != nil {
		return false, err
	}
	switch {
	case version > SchemaVersion:
		return false, fmt.Errorf("%w (schema %d; this one knows %d)", ErrNewerSchema, version, SchemaVersion)
	case version == 0 && tables == 0:
		return true, nil
	case version != SchemaVersion:
		return false, fmt.Errorf("schema version %d with %d tables: not a store this Zonewiki made", version, tables)
	}
	q := "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name IN ('" + strings.Join(storeTables, "', '") + "')"
	if err := db.QueryRowContext(ctx, q).Scan(&ours); err != nil {
		return false, err
	}
	if ours == len(storeTables) {
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM meta WHERE key IN ('stamp', 'store')").Scan(&rows); err != nil {
			return false, err
		}
	}
	if ours != len(storeTables) || rows != 2 {
		return false, notAStore(ctx, db, version, ours, rows)
	}
	return false, versionsWhole(ctx, db)
}

// notAStore: why probe refuses the database at the schema version with
// ours of the store's tables and rows of meta's two: one that lacks
// space_moves alone is a development build's, and the words say so.
func notAStore(ctx context.Context, db *sql.DB, version, ours, rows int) error {
	var moves int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name = 'space_moves'").Scan(&moves); err != nil {
		return err
	}
	if moves == 0 && ours == len(storeTables)-1 {
		return errors.New("made by a development build of Zonewiki before it recorded the moves of spaces (no table space_moves): not a store this one opens, and left as it is; make the wiki anew")
	}
	return fmt.Errorf("schema version %d without a store's tables and meta's two rows (%d of %d tables, %d rows): not a store", version, ours, len(storeTables), rows)
}

// versionsWhole: nil where the versions are 1 to the last one SQLite's
// counter made (sqlite_sequence, raised by every version inserted and
// never taken back), each there; ErrLostRows where one is gone, the
// newest too, which max(id) alone would not tell, and where the counter's
// own row is gone (then nothing tells a lost newest version): its error
// says the way out, a backup, or the row put back where the versions
// left are whole. Nothing is repaired here.
func versionsWhole(ctx context.Context, db *sql.DB) error {
	var counted, made, newest, kept int64
	err := db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM sqlite_sequence WHERE name = 'versions'), coalesce((SELECT seq FROM sqlite_sequence WHERE name = 'versions'), 0), coalesce(max(id), 0), count(*) FROM versions").Scan(&counted, &made, &newest, &kept)
	if err != nil {
		return err
	}
	switch {
	case counted == 0 && kept > 0 && kept == newest:
		return fmt.Errorf("%w: SQLite's count of the versions made (its sqlite_sequence row) is lost, so a lost newest version can't be told; restore a backup, or, sure that version %d is the newest made, put the row back: INSERT INTO sqlite_sequence (name, seq) VALUES ('versions', %d)", ErrLostRows, newest, newest)
	case made != newest || kept != newest:
		return fmt.Errorf("%w: %d made, the newest kept %d, %d kept", ErrLostRows, made, newest, kept)
	}
	return nil
}

// prepare: WAL checked at the writer's first connection, and a new
// database (fresh, by probe) made at SchemaVersion in one transaction,
// which finds it still empty first.
func (s *Store) prepare(ctx context.Context, fresh bool) error {
	var mode string
	if err := s.write.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return fmt.Errorf("journal mode %q, not WAL: readers would wait for the writer", mode)
	}
	if !fresh {
		return nil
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
	if version != 0 || tables != 0 {
		return fmt.Errorf("made by another while it was opened (schema version %d, %d tables)", version, tables)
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
