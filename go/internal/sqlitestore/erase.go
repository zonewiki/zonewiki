//go:build sqlitestore

// A space deleted for good in the SQLite store (EraseSpace): its entries
// and its rows of the history, in the ranges of versions its caller says
// are its past, in one transaction. No version's row is deleted, as a
// missing one is a lost one (versionsWhole): a version left without a
// change is blank instead (blankVersion). What the freed rows held stays
// in the database's file and its log until SQLite writes over it: that is
// not this transaction's.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"zonewiki/internal/storage"
)

// blankVersion: the condition on a version v that EraseSpace left it
// blank: no author, email or message, no change, and no space's boundary
// (which may have no change either).
const blankVersion = "v.author = '' AND v.email = '' AND v.message = '' " +
	"AND NOT EXISTS (SELECT 1 FROM changes b WHERE b.version = v.id) AND NOT EXISTS (SELECT 1 FROM space_moves m WHERE m.version = v.id)"

// erasing: what EraseSpace keeps while it deletes.
type erasing struct {
	tx       *sql.Tx
	versions []int64 // those a change was deleted of, and the boundaries
	entries  int64   // how many entries went
}

// erasedRange: the rows a stretch takes: those at names from From to
// before To in the versions above After and below Before.
type erasedRange struct {
	from, to      string
	after, before int64
}

// movedIn: a page another space's version moved into the erased space.
type movedIn struct {
	version int64
	from    string
	before  sql.NullInt64
}

// EraseSpace: storage.SpaceMover's, in one transaction. Foreign rows are
// told by the version and the name: a move with one end in the space
// keeps the other end, as the other space's own removal or new page.
func (s *Store) EraseSpace(ctx context.Context, e storage.SpaceErasure) error {
	ranges, err := erasedRanges(e)
	if err != nil {
		return err
	}
	tx, err := s.write.BeginTx(ctx, nil)
	if err != nil {
		return busyOr(err)
	}
	defer tx.Rollback()
	if err := (&erasing{tx: tx}).all(ctx, e, ranges); err != nil {
		return busyOr(fmt.Errorf("sqlitestore: the space %q not deleted, nothing written: %w", e.Key, err))
	}
	return busyOr(tx.Commit())
}

// erasedRanges: e's stretches as ranges; an error where one names no
// folder or no version, or where they aren't the past of one space: the
// newest first, up to now, each ending at the boundary the next
// begins at (Passed), which moved it from the one's key to the other's,
// down to the first version.
func erasedRanges(e storage.SpaceErasure) ([]erasedRange, error) {
	bad := fmt.Errorf("sqlitestore: the space %q's past isn't one space's from now back: refused, nothing written", e.Key)
	if len(e.Stretches) == 0 || len(e.Passed) != len(e.Stretches)-1 {
		return nil, bad
	}
	var out []erasedRange
	var before storage.Version
	for i, st := range e.Stretches {
		r := erasedRange{from: string(st.Key) + "/", before: 1<<63 - 1}
		r.to = past(r.from)
		ok := st.Key != "" && st.Before == before
		if i < len(e.Passed) {
			b := e.Passed[i]
			ok = ok && st.After == b.Version && st.Key == b.New && e.Stretches[i+1].Key == b.Old
		}
		if st.After != "" {
			id, is := versionOf(st.After)
			r.after, ok = id, ok && is
		}
		if st.Before != "" {
			id, is := versionOf(st.Before)
			r.before, ok = id, ok && is
		}
		if !ok || r.after >= r.before {
			return nil, bad
		}
		out, before = append(out, r), st.After
	}
	return out, nil
}

// all: the steps of EraseSpace in their order. The history's stamp is
// raised where anything went, so what was read before is read again.
func (er *erasing) all(ctx context.Context, e storage.SpaceErasure, ranges []erasedRange) error {
	if err := er.unchanged(ctx, e.Head); err != nil {
		return err
	}
	for _, r := range ranges {
		if err := er.stretch(ctx, r); err != nil {
			return err
		}
	}
	for _, b := range e.Passed {
		if err := er.boundary(ctx, b); err != nil {
			return err
		}
	}
	key := string(e.Key) + "/"
	var err error
	if er.entries, err = er.exec(ctx, "DELETE FROM entries WHERE rel >= ? AND rel < ?", key, past(key)); err != nil {
		return err
	}
	if _, err := er.exec(ctx, `UPDATE versions SET author = '', email = '', message = '', author_at = NULL
		WHERE id IN (SELECT value FROM json_each(?)) AND NOT EXISTS (SELECT 1 FROM changes c WHERE c.version = versions.id)`, idsJSON(er.versions)); err != nil {
		return err
	}
	if len(er.versions) > 0 || er.entries > 0 {
		if _, err := er.exec(ctx, "UPDATE meta SET value = value + 1 WHERE key = 'stamp'"); err != nil {
			return err
		}
	}
	return er.blobs(ctx)
}

// exec: q run; how many rows it changed.
func (er *erasing) exec(ctx context.Context, q string, args ...any) (int64, error) {
	res, err := er.tx.ExecContext(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// unchanged: ErrChanged where the newest version isn't head: the ranges
// were read of a history that has gone on.
func (er *erasing) unchanged(ctx context.Context, head storage.Version) error {
	var newest sql.NullInt64
	if err := er.tx.QueryRowContext(ctx, "SELECT max(id) FROM versions").Scan(&newest); err != nil {
		return err
	}
	now := storage.Version("")
	if newest.Valid {
		now = versionID(newest.Int64)
	}
	if now != head {
		return fmt.Errorf("the newest version is %q, not %q: %w", now, head, storage.ErrChanged)
	}
	return nil
}

// stretch: the changes in r deleted, and what they say of other spaces
// kept: a page moved in is removed at the name it had, one moved out is
// new at the name it took.
func (er *erasing) stretch(ctx context.Context, r erasedRange) error {
	in, err := er.changesIn(ctx, r)
	if err != nil {
		return err
	}
	if _, err := er.exec(ctx, "DELETE FROM changes WHERE rel >= ? AND rel < ? AND version > ? AND version < ?", r.from, r.to, r.after, r.before); err != nil {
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
	_, err = er.exec(ctx, "UPDATE changes SET how = ?, before = NULL, from_rel = NULL WHERE from_rel >= ? AND from_rel < ? AND version > ? AND version < ?",
		howAdded, r.from, r.to, r.after, r.before)
	return err
}

// changesIn: the versions of the changes in r noted, and the pages they
// moved in from outside it.
func (er *erasing) changesIn(ctx context.Context, r erasedRange) ([]movedIn, error) {
	rows, err := er.tx.QueryContext(ctx, "SELECT version, from_rel, before FROM changes WHERE rel >= ? AND rel < ? AND version > ? AND version < ? ORDER BY version, rel",
		r.from, r.to, r.after, r.before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var in []movedIn
	for rows.Next() {
		var m movedIn
		var from sql.NullString
		if err := rows.Scan(&m.version, &from, &m.before); err != nil {
			return nil, err
		}
		if n := len(er.versions); n == 0 || er.versions[n-1] != m.version {
			er.versions = append(er.versions, m.version)
		}
		if m.from = from.String; from.Valid && (m.from < r.from || m.from >= r.to) {
			in = append(in, m)
		}
	}
	return in, rows.Err()
}

// boundary: b, a move of the erased space itself, gone with every change
// of its version; an error where it isn't recorded as b, or its version
// holds another change than that move's.
func (er *erasing) boundary(ctx context.Context, b storage.SpaceBoundary) error {
	id, _ := versionOf(b.Version)
	if n, err := er.exec(ctx, "DELETE FROM space_moves WHERE version = ? AND old = ? AND new = ?", id, string(b.Old), string(b.New)); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("the version %s is no move from %q to %q", b.Version, b.Old, b.New)
	}
	old, new := string(b.Old)+"/", string(b.New)+"/"
	var foreign bool
	if err := er.tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM changes WHERE version = ?
		AND (rel < ? OR rel >= ? OR from_rel IS NOT NULL AND (from_rel < ? OR from_rel >= ?)))`, id, new, past(new), old, past(old)).Scan(&foreign); err != nil {
		return err
	}
	if foreign {
		return fmt.Errorf("the version %s changed more than its move from %q to %q", b.Version, b.Old, b.New)
	}
	er.versions = append(er.versions, id)
	_, err := er.exec(ctx, "DELETE FROM changes WHERE version = ?", id)
	return err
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
