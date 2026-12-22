//go:build sqlitestore

// A space deleted for good in the SQLite store (EraseSpace): its entries
// and its rows of the history, told by the space's key, in one
// transaction. No version's row is deleted, as a missing one is a lost one
// (versionsWhole): a version left without a change is blank instead
// (blankVersion). What the rows held may stay in the database's files
// after it: ClearErased (erasebytes.go) clears that.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"zonewiki/internal/storage"
)

// blankVersion: the condition on a version v that EraseSpace left it
// blank: no author, email or message, and no change.
const blankVersion = "v.author = '' AND v.email = '' AND v.message = '' " +
	"AND NOT EXISTS (SELECT 1 FROM changes b WHERE b.version = v.id)"

// erasedSpace: the space EraseSpace deletes: the names from from to before
// to, and the newest version when its deletion was begun (0: none).
type erasedSpace struct {
	from, to string
	head     int64
}

// erasing: what EraseSpace keeps while it deletes.
type erasing struct {
	tx       *sql.Tx
	versions []int64 // those a change was deleted of or changed in
	entries  int64   // how many entries went
}

// movedIn: a page another space's version moved into the erased space.
type movedIn struct {
	version int64
	from    string
	before  sql.NullInt64
}

// EraseSpace: storage.SpaceEraser's, in one transaction. Foreign rows are
// told by the version and the name: a move with one end in the space
// keeps the other end, as the other space's own removal or new page.
func (s *Store) EraseSpace(ctx context.Context, e storage.SpaceErasure) error {
	head, ok := int64(0), true
	if e.Head != "" {
		head, ok = versionOf(e.Head)
	}
	if !ok || e.Key == "" || e.Said == "" {
		return fmt.Errorf("sqlitestore: the space %q not deleted, nothing written: no key, no message or no version %q", e.Key, e.Head)
	}
	sp := erasedSpace{from: string(e.Key) + "/", to: past(string(e.Key) + "/"), head: head}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return busyOr(err)
	}
	defer tx.Rollback()
	if err := (&erasing{tx: tx}).all(ctx, sp, e.Said); err != nil {
		return busyOr(fmt.Errorf("sqlitestore: the space %q not deleted, nothing written: %w", e.Key, err))
	}
	return busyOr(tx.Commit())
}

// all: the steps of EraseSpace in their order. The history's stamp is
// raised where anything went, so what was read before is read again.
func (er *erasing) all(ctx context.Context, sp erasedSpace, said string) error {
	if err := er.headHolds(ctx, sp); err != nil {
		return err
	}
	if err := er.changes(ctx, sp); err != nil {
		return err
	}
	var err error
	if er.entries, err = er.exec(ctx, "DELETE FROM entries WHERE rel >= ? AND rel < ?", sp.from, sp.to); err != nil {
		return err
	}
	if _, err := er.exec(ctx, `UPDATE versions SET author = '', email = '', message = '', author_at = NULL
		WHERE id IN (SELECT value FROM json_each(?)) AND NOT EXISTS (SELECT 1 FROM changes c WHERE c.version = versions.id)`, idsJSON(er.versions)); err != nil {
		return err
	}
	if _, err := er.exec(ctx, `UPDATE versions SET message = ?
		WHERE id IN (SELECT value FROM json_each(?)) AND EXISTS (SELECT 1 FROM changes c WHERE c.version = versions.id)`, said, idsJSON(er.versions)); err != nil {
		return err
	}
	if len(er.versions) > 0 || er.entries > 0 {
		if _, err := er.exec(ctx, "UPDATE meta SET value = value + 1 WHERE key = 'stamp'"); err != nil {
			return err
		}
	}
	return er.blobs(ctx)
}

// headHolds: an error where sp's head is newer than this store's newest
// version, as the deletion was begun on another then; and where a later
// version changed something in the space, which isn't the deletion's to
// take: every change there now is one of head or before it. A deletion begun
// before the store's first version (head 0) holds while no version changed
// anything in the space.
func (er *erasing) headHolds(ctx context.Context, sp erasedSpace) error {
	var newest int64
	var since bool
	if err := er.tx.QueryRowContext(ctx, `SELECT (SELECT coalesce(max(id), 0) FROM versions), EXISTS (SELECT 1 FROM changes
		WHERE version > ?1 AND (rel >= ?2 AND rel < ?3 OR from_rel >= ?2 AND from_rel < ?3))`, sp.head, sp.from, sp.to).Scan(&newest, &since); err != nil {
		return err
	}
	switch {
	case sp.head > newest:
		return fmt.Errorf("its deletion was begun at the version %d, and the newest is %d", sp.head, newest)
	case since:
		return fmt.Errorf("something was changed there after the version %d its deletion was begun at", sp.head)
	}
	return nil
}

// exec: q run; how many rows it changed.
func (er *erasing) exec(ctx context.Context, q string, args ...any) (int64, error) {
	res, err := er.tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// changes: the space's changes deleted, and what they say of other spaces
// kept: a page moved in is removed at the name it had, one moved out is
// new at the name it took.
func (er *erasing) changes(ctx context.Context, sp erasedSpace) error {
	in, err := er.changesIn(ctx, sp)
	if err != nil {
		return err
	}
	if _, err := er.exec(ctx, "DELETE FROM changes WHERE rel >= ? AND rel < ?", sp.from, sp.to); err != nil {
		return err
	}
	for _, m := range in {
		// Not where the version says already what became of the name: a file
		// there again, or another move from it.
		if _, err := er.exec(ctx, `INSERT INTO changes (version, rel, how, before) SELECT ?1, ?2, ?3, ?4
			WHERE NOT EXISTS (SELECT 1 FROM changes WHERE version = ?1 AND (rel = ?2 OR from_rel = ?2))`, m.version, m.from, howRemoved, m.before); err != nil {
			return err
		}
	}
	_, err = er.exec(ctx, "UPDATE changes SET how = ?, before = NULL, from_rel = NULL WHERE from_rel >= ? AND from_rel < ?", howAdded, sp.from, sp.to)
	return err
}

// holds: whether rel lies in the space.
func (sp erasedSpace) holds(rel string) bool { return rel >= sp.from && rel < sp.to }

// changesIn: the versions noted of the changes in sp, and of the pages moved
// out of it; and the pages moved in from outside it.
func (er *erasing) changesIn(ctx context.Context, sp erasedSpace) ([]movedIn, error) {
	rows, err := er.tx.QueryContext(ctx, `SELECT version, rel, from_rel, before FROM changes
		WHERE rel >= ?1 AND rel < ?2 OR from_rel >= ?1 AND from_rel < ?2 ORDER BY version, rel`, sp.from, sp.to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var in []movedIn
	for rows.Next() {
		var m movedIn
		var rel string
		var from sql.NullString
		if err := rows.Scan(&m.version, &rel, &from, &m.before); err != nil {
			return nil, err
		}
		if n := len(er.versions); n == 0 || er.versions[n-1] != m.version {
			er.versions = append(er.versions, m.version)
		}
		if m.from = from.String; sp.holds(rel) && from.Valid && !sp.holds(m.from) {
			in = append(in, m)
		}
	}
	return in, rows.Err()
}

// blobs: every blob nothing names any more deleted with its chunks: the
// erased space's, and a draft's text a later draft took the place of,
// which nothing says whose it was.
func (er *erasing) blobs(ctx context.Context) error {
	rows, err := er.tx.QueryContext(ctx, `SELECT id FROM blobs b WHERE NOT EXISTS (SELECT 1 FROM entries WHERE blob = b.id)
		AND NOT EXISTS (SELECT 1 FROM entries WHERE landed = b.id) AND NOT EXISTS (SELECT 1 FROM changes WHERE blob = b.id)
		AND NOT EXISTS (SELECT 1 FROM changes WHERE before = b.id)`)
	if err != nil {
		return err
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM chunks WHERE blob IN (SELECT value FROM json_each(?))", "DELETE FROM blobs WHERE id IN (SELECT value FROM json_each(?))"} {
		if _, err := er.exec(ctx, q, idsJSON(ids)); err != nil {
			return err
		}
	}
	return nil
}
