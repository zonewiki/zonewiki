//go:build sqlitestore

// The SQLite store's history, its files (storage.History, B6.4d1): a file
// as a version had it (the newest row of its name at or before the
// version, unless a move took the name away since), what versions took
// away (Deleted: removed rows and moves, each with the text before), and
// what is not as the newest version has it (Unversioned: the entries
// whose blob isn't the one landed, with the draft's writer). Diff and
// Log's line counts are historydiff.go's.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// blobAt: the blob rel has in v, and its size and row's bytes (nil:
// chunks); ErrNoVersion for a version the store never made, ErrNotExist
// for a file v hasn't, another error for a blob the version names and the
// store lost.
func blobAt(ctx context.Context, q querier, rules storage.NameRules, v storage.Version, rel string) (id, size int64, data any, err error) {
	if _, ok := versionOf(v); !ok {
		return 0, 0, nil, fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
	}
	if !rules.CleanRel(rel) {
		return 0, 0, nil, fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	at, err := known(ctx, q, v)
	if err != nil {
		return 0, 0, nil, err
	}
	var put, away sql.NullInt64
	var blob sql.NullInt64
	var how int
	err = q.QueryRowContext(ctx, "SELECT version, how, blob FROM changes WHERE rel = ? AND version <= ? ORDER BY version DESC LIMIT 1", rel, at).Scan(&put, &how, &blob)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil, err
	}
	err = q.QueryRowContext(ctx, "SELECT max(version) FROM changes WHERE from_rel = ? AND version <= ?", rel, at).Scan(&away)
	switch {
	case err != nil:
		return 0, 0, nil, err
	case !put.Valid || how == howRemoved || away.Valid && away.Int64 > put.Int64:
		return 0, 0, nil, fmt.Errorf("%q in %s: %w", rel, v, storage.ErrNotExist)
	case !blob.Valid:
		return 0, 0, nil, fmt.Errorf("sqlitestore: the change of %q in %d names no blob", rel, put.Int64)
	}
	size, data, err = blobRow(ctx, q, blob.Int64, rel)
	return blob.Int64, size, data, err
}

// blobRow: the size and row's bytes of the blob id (nil: chunks); an
// error, never ErrNotExist, where its row is gone.
func blobRow(ctx context.Context, q querier, id int64, rel string) (size int64, data any, err error) {
	err = q.QueryRowContext(ctx, "SELECT size, data FROM blobs WHERE id = ?", id).Scan(&size, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil, fmt.Errorf("sqlitestore: the blob %d of %q is lost", id, rel)
	}
	return size, data, err
}

// openAt: a reader of rel as v has it (blobAt), its chunks read as it
// comes to them.
func (s *Store) openAt(ctx context.Context, v storage.Version, rel string) (*blobReader, error) {
	tx, err := s.readTx(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	id, size, data, err := blobAt(ctx, tx, s.rules, v, rel)
	if err != nil {
		return nil, err
	}
	return openBlob(ctx, s.read, id, size, data, storage.FileInfo{Rel: rel, Size: size})
}

// TextAt: storage.History's TextAt.
func (s *Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	r, err := s.openAt(ctx, v, rel)
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return pagefiles.Newlines(string(b)), nil
}

// TextsAt: storage.History's TextsAt, read in one transaction.
func (s *Store) TextsAt(ctx context.Context, ask []storage.At, see func(i int, text string, err error) bool) error {
	tx, err := s.readTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, a := range ask {
		var text string
		id, _, _, err := blobAt(ctx, tx, s.rules, a.Version, a.Rel)
		if err == nil {
			text, err = textOf(ctx, tx, sql.NullInt64{Int64: id, Valid: true}, a.Rel)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			text = ""
		}
		if !see(i, text, err) {
			return nil
		}
	}
	return ctx.Err()
}

// OpenAt: storage.History's OpenAt.
func (s *Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	r, err := s.openAt(ctx, v, rel)
	if err != nil {
		return nil, err
	}
	return r, nil
}

// CopyAt: storage.History's CopyAt, a chunk at a time.
func (s *Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	r, err := s.openAt(ctx, v, rel)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	return err
}

// SizeAt: storage.History's SizeAt.
func (s *Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	tx, err := s.readTx(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	_, size, _, err := blobAt(ctx, tx, s.rules, v, rel)
	return size, err
}

// SameAt: storage.History's SameAt: the entry's blob now is the one v
// has (a blob is kept once for its bytes); an error where rel has no
// entry.
func (s *Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	tx, err := s.readTx(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	id, _, _, err := blobAt(ctx, tx, s.rules, v, rel)
	if err != nil {
		return false, err
	}
	var now int64
	err = tx.QueryRowContext(ctx, "SELECT blob FROM entries WHERE rel = ?", rel).Scan(&now)
	if errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("sqlitestore: %q is not on hand to compare", rel)
	}
	return err == nil && now == id, err
}

// removal: a Removal and the blob of its last text.
type removal struct {
	storage.Removal
	before sql.NullInt64
}

// Deleted: storage.History's Deleted: the rows that removed or moved
// away, newest first; a version or its parent lost is an error.
func (s *Store) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if ask.Rel == "" && ask.In.Empty() {
		return ctx.Err()
	}
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return err
	}
	tx, err := s.readTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rs, err := removals(ctx, tx, ask)
	if err != nil {
		return err
	}
	for _, r := range rs {
		if ask.Texts {
			r.Text, r.TextErr = textOf(ctx, tx, r.before, r.Rel)
		}
		if !see(r.Removal) {
			return nil
		}
	}
	return ctx.Err()
}

// removals: the removals and moves away ask picks, newest first, read
// whole before any is handed out. Only the rows of what ask picks are
// read, so a damaged one of another space stops nothing.
func removals(ctx context.Context, q querier, ask storage.DeletedAsk) ([]removal, error) {
	var after int64
	if ask.After != "" {
		var err error
		if after, err = known(ctx, q, ask.After); err != nil {
			return nil, err
		}
	}
	query := `SELECT c.version, c.rel, c.how, c.before, c.from_rel, v.at, v.id IS NULL, c.version > 1 AND p.id IS NULL
		FROM changes c LEFT JOIN versions v ON v.id = c.version LEFT JOIN versions p ON p.id = c.version - 1
		WHERE c.version > ? AND `
	args := []any{after}
	if ask.Rel != "" {
		query += "(c.how = 3 AND c.rel = ? OR c.how = 4 AND c.from_rel = ?)"
		args = append(args, ask.Rel, ask.Rel)
	} else {
		in, inArgs := rangesOf(ask.In, "c.rel")
		away, awayArgs := rangesOf(ask.In, "c.from_rel")
		query += "(c.how = 3 AND " + in + " OR c.how = 4 AND " + away + ")"
		args = append(append(args, inArgs...), awayArgs...)
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY c.version DESC, c.rel", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []removal
	for rows.Next() {
		r, err := scanRemoval(rows)
		if err != nil {
			return nil, err
		}
		if ask.Rel != "" || ask.In.Covers(r.Rel) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// rangesOf: the condition that the column col lies in a range of in's
// prefixes (Scope.Prefixes), with its values; "1" for the whole wiki. in
// isn't empty.
func rangesOf(in storage.Scope, col string) (cond string, args []any) {
	ranges := in.Prefixes()
	if ranges[0] == "" { // alone then: the whole wiki
		return "1", nil
	}
	var ors []string
	for _, pre := range ranges {
		ors, args = append(ors, col+" >= ? AND "+col+" < ?"), append(args, pre, past(pre))
	}
	return "(" + strings.Join(ors, " OR ") + ")", args
}

// scanRemoval: a row of removals' query.
func scanRemoval(r rowScanner) (removal, error) {
	var id, at sql.NullInt64
	var rm removal
	var how int
	var from sql.NullString
	var noVersion, noParent bool
	if err := r.Scan(&id, &rm.Rel, &how, &rm.before, &from, &at, &noVersion, &noParent); err != nil {
		return removal{}, err
	}
	if noVersion || noParent {
		return removal{}, fmt.Errorf("sqlitestore: the version %d, or the one before it, is lost", id.Int64)
	}
	rm.Version, rm.Parent, rm.At = versionID(id.Int64), versionID(id.Int64-1), timeOf(at.Int64)
	if how == howMoved {
		if !from.Valid {
			return removal{}, fmt.Errorf("sqlitestore: the move to %q in %d names no rel it came from", rm.Rel, id.Int64)
		}
		rm.Rel, rm.To = from.String, rm.Rel
	}
	return rm, nil
}

// textOf: the text of the blob before (a removal's last), "\n" line ends;
// an error, never ErrNotExist, where it is lost.
func textOf(ctx context.Context, q querier, before sql.NullInt64, rel string) (string, error) {
	if !before.Valid {
		return "", fmt.Errorf("sqlitestore: the removal of %q names no text before it", rel)
	}
	b, err := blobBytes(ctx, q, before.Int64, rel)
	return pagefiles.Newlines(b), err
}

// blobBytes: the bytes of the blob id (of rel), as they are kept; an
// error, never ErrNotExist, where its row or a chunk is lost.
func blobBytes(ctx context.Context, q querier, id int64, rel string) (string, error) {
	size, data, err := blobRow(ctx, q, id, rel)
	if err != nil {
		return "", err
	}
	r, err := openBlob(ctx, q, id, size, data, storage.FileInfo{Rel: rel, Size: size})
	if err != nil {
		return "", err
	}
	b, err := io.ReadAll(r)
	return string(b), err
}

// Unversioned: storage.History's Unversioned: the entries whose blob is
// not the one their newest version landed (entries_unversioned), each
// Untracked where none landed, else Changed, with the draft's writers
// (writersOf; none: a hand edit, Zonewiki's own) and its write's time
// (Since: the entry's modified). Only the rows of what ask picks are read
// (ask.Rel, or the ranges of ask.In's Prefixes), so a damaged row of one
// space keeps no other's from who asks of them.
// A removal or a move is never left unversioned
// here (a draft only puts texts), so none is Removed or Added.
func (s *Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if ask.Rel == "" && ask.In.Empty() {
		return nil, ctx.Err()
	}
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	query := "SELECT rel, landed IS NULL, writer, modified FROM entries WHERE (writer IS NOT NULL OR landed IS NOT blob) AND landed IS NOT blob"
	var args []any
	if ask.Rel != "" {
		query, args = query+" AND rel = ?", []any{ask.Rel}
	} else {
		in, inArgs := rangesOf(ask.In, "rel")
		query, args = query+" AND "+in, inArgs
	}
	rows, err := s.read.QueryContext(ctx, query+" ORDER BY rel", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storage.Unversioned{}
	for rows.Next() {
		var u storage.Unversioned
		var never bool
		var writer sql.NullString
		var modified int64
		if err := rows.Scan(&u.Rel, &never, &writer, &modified); err != nil {
			return nil, err
		}
		u.How, u.Writers, u.Since = storage.Changed, writersOf(writer), time.Unix(0, modified)
		if never {
			u.How = storage.Untracked
		}
		if ask.Rel != "" || ask.In.Covers(u.Rel) {
			out = append(out, u)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
