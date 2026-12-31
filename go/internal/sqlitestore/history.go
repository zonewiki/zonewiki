//go:build sqlitestore

// The SQLite store's history (storage.History, B6.4d1): its versions and
// what each changed, as Land writes them into versions and changes; Head,
// Stamp, Log, Change and Changes here, a file as a version had it, what
// was taken away and what is not yet in a version in historyread.go.
// Each question reads in one transaction, so a Land beside it is seen
// whole or not at all. A version is its id (1, 2, …, none left out): one
// whose row is gone below the newest is lost, an error, never "no such
// version".

package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/storage"
)

// logBatch: how many versions Log reads at a time, their files with them.
const logBatch = 256

// versionCols: a version's row as scanVersion reads it, its last column
// whether the version before it is lost.
const versionCols = "v.id, v.at, v.author, v.email, v.message, v.author_at, v.id > 1 AND NOT EXISTS (SELECT 1 FROM versions p WHERE p.id = v.id - 1)"

// versionOf: the id v names, written as the store writes it (a decimal
// number from 1, no sign or leading zero); ok false for anything else.
func versionOf(v storage.Version) (int64, bool) {
	n, err := strconv.ParseInt(string(v), 10, 64)
	return n, err == nil && n > 0 && strconv.FormatInt(n, 10) == string(v)
}

// VersionForm: storage.History's VersionForm: a decimal number from 1, as
// the store writes its versions (versionOf).
func (s *Store) VersionForm(v string) bool {
	_, ok := versionOf(storage.Version(v))
	return ok
}

// timeOf: the time of unix nanoseconds n, in UTC.
func timeOf(n int64) time.Time { return time.Unix(0, n).UTC() }

// versionID: the Version of the id.
func versionID(id int64) storage.Version { return storage.Version(strconv.FormatInt(id, 10)) }

// readTx: a transaction of the readers, one snapshot of the store.
func (s *Store) readTx(ctx context.Context) (*sql.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return s.read.BeginTx(ctx, nil)
}

// known: the id of v, a version the store has; ErrNoVersion for one it
// never made, an error for one it made and lost.
func known(ctx context.Context, q querier, v storage.Version) (int64, error) {
	id, ok := versionOf(v)
	if !ok {
		return 0, fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
	}
	var there int
	var newest sql.NullInt64
	err := q.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM versions WHERE id = ?), (SELECT max(id) FROM versions)", id).Scan(&there, &newest)
	switch {
	case err != nil:
		return 0, err
	case there == 1:
		return id, nil
	case newest.Valid && id < newest.Int64:
		return 0, fmt.Errorf("sqlitestore: the version %d is lost", id)
	}
	return 0, fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
}

// scanVersion: a version's row (versionCols), its Files not read; an
// error where the version before it is lost.
func scanVersion(r rowScanner) (storage.Change, error) {
	var id, at int64
	var c storage.Change
	var authorAt sql.NullString
	var lost bool
	if err := r.Scan(&id, &at, &c.Author, &c.Email, &c.Message, &authorAt, &lost); err != nil {
		return storage.Change{}, err
	}
	if lost {
		return storage.Change{}, fmt.Errorf("sqlitestore: the version before %d is lost", id)
	}
	c.ID, c.At = versionID(id), timeOf(at)
	c.AuthorAt = c.At
	if authorAt.Valid {
		t, err := time.Parse(time.RFC3339Nano, authorAt.String)
		if err != nil {
			return storage.Change{}, fmt.Errorf("sqlitestore: the version %d's author's time: %w", id, err)
		}
		c.AuthorAt = t
	}
	if id > 1 {
		c.Parents = []storage.Version{versionID(id - 1)}
	}
	return c, nil
}

// idsJSON: ids as a JSON array, which a query takes apart (json_each).
func idsJSON(ids []int64) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

// filesOf: the files each of the versions ids changed, by id, sorted by
// rel; a move as Moved with From where moves, else a Removed and an Added.
func filesOf(ctx context.Context, q querier, ids []int64, moves bool) (map[int64][]storage.FileChange, error) {
	rows, err := q.QueryContext(ctx, "SELECT version, rel, how, from_rel FROM changes WHERE version IN (SELECT value FROM json_each(?)) ORDER BY version, rel", idsJSON(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]storage.FileChange{}
	for rows.Next() {
		var id int64
		var rel string
		var how int
		var from sql.NullString
		if err := rows.Scan(&id, &rel, &how, &from); err != nil {
			return nil, err
		}
		fs, err := fileChanges(rel, how, from, moves)
		if err != nil {
			return nil, fmt.Errorf("sqlitestore: the version %d: %w", id, err)
		}
		out[id] = append(out[id], fs...)
	}
	return out, rows.Err()
}

// fileChanges: a row of changes as the files it says changed.
func fileChanges(rel string, how int, from sql.NullString, moves bool) ([]storage.FileChange, error) {
	switch {
	case how == howAdded:
		return []storage.FileChange{{Rel: rel, How: storage.Added}}, nil
	case how == howChanged:
		return []storage.FileChange{{Rel: rel, How: storage.Changed}}, nil
	case how == howRemoved:
		return []storage.FileChange{{Rel: rel, How: storage.Removed}}, nil
	case how == howMoved && from.Valid && moves:
		return []storage.FileChange{{Rel: rel, How: storage.Moved, From: from.String}}, nil
	case how == howMoved && from.Valid:
		return []storage.FileChange{{Rel: from.String, How: storage.Removed}, {Rel: rel, How: storage.Added}}, nil
	}
	return nil, fmt.Errorf("the change of %q says how %d (from %v), no change there is", rel, how, from)
}

// Head: storage.History's Head: the newest version.
func (s *Store) Head(ctx context.Context) (storage.Version, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var id sql.NullInt64
	if err := s.read.QueryRowContext(ctx, "SELECT max(id) FROM versions").Scan(&id); err != nil || !id.Valid {
		return "", err
	}
	return versionID(id.Int64), nil
}

// Stamp: storage.History's Stamp: the counter every write and removal
// raises and the newest version, in one stamp with the store's id.
func (s *Store) Stamp(ctx context.Context) (storage.Stamp, error) {
	if err := ctx.Err(); err != nil {
		return storage.Stamp{}, err
	}
	var n, head int64
	err := s.read.QueryRowContext(ctx, "SELECT (SELECT value FROM meta WHERE key = 'stamp'), (SELECT coalesce(max(id), 0) FROM versions)").Scan(&n, &head)
	if err != nil {
		return storage.Stamp{}, err
	}
	return storage.MakeStamp(s.id[0]^s.id[1], head, n), nil
}

// Change: storage.History's Change (the short form is the version).
func (s *Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	tx, err := s.readTx(ctx)
	if err != nil {
		return storage.Change{}, err
	}
	defer tx.Rollback()
	id, err := known(ctx, tx, v)
	if err != nil {
		return storage.Change{}, err
	}
	cs, err := versionsOf(ctx, tx, []int64{id}, true)
	if err == nil && len(cs) != 1 {
		err = fmt.Errorf("sqlitestore: the version %d is lost", id)
	}
	if err != nil {
		return storage.Change{}, err
	}
	return cs[0], nil
}

// Changes: storage.History's Changes, the versions and their files read
// by one query each, however many ids.
func (s *Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	var want []int64
	asked := map[int64]bool{}
	for _, v := range ids {
		if id, ok := versionOf(v); ok && !asked[id] {
			asked[id] = true
			want = append(want, id)
		}
	}
	tx, err := s.readTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	cs, err := versionsOf(ctx, tx, want, ask.Moves)
	if err != nil {
		return err
	}
	for _, c := range cs {
		if !see(c) {
			return nil
		}
	}
	return ctx.Err()
}

// versionsOf: the versions ids the store has, in their order, their Files
// filled; an error where one of them is lost (below the newest).
func versionsOf(ctx context.Context, q querier, ids []int64, moves bool) ([]storage.Change, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var newest sql.NullInt64
	if err := q.QueryRowContext(ctx, "SELECT max(id) FROM versions").Scan(&newest); err != nil {
		return nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT "+versionCols+" FROM versions v WHERE v.id IN (SELECT value FROM json_each(?))", idsJSON(ids))
	if err != nil {
		return nil, err
	}
	got := map[int64]storage.Change{}
	for rows.Next() {
		c, err := scanVersion(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		id, _ := versionOf(c.ID)
		got[id] = c
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	files, err := filesOf(ctx, q, ids, moves)
	if err != nil {
		return nil, err
	}
	var out []storage.Change
	for _, id := range ids {
		c, ok := got[id]
		if !ok && id < newest.Int64 {
			return nil, fmt.Errorf("sqlitestore: the version %d is lost", id)
		} else if ok {
			c.Files = files[id]
			out = append(out, c)
		}
	}
	return out, nil
}

// askOK: nil where a history question about the file rel, or with rel ""
// the scope in, may be read; else an error that is storage.ErrBadScope.
func (s *Store) askOK(rel string, in storage.Scope) error {
	if rel != "" && !s.rules.CleanRel(rel) {
		return fmt.Errorf("%w: the file %q", storage.ErrBadScope, rel)
	} else if rel == "" {
		return in.Valid(s.rules, storage.AnyFile)
	}
	return nil
}

// Log: storage.History's Log, the versions ask picks read logBatch at a
// time, newest first, in one transaction; Lines counted for a file's
// log alone (countLines; errors.ErrUnsupported for a part's).
func (s *Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if ask.Rel == "" && ask.In.Empty() {
		return ctx.Err()
	}
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return err
	}
	if ask.Lines && ask.Rel == "" {
		return fmt.Errorf("sqlitestore: lines counted of a part, not a file: %w", errors.ErrUnsupported)
	}
	tx, err := s.readTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	l, err := logQuery(ctx, tx, ask)
	if err != nil {
		return err
	}
	return l.walk(ctx, tx, see)
}

// logRun: one Log's walk: its query's conditions and their arguments,
// and whether it reads the versions' files (asked, or to pick by a part
// of the wiki).
type logRun struct {
	ask   storage.LogAsk
	where []string
	args  []any
	pick  bool // the versions are picked by their files (In, not Whole())
	in    storage.Scope
	files bool
}

// logQuery: the run of ask: its range (After, Upto, Before; ErrNoVersion
// where one of them is unknown, or After not before Upto), its author,
// time, file, and for a part of the wiki the versions that changed a rel
// in a range of it (logPrefilter), which Covers then decides; of the
// whole wiki all but the blank ones (blankVersion).
func logQuery(ctx context.Context, q querier, ask storage.LogAsk) (*logRun, error) {
	l := &logRun{ask: ask, in: ask.In}
	var ids [3]int64 // After, Upto, Before; 0: not asked
	for i, v := range []storage.Version{ask.After, ask.Upto, ask.Before} {
		if v == "" {
			continue
		}
		id, err := known(ctx, q, v)
		if err != nil {
			return nil, err
		}
		ids[i] = id
		l.where, l.args = append(l.where, [3]string{"v.id > ?", "v.id <= ?", "v.id < ?"}[i]), append(l.args, id)
	}
	if ids[0] > 0 && ids[1] > 0 && ids[0] > ids[1] {
		return nil, fmt.Errorf("%s is not in %s's line: %w", ask.After, ask.Upto, storage.ErrNoVersion)
	}
	if !ask.Since.IsZero() {
		l.where, l.args = append(l.where, "v.at >= ?"), append(l.args, ask.Since.UnixNano())
	}
	if ask.Author != "" { // wrote or co-wrote: a message that only quotes their name and address counts too, in any case (ASCII), as on git
		l.where = append(l.where, "(v.author = ? OR instr(lower(v.message), lower(?)) > 0)")
		l.args = append(l.args, ask.Author, ask.Author+" <"+ask.Author+"@zone>")
	}
	switch {
	case ask.Rel != "":
		l.where = append(l.where, "v.id IN (SELECT version FROM changes WHERE rel = ? UNION SELECT version FROM changes WHERE from_rel = ?)")
		l.args = append(l.args, ask.Rel, ask.Rel)
	case !reflect.DeepEqual(ask.In, storage.Whole()): // Whole() alone, nothing left out
		l.pick = true
		if ask.Fold {
			l.in = ask.In.Folded()
		}
		l.logPrefilter()
	default: // the whole wiki, but for the versions a space deleted for good left blank
		l.where = append(l.where, "NOT ("+blankVersion+")")
	}
	l.files = ask.Files || ask.Lines || l.pick
	return l, nil
}

// logPrefilter: for a part of the wiki asked, the versions that changed a
// rel, or moved one away, in a range of its prefixes (a scan of all
// versions with a file where a prefix is "" or the case is folded).
func (l *logRun) logPrefilter() {
	var ors []string
	for _, pre := range l.ask.In.Prefixes() {
		if pre == "" || l.ask.Fold {
			ors = nil
			break
		}
		ors = append(ors, "c.rel >= ? AND c.rel < ? OR c.from_rel >= ? AND c.from_rel < ?")
		l.args = append(l.args, pre, past(pre), pre, past(pre))
	}
	cond := "EXISTS (SELECT 1 FROM changes c WHERE c.version = v.id"
	if len(ors) > 0 {
		cond += " AND (" + strings.Join(ors, " OR ") + ")"
	}
	l.where = append(l.where, cond+")")
}

// walk: the run's versions, newest first, logBatch at a time (the files
// of each batch by one query), handed to see until it answers false or
// Max are handed; the context's end an error, though some were handed.
func (l *logRun) walk(ctx context.Context, q querier, see func(storage.Change) bool) error {
	next, handed := int64(math.MaxInt64), 0
	for {
		limit := logBatch
		if l.ask.Max > 0 && !l.pick { // every version read is handed
			limit = min(limit, l.ask.Max-handed)
		}
		batch, err := l.batch(ctx, q, next, limit)
		if err != nil || len(batch) == 0 {
			return err
		}
		for _, c := range batch {
			if l.pick && !l.covers(c.Files) {
				continue
			}
			if err := l.filesAsked(ctx, q, &c); err != nil {
				return err
			}
			handed++
			if !see(c) || l.ask.Max > 0 && handed >= l.ask.Max {
				return nil
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		next, _ = versionOf(batch[len(batch)-1].ID)
	}
}

// filesAsked: c's files as the run's ask wants them: none unless Files
// or Lines, a file's lines counted for Lines.
func (l *logRun) filesAsked(ctx context.Context, q querier, c *storage.Change) error {
	if !l.ask.Files && !l.ask.Lines {
		c.Files = nil
	}
	if !l.ask.Lines {
		return nil
	}
	return countLines(ctx, q, c, l.ask.Rel)
}

// batch: the run's next limit versions below the id next, newest first,
// their files read where the run reads them.
func (l *logRun) batch(ctx context.Context, q querier, next int64, limit int) ([]storage.Change, error) {
	where := append([]string{"v.id < ?"}, l.where...)
	args := append([]any{next}, l.args...)
	rows, err := q.QueryContext(ctx, "SELECT "+versionCols+" FROM versions v WHERE "+strings.Join(where, " AND ")+" ORDER BY v.id DESC LIMIT "+strconv.Itoa(limit), args...)
	if err != nil {
		return nil, err
	}
	var out []storage.Change
	var ids []int64
	for rows.Next() {
		c, err := scanVersion(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		id, _ := versionOf(c.ID)
		out, ids = append(out, c), append(ids, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil || !l.files || len(out) == 0 {
		return out, err
	}
	files, err := filesOf(ctx, q, ids, l.ask.Moves)
	for i := range out {
		out[i].Files = files[ids[i]]
	}
	return out, err
}

// covers: one of files lies in the run's part of the wiki (its rel, or
// where it moved from); folded, a file at a folder's own name counts as
// in the folder.
func (l *logRun) covers(files []storage.FileChange) bool {
	in := func(rel string) bool {
		if l.ask.Fold {
			rel = storage.FoldRel(rel)
		}
		return rel != "" && (l.in.Covers(rel) || l.ask.Fold && l.in.Covers(rel+"/"))
	}
	for _, f := range files {
		if in(f.Rel) || in(f.From) {
			return true
		}
	}
	return false
}
