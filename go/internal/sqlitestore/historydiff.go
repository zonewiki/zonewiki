//go:build sqlitestore

// The SQLite store's diffs (storage.History's Diff) and Log's line counts
// (LogAsk.Lines), of the files' bytes as kept, by textdiff: git's diff,
// but for what textdiff's doc says (no function context, no index line,
// an ambiguous run of changed lines where git's indent heuristic would
// not put it). A side that has no such file is an empty one (git's
// /dev/null); a version unknown is ErrNoVersion, and a row or blob lost
// an error, never a side read as empty: a failed read is never "no
// change". A diff's line ends are "\n" (pagefiles.Newlines), as the git
// store hands out git's output: a "\r\n" changed to "\n" is a line gone
// and come that reads the same.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/textdiff"
)

// Diff: storage.History's Diff: FromRel as From has it (From "": To's
// parent; with To "" too, the newest version) against ToRel as To has it
// (To "": the entry on hand now), in one read transaction.
func (s *Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	if ask.ToRel == "" {
		ask.ToRel = ask.FromRel
	}
	for _, rel := range []string{ask.FromRel, ask.ToRel} {
		if !s.rules.CleanRel(rel) {
			return "", fmt.Errorf("%w: the file %q", storage.ErrBadScope, rel)
		}
	}
	if ask.From == "" && ask.To == "" {
		ask.ToRel = ask.FromRel // what is unversioned: one file, as the git store's
	}
	tx, err := s.readTx(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	from, to, err := diffVersions(ctx, tx, ask)
	if err != nil {
		return "", err
	}
	var a, b textdiff.File
	var aBlob, bBlob int64
	if a, aBlob, err = fileAt(ctx, tx, s.rules, from, ask.FromRel); err != nil {
		return "", err
	}
	if ask.To == "" {
		b, bBlob, err = fileNow(ctx, tx, ask.ToRel)
	} else {
		b, bBlob, err = fileAt(ctx, tx, s.rules, to, ask.ToRel)
	}
	if err != nil {
		return "", err
	}
	if a.Text == b.Text && aBlob != bBlob && !a.None && !b.None {
		// Two blobs of one text are one blob (by their sha256): a side is
		// a big blob's stand-in, the other a file holding its words. The
		// blobs differ, so the diff says so (both binary: "\x00").
		b.Text += "\x00"
	}
	return pagefiles.Newlines(textdiff.Unified(a, b)), nil
}

// diffVersions: the ids of ask's two versions, each known (ErrNoVersion
// else); from 0 where there is none before (To's the first, or the store
// has no version yet), to 0 for what is on hand now.
func diffVersions(ctx context.Context, q querier, ask storage.DiffAsk) (from, to int64, err error) {
	if ask.To != "" {
		if to, err = known(ctx, q, ask.To); err != nil {
			return 0, 0, err
		}
	}
	switch {
	case ask.From != "":
		from, err = known(ctx, q, ask.From)
	case ask.To != "":
		from = to - 1 // a version's parent is the one before (schemaSQL)
	default:
		var head sql.NullInt64
		err = q.QueryRowContext(ctx, "SELECT max(id) FROM versions").Scan(&head)
		from = head.Int64
	}
	return from, to, err
}

// bigBlob: git's core.bigFileThreshold (512 MiB): a blob larger is
// diffed and counted as binary, unread, as git does (diffText).
var bigBlob int64 = 512 << 20

// diffText: the blob id's text as Diff and the line counts take it: its
// bytes, read whole (blobBytes), or for a blob over bigBlob, unread, a
// stand-in textdiff takes for binary (a small file may hold its words:
// Diff tells the two apart by blob); an error, never a text, where its
// row is lost.
func diffText(ctx context.Context, q querier, id int64, rel string) (string, error) {
	var size int64
	err := q.QueryRowContext(ctx, "SELECT size FROM blobs WHERE id = ?", id).Scan(&size)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("sqlitestore: the blob %d of %q is lost", id, rel)
	} else if err != nil {
		return "", err
	}
	if size > bigBlob {
		return fmt.Sprintf("\x00a blob of %d bytes, %d", size, id), nil
	}
	return blobBytes(ctx, q, id, rel)
}

// fileAt: rel as the version id has it (blobAt), and its blob; None
// (blob 0) where it hasn't it or id is 0.
func fileAt(ctx context.Context, q querier, rules storage.NameRules, id int64, rel string) (textdiff.File, int64, error) {
	if id == 0 {
		return textdiff.File{Rel: rel, None: true}, 0, nil
	}
	blob, _, _, err := blobAt(ctx, q, rules, versionID(id), rel)
	if errors.Is(err, storage.ErrNotExist) {
		return textdiff.File{Rel: rel, None: true}, 0, nil
	} else if err != nil {
		return textdiff.File{}, 0, err
	}
	text, err := diffText(ctx, q, blob, rel)
	return textdiff.File{Rel: rel, Text: text}, blob, err
}

// fileNow: rel as the store holds it now, and its blob; None (blob 0)
// where it holds no such file.
func fileNow(ctx context.Context, q querier, rel string) (textdiff.File, int64, error) {
	var blob int64
	err := q.QueryRowContext(ctx, "SELECT blob FROM entries WHERE rel = ?", rel).Scan(&blob)
	if errors.Is(err, sql.ErrNoRows) {
		return textdiff.File{Rel: rel, None: true}, 0, nil
	} else if err != nil {
		return textdiff.File{}, 0, err
	}
	text, err := diffText(ctx, q, blob, rel)
	return textdiff.File{Rel: rel, Text: text}, blob, err
}

// countLines: c's changes of rel (its own, or a move away from it)
// counted, as the git store's Log counts them: a move as a rename (from
// the text it took), else as Files says (a move without LogAsk.Moves a
// removal of the one name and an addition of the other); -1 for a binary
// side.
func countLines(ctx context.Context, q querier, c *storage.Change, rel string) error {
	id, _ := versionOf(c.ID)
	rs, err := lineRows(ctx, q, id, rel)
	if err != nil {
		return err
	}
	for i := range c.Files {
		f := &c.Files[i]
		for _, r := range rs {
			before, after, ok := r.sides(*f, rel)
			if !ok {
				continue
			}
			if f.Added, f.Deleted, err = countBlobs(ctx, q, before, after, rel); err != nil {
				return fmt.Errorf("sqlitestore: the lines of %q in %s: %w", rel, c.ID, err)
			}
		}
	}
	return nil
}

// lineRow: a row of changes countLines reads.
type lineRow struct {
	rel          string
	blob, before sql.NullInt64
	from         sql.NullString
}

// lineRows: the version id's rows of rel, or of a move away from it.
func lineRows(ctx context.Context, q querier, id int64, rel string) ([]lineRow, error) {
	rows, err := q.QueryContext(ctx, "SELECT rel, blob, before, from_rel FROM changes WHERE version = ? AND (rel = ? OR from_rel = ?)", id, rel, rel)
	if err != nil {
		return nil, err
	}
	var rs []lineRow
	for rows.Next() {
		var r lineRow
		if err := rows.Scan(&r.rel, &r.blob, &r.before, &r.from); err != nil {
			rows.Close()
			return nil, err
		}
		rs = append(rs, r)
	}
	return rs, errors.Join(rows.Err(), rows.Close())
}

// sides: the blobs before and after that f, a change of rel, counts from
// the row r; ok false where r isn't f's.
func (r lineRow) sides(f storage.FileChange, rel string) (before, after sql.NullInt64, ok bool) {
	if f.How == storage.Moved {
		return r.before, r.blob, f.Rel == r.rel && (f.Rel == rel || f.From == rel)
	}
	if f.Rel != rel {
		return before, after, false
	}
	switch {
	case r.rel == rel && !r.from.Valid:
		return r.before, r.blob, true
	case f.How == storage.Removed && r.from.String == rel:
		return r.before, after, true // the move away, without Moves: its name taken away
	case f.How == storage.Added && r.from.Valid && r.rel == rel:
		return before, r.blob, true // the move here, without Moves: its name made
	}
	return before, after, false
}

// countBlobs: the lines added and deleted from the blob before to the
// blob after (either none: an empty side); -1 and -1 where one is binary.
func countBlobs(ctx context.Context, q querier, before, after sql.NullInt64, rel string) (added, deleted int, err error) {
	var texts [2]string
	for i, b := range []sql.NullInt64{before, after} {
		if !b.Valid {
			continue
		}
		if texts[i], err = diffText(ctx, q, b.Int64, rel); err != nil {
			return 0, 0, err
		}
		if textdiff.Binary(texts[i]) {
			return -1, -1, nil
		}
	}
	added, deleted = textdiff.Count(texts[0], texts[1])
	return added, deleted, nil
}
