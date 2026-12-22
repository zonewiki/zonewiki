//go:build sqlitestore

// The SQLite store's schema (schemaSQL) and its version (SchemaVersion):
// what a new database is made with, and the number a database says it was
// made with (PRAGMA user_version), which Open asks before anything else.

package sqlitestore

// SchemaVersion: the version of schemaSQL, kept in the database as PRAGMA
// user_version. Open makes a new database at it and refuses one made at
// another (ErrNewerSchema for a newer one, made by a newer Zonewiki):
// a change to the tables raises it, with the step that takes an older
// database to it.
const SchemaVersion = 1

// schemaSQL: the tables of a new database, run once in the transaction
// that sets user_version (Open). What each table is for:
//
//   - meta: 'stamp', the counter every write and removal raises, and
//     'store', a random id that is part of every stamp the store hands out.
//   - blobs: bytes by their sha256, shared by now and by every version;
//     up to 1 MiB in data, a larger one in chunks of 1 MiB (data NULL), so
//     no read holds a whole upload. enc: how the bytes are kept (0: as
//     they are).
//   - entries: what the wiki holds now, by its path (rel, compared by
//     bytes); fold: rel folded as strings.EqualFold folds, for "is this
//     name taken in any case" (not unique: a twin in case is not refused);
//     kind 1 page, 2 upload, 3 task file, 4 other; landed: the blob of its
//     newest version (NULL: never landed); writer: who wrote it unversioned
//     (NULL: blob is landed's).
//   - versions and changes: the history, a version and what it changed
//     (how: added, changed, removed, moved; from_rel: moved from, the
//     name the move took away, which has no row of its own). A version's
//     ids are 1, 2, … with none left out (never taken back), its parent
//     the one before; at: unix nanoseconds; author_at: when its author
//     wrote it, RFC 3339 with the author's offset (NULL: at, in UTC).
//   - space_moves: the boundaries, each a version that moved a whole space
//     from the key old to the key new (storage.Landing.SpaceMove), written
//     in the version's own transaction (spacemoves.go).
//
// A space deleted for good (EraseSpace) leaves its versions' rows, blank.
// entries_blob, entries_landed, changes_blob and changes_before are for
// it: whether a blob is named by anything, asked of each blob, and by
// SQLite itself (the foreign keys) of each one deleted.
const schemaSQL = `
CREATE TABLE meta (key TEXT PRIMARY KEY, value) WITHOUT ROWID;

CREATE TABLE blobs (
  id     INTEGER PRIMARY KEY,
  sha256 BLOB NOT NULL UNIQUE,
  size   INTEGER NOT NULL,
  enc    INTEGER NOT NULL DEFAULT 0,
  data   BLOB
);
CREATE TABLE chunks (
  blob INTEGER NOT NULL REFERENCES blobs(id),
  n    INTEGER NOT NULL,
  data BLOB NOT NULL,
  PRIMARY KEY (blob, n)
) WITHOUT ROWID;

CREATE TABLE entries (
  rel      TEXT PRIMARY KEY,
  fold     TEXT NOT NULL,
  kind     INTEGER NOT NULL,
  blob     INTEGER NOT NULL REFERENCES blobs(id),
  stamp    INTEGER NOT NULL,
  modified INTEGER NOT NULL,
  created  INTEGER NOT NULL,
  size     INTEGER NOT NULL,
  landed   INTEGER REFERENCES blobs(id),
  writer   TEXT
) WITHOUT ROWID;
CREATE INDEX entries_unversioned ON entries(rel) WHERE writer IS NOT NULL OR landed IS NOT blob;
CREATE INDEX entries_fold ON entries(fold);
CREATE INDEX entries_blob ON entries(blob);
CREATE INDEX entries_landed ON entries(landed);

CREATE TABLE versions (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  at      INTEGER NOT NULL,
  author  TEXT NOT NULL,
  email   TEXT NOT NULL,
  message TEXT NOT NULL,
  author_at TEXT
);
CREATE TABLE changes (
  version  INTEGER NOT NULL REFERENCES versions(id),
  rel      TEXT NOT NULL,
  how      INTEGER NOT NULL,
  blob     INTEGER REFERENCES blobs(id),
  before   INTEGER REFERENCES blobs(id),
  from_rel TEXT,
  PRIMARY KEY (version, rel)
) WITHOUT ROWID;
CREATE INDEX changes_rel ON changes(rel, version);
CREATE INDEX changes_from ON changes(from_rel, version) WHERE from_rel IS NOT NULL;
CREATE INDEX changes_blob ON changes(blob);
CREATE INDEX changes_before ON changes(before);

CREATE TABLE space_moves (
  version INTEGER PRIMARY KEY REFERENCES versions(id),
  old     TEXT NOT NULL,
  new     TEXT NOT NULL
);
`
