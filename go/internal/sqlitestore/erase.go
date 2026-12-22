//go:build sqlitestore

// A space deleted for good in the SQLite store (EraseSpace): its entries
// and its rows of the history, in the ranges of versions its caller says
// are its past, in one transaction. No version's row is deleted, as a
// missing one is a lost one (versionsWhole): a version left without a
// change is blank instead (blankVersion). What the rows held may stay in
// the database's files after it: ClearErased (erasebytes.go) clears that.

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
	versions []int64 // those a change was deleted of or changed in, and the boundaries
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
// newest first, up to Head, each ending at the boundary the next
// begins at (Passed), which moved it from the one's key to the other's,
// down to the first version.
func erasedRanges(e storage.SpaceErasure) ([]erasedRange, error) {
	bad := fmt.Errorf("sqlitestore: the space %q's past isn't one space's from now back: refused, nothing written", e.Key)
	if e.Said == "" || len(e.Stretches) == 0 || len(e.Passed) != len(e.Stretches)-1 {
		return nil, bad
	}
	head, ok := versionOr(e.Head, 0)
	if !ok {
		return nil, bad
	}
	var out []erasedRange
	var before storage.Version
	for i, st := range e.Stretches {
		ok := st.Key != "" && st.Before == before
		if i < len(e.Passed) {
			b := e.Passed[i]
			ok = ok && st.After == b.Version && st.Key == b.New && e.Stretches[i+1].Key == b.Old
		}
		r := erasedRange{from: string(st.Key) + "/"}
		r.to = past(r.from)
		var afterOK, beforeOK bool
		r.after, afterOK = versionOr(st.After, 0)
		r.before, beforeOK = versionOr(st.Before, head+1)
		if !ok || !afterOK || !beforeOK || r.after >= r.before {
			return nil, bad
		}
		out, before = append(out, r), st.After
	}
	return out, nil
}

// versionOr: v's number, none where v names no version, or none for no v.
func versionOr(v storage.Version, none int64) (int64, bool) {
	if v == "" {
		return none, true
	}
	return versionOf(v)
}

// all: the steps of EraseSpace in their order. The history's stamp is
// raised where anything went, so what was read before is read again.
func (er *erasing) all(ctx context.Context, e storage.SpaceErasure, ranges []erasedRange) error {
	if err := er.headHolds(ctx, e); err != nil {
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
	if _, err := er.exec(ctx, `UPDATE versions SET message = ?
		WHERE id IN (SELECT value FROM json_each(?)) AND EXISTS (SELECT 1 FROM changes c WHERE c.version = versions.id)`, e.Said, idsJSON(er.versions)); err != nil {
		return err
	}
	if len(er.versions) > 0 || er.entries > 0 {
		if _, err := er.exec(ctx, "UPDATE meta SET value = value + 1 WHERE key = 'stamp'"); err != nil {
			return err
		}
	}
	return er.blobs(ctx)
}

// headHolds: an error where e's Head isn't a version of this store (none
// said though it has some, or one newer than its newest), as e isn't of
// its past then; and where a later version changed something at e's key,
// whose page there now would go with the space's entries.
func (er *erasing) headHolds(ctx context.Context, e storage.SpaceErasure) error {
	head, _ := versionOr(e.Head, 0) // a version's name or "": erasedRanges
	key := string(e.Key) + "/"
	var newest int64
	var since bool
	if err := er.tx.QueryRowContext(ctx, `SELECT (SELECT coalesce(max(id), 0) FROM versions), EXISTS (SELECT 1 FROM changes
		WHERE version > ?1 AND (rel >= ?2 AND rel < ?3 OR from_rel >= ?2 AND from_rel < ?3))`, head, key, past(key)).Scan(&newest, &since); err != nil {
		return err
	}
	switch {
	case head > newest || head == 0 && newest > 0:
		return fmt.Errorf("its past was read at the version %q, and the newest is %d", e.Head, newest)
	case since:
		return fmt.Errorf("something was changed there after the version %q its past was read at", e.Head)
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

// holds: whether rel lies in the range's folder.
func (r erasedRange) holds(rel string) bool { return rel >= r.from && rel < r.to }

// changesIn: the versions noted of the changes in r, and of the pages moved
// out of it; and the pages moved in from outside it.
func (er *erasing) changesIn(ctx context.Context, r erasedRange) ([]movedIn, error) {
	rows, err := er.tx.QueryContext(ctx, `SELECT version, rel, from_rel, before FROM changes
		WHERE (rel >= ?1 AND rel < ?2 OR from_rel >= ?1 AND from_rel < ?2) AND version > ?3 AND version < ?4 ORDER BY version, rel`, r.from, r.to, r.after, r.before)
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
		if m.from = from.String; r.holds(rel) && from.Valid && !r.holds(m.from) {
			in = append(in, m)
		}
	}
	return in, rows.Err()
}

// boundary: b, a move of the erased space itself, gone with every change
// of its version, or gone already (erasedBefore); an error where it isn't recorded as b, or its version
// holds another change than that move's.
func (er *erasing) boundary(ctx context.Context, b storage.SpaceBoundary) error {
	id, _ := versionOf(b.Version)
	if n, err := er.exec(ctx, "DELETE FROM space_moves WHERE version = ? AND old = ? AND new = ?", id, string(b.Old), string(b.New)); err != nil {
		return err
	} else if n != 1 {
		return er.erasedBefore(ctx, id, b)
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

// erasedBefore: nil where the boundary b, which isn't recorded, was erased
// already: its version id is there, blank; else an error.
func (er *erasing) erasedBefore(ctx context.Context, id int64, b storage.SpaceBoundary) error {
	var blank bool
	if err := er.tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM versions v WHERE v.id = ? AND "+blankVersion+")", id).Scan(&blank); err != nil {
		return err
	}
	if !blank {
		return fmt.Errorf("the version %s is no move from %q to %q", b.Version, b.Old, b.New)
	}
	return nil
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
