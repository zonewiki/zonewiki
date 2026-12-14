//go:build sqlitestore

// The SQLite store's reads: a page by its slug (Read, Stat), the pages of
// a scope by key ranges of entries (Names, List, Texts), their lines that
// match a pattern (Grep), the folders one level down (Folders), and what the store holds whole (Size, Taken).
// Every row is read whole and checked (entryOf): one the store can't read
// is an error, never a page fewer, and a failed query is an error, never
// "not there" or none.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"strings"
	"syscall"
	"time"
	"unicode"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// The SQLite store is a storage.Store, and greps its pages itself.
var (
	_ storage.Store   = (*Store)(nil)
	_ storage.Grepper = (*Store)(nil)
)

// The kinds of entries.kind: storage.Kind's numbers.
const (
	kindPage   = int(storage.KindPage)
	kindUpload = int(storage.KindUpload)
	kindTask   = int(storage.KindTask)
	kindOther  = int(storage.KindOther)
)

// kindOf: what rel is (storage.KindOf): a task file (in a _tasks folder),
// an upload (in an _assets folder), a page (a slug the rules take, and
// ".md"), or other.
func (s *Store) kindOf(rel string) int { return int(storage.KindOf(s.rules, rel)) }

// fold: rel as entries.fold keeps it: each rune as the least of those
// strings.EqualFold takes for it, so two rels EqualFold takes for one
// fold alike.
func fold(rel string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		return least
	}, rel)
}

// entry: a row of entries as the store read it, checked.
type entry struct {
	rel                            string
	stamp, modified, created, size int64
}

// entryCols: the columns entryOf reads, then the blob's id, the id of the
// blobs row found for it (NULL: none, which entryOf refuses), and its bytes
// (or NULL: none asked for, or in chunks); read FROM entryFrom.
const entryCols = "e.rel, e.stamp, e.modified, e.created, e.size, e.blob, b.id"

// entryFrom: the entries with their blobs rows, an entry without one
// kept, for entryOf to refuse.
const entryFrom = " FROM entries e LEFT JOIN blobs b ON b.id = e.blob"

// rowScanner: a row or rows, to be scanned.
type rowScanner interface{ Scan(dest ...any) error }

// scanned: a row of entryCols and the bytes column, as it came.
type scanned struct {
	rel  string
	vals [6]any // stamp, modified, created, size, blob, the blobs row's id
	data any
}

// scanEntry: a row of entryCols and one column of bytes, as it came; its
// numbers are checked by entryOf, once the name is known to be asked for.
func scanEntry(r rowScanner) (scanned, error) {
	var sc scanned
	v := sc.vals[:]
	err := r.Scan(&sc.rel, &v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &sc.data)
	return sc, err
}

// entryOf: the row checked: its stamp a number above 0 (no zero Stamp for
// what is there), its times numbers, its size a number not below 0, its
// blob there.
func entryOf(sc scanned) (entry, error) {
	e := entry{rel: sc.rel}
	if _, ok := sc.vals[5].(int64); !ok {
		return entry{}, fmt.Errorf("sqlitestore: the entry %q names the blob %v, which isn't there", sc.rel, sc.vals[4])
	}
	for i, p := range []*int64{&e.stamp, &e.modified, &e.created, &e.size} {
		n, ok := sc.vals[i].(int64)
		if !ok || n < 0 || i == 0 && n == 0 {
			return entry{}, fmt.Errorf("sqlitestore: the entry %q holds %v (%T) where a number belongs", sc.rel, sc.vals[i], sc.vals[i])
		}
		*p = n
	}
	return e, nil
}

// stampOf: the store's stamp of the counter value n.
func (s *Store) stampOf(n int64) storage.Stamp { return storage.MakeStamp(s.id[0], s.id[1], n) }

// infoOf: what the page entry e of slug says of it.
func (s *Store) infoOf(slug string, e entry) storage.PageInfo {
	return storage.PageInfo{Slug: slug, At: s.stampOf(e.stamp), Modified: time.Unix(0, e.modified), Created: time.Unix(0, e.created), Size: e.size}
}

// querier: the pool of readers, or a transaction.
type querier interface {
	QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// bytesOf: the bytes of the blob of sc's entry e, from data or else its
// chunks; an error where they aren't e.size bytes (missing, cut short).
func bytesOf(ctx context.Context, q querier, sc scanned, e entry) ([]byte, error) {
	var b []byte
	switch d := sc.data.(type) {
	case []byte:
		b = d
	case string:
		b = []byte(d)
	case nil:
		rows, err := q.QueryContext(ctx, "SELECT data FROM chunks WHERE blob = ? ORDER BY n", sc.vals[4])
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var part []byte
			if err := rows.Scan(&part); err != nil {
				return nil, err
			}
			b = append(b, part...)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("sqlitestore: the bytes of %q are a %T", e.rel, d)
	}
	if int64(len(b)) != e.size {
		return nil, fmt.Errorf("sqlitestore: %q holds %d bytes, its entry says %d", e.rel, len(b), e.size)
	}
	return b, nil
}

// page: the page slug's entry, and its text where withText; ErrNotExist
// for a slug the rules refuse and one with no entry (with ENOTDIR where a
// file is on its way: throughAFile).
func (s *Store) page(ctx context.Context, slug string, withText bool) (entry, string, error) {
	if err := ctx.Err(); err != nil {
		return entry{}, "", err
	}
	if !s.rules.PageOK(slug) {
		return entry{}, "", fmt.Errorf("%q: %w", slug, storage.ErrNotExist)
	}
	data := "NULL"
	if withText {
		data = "b.data"
	}
	row := s.read.QueryRowContext(ctx, "SELECT "+entryCols+", "+data+entryFrom+" WHERE e.rel = ?", slug+".md")
	sc, err := scanEntry(row)
	if errors.Is(err, sql.ErrNoRows) {
		return entry{}, "", s.throughAFile(ctx, slug)
	} else if err != nil {
		return entry{}, "", err
	}
	e, err := entryOf(sc)
	if err != nil || !withText {
		return e, "", err
	}
	b, err := bytesOf(ctx, s.read, sc, e)
	return e, pagefiles.Newlines(string(b)), err
}

// throughAFile: the error for the page slug, which no entry has:
// ErrNotExist, and syscall.ENOTDIR beside it where a file is at a folder
// on its way (as the disk answers: no page is there, and none can be
// written); a failed lookup the error.
func (s *Store) throughAFile(ctx context.Context, slug string) error {
	file, err := fileAbove(ctx, s.read, slug)
	if err != nil {
		return err
	} else if file != "" {
		return fmt.Errorf("%q leads through a file, %q: %w: %w", slug, file, storage.ErrNotExist, syscall.ENOTDIR)
	}
	return fmt.Errorf("%q: %w", slug, storage.ErrNotExist)
}

// Read: the page's text, its line ends as "\n", and its stamp.
func (s *Store) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	e, text, err := s.page(ctx, slug, true)
	if err != nil {
		return "", storage.Stamp{}, err
	}
	return text, s.stampOf(e.stamp), nil
}

// Stat: the page without its text.
func (s *Store) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	e, _, err := s.page(ctx, slug, false)
	if err != nil {
		return storage.PageInfo{}, err
	}
	return s.infoOf(slug, e), nil
}

// Names: the slugs of the pages in the scope.
func (s *Store) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	return s.pages(ctx, in, false, func(pi storage.PageInfo, _ string) bool { return see(pi.Slug) })
}

// List: the pages in the scope, each with its stamp, times and size.
func (s *Store) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	return s.pages(ctx, in, false, func(pi storage.PageInfo, _ string) bool { return see(pi) })
}

// Texts: List, each page with its text.
func (s *Store) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	return s.pages(ctx, in, true, see)
}

// Grep: storage.GrepTexts over Texts: Go's regexp (RE2) on each page's
// text, under storage.GrepTimeout; a scope the rules refuse ErrBadScope
// before the pattern is looked at.
func (s *Store) Grep(ctx context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	if err := ask.In.Valid(s.rules, storage.PagesOnly); err != nil {
		return nil, err
	}
	return storage.GrepTexts(ctx, s, ask)
}

// pages: each page of the scope handed to see, with its text where
// withText, until see answers false: a key range of entries for each of
// the scope's prefixes, the rows whose names are pages in the scope read
// and checked. The zero Scope asks nothing; a refused one is ErrBadScope.
func (s *Store) pages(ctx context.Context, in storage.Scope, withText bool, see func(storage.PageInfo, string) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.Empty() {
		return nil
	}
	if err := in.Valid(s.rules, storage.PagesOnly); err != nil {
		return err
	}
	data := "NULL"
	if withText {
		data = "b.data"
	}
	q := "SELECT " + entryCols + ", " + data + entryFrom + " WHERE e.rel LIKE '%.md' AND e.rel >= ?"
	for _, pre := range in.Prefixes() {
		more, err := s.pagesIn(ctx, q, pre, in, withText, see)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// pagesIn: pages for the range of the prefix pre; false where see ended it.
func (s *Store) pagesIn(ctx context.Context, q, pre string, in storage.Scope, withText bool, see func(storage.PageInfo, string) bool) (bool, error) {
	args := []any{pre}
	if pre != "" {
		q += " AND e.rel < ?"
		args = append(args, past(pre))
	}
	rows, err := s.read.QueryContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		sc, err := scanEntry(rows)
		if err != nil {
			return false, err
		}
		slug, ok := strings.CutSuffix(sc.rel, ".md")
		if !ok || !s.rules.PageOK(slug) || !in.Covers(slug) {
			continue
		}
		e, err := entryOf(sc)
		if err != nil {
			return false, err
		}
		var text []byte
		if withText {
			if text, err = bytesOf(ctx, s.read, sc, e); err != nil {
				return false, err
			}
		}
		if !see(s.infoOf(slug, e), pagefiles.Newlines(string(text))) {
			return false, nil
		}
	}
	return true, rows.Err()
}

// past: the least key past every key that begins with the prefix pre
// (which ends in "/": its last byte raised).
func past(pre string) string { return pre[:len(pre)-1] + string(pre[len(pre)-1]+1) }

// Folders: the folders directly in under that hold something, the rules
// held: a seek for each, past the last one's keys; each judged by its
// first entry, read and checked unless it lies in a folder the rules
// refuse (something is there, which no one reads).
func (s *Store) Folders(ctx context.Context, under string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.rules.FolderOK(under) {
		return nil, fmt.Errorf("%w: the folder %q", storage.ErrBadScope, under)
	}
	pre := ""
	if under != "" {
		pre = under + "/"
	}
	var out []string
	from, op := pre, ">="
	for {
		q := "SELECT " + entryCols + ", NULL" + entryFrom + " WHERE e.rel " + op + " ?"
		args := []any{from}
		if pre != "" {
			q += " AND e.rel < ?"
			args = append(args, past(pre))
		}
		sc, err := scanEntry(s.read.QueryRowContext(ctx, q+" ORDER BY e.rel LIMIT 1", args...))
		if errors.Is(err, sql.ErrNoRows) {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		part, below, isFolder := strings.Cut(strings.TrimPrefix(sc.rel, pre), "/")
		if !isFolder {
			from, op = sc.rel, ">"
			continue
		}
		folder := pre + part
		from, op = past(folder+"/"), ">="
		if !s.rules.FolderOK(folder) {
			continue
		}
		if dir := path.Dir(folder + "/" + below); s.rules.FolderOK(dir) {
			if _, err := entryOf(sc); err != nil {
				return nil, err
			}
		}
		out = append(out, folder)
	}
}

// Size: the bytes of every entry; an error where a row's size is no
// number, which a sum would count as 0.
func (s *Store) Size(ctx context.Context) (int64, error) {
	var total, bad int64
	err := s.read.QueryRowContext(ctx, `SELECT coalesce(sum(CASE WHEN typeof(size) = 'integer' AND size >= 0 THEN size END), 0),
		count(*) FILTER (WHERE typeof(size) != 'integer' OR size < 0) FROM entries`).Scan(&total, &bad)
	if err != nil {
		return 0, err
	}
	if bad > 0 {
		return 0, fmt.Errorf("sqlitestore: %d entries whose size is no number: the size can't be told", bad)
	}
	return total, nil
}

// Taken: an entry at rel or below it, in any case: by entries_fold.
func (s *Store) Taken(ctx context.Context, rel string) (bool, error) {
	if !storage.CleanRel(rel) {
		return false, fmt.Errorf("%q: %w", rel, storage.ErrBadName)
	}
	f := fold(rel)
	var taken bool
	err := s.read.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE fold = ? OR fold >= ? AND fold < ?)", f, f+"/", past(f+"/")).Scan(&taken)
	return taken, err
}
