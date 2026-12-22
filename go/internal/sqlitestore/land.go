//go:build sqlitestore

// Land in the SQLite store: one transaction (BEGIN IMMEDIATE on the one
// writer) that checks each Expect, places the writes in their order (a
// MayFail one under a savepoint of its own), and unless a draft makes the
// version of what changed, Also's rels taken in as they are; all of it or
// nothing. The hook is called after the commit, before the writer is
// given up, so versions are told in their order.

package sqlitestore

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/storage"

	"modernc.org/sqlite"
)

// errTxGone: a MayFail write's failure took its savepoint with it: SQLite
// ended the whole transaction (a disk full, an I/O error, no memory), so
// the writes after it would each commit on their own; the Landing fails
// whole, with the write's own error first.
var errTxGone = errors.New("the transaction ended with it")

// chunkSize: the most bytes a blob keeps in its row; a larger one is kept
// in chunks of it.
const chunkSize = 1 << 20

// The changes' how.
const (
	howAdded   = 1
	howChanged = 2
	howRemoved = 3
	howMoved   = 4
)

// Land: the Landing in one transaction; storage.Lander says what it
// promises. l.Placing is called once its writes are in the transaction,
// before the COMMIT, and the func it returns once the COMMIT returned or
// failed, so a reader it keeps out never reads one file before the
// COMMIT and another after it; a Landing refused before (its names, an
// Expect, ErrBusy, a failed insert: rolled back) calls neither.
func (s *Store) Land(ctx context.Context, l storage.Landing) (storage.Landed, error) {
	if err := s.landable(l); err != nil {
		return storage.Landed{}, err
	}
	conn, err := s.write.Conn(ctx)
	if err != nil {
		return storage.Landed{}, busyOr(err)
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return storage.Landed{}, busyOr(err)
	}
	defer tx.Rollback()
	d, err := s.landIn(ctx, tx, l)
	if err != nil {
		return storage.Landed{}, busyOr(err)
	}
	if err := commitPlacing(tx, l); err != nil {
		return storage.Landed{}, err
	}
	if d.Version != "" && s.hooks.Landed != nil {
		s.hooks.Landed(l, d)
	}
	return d, nil
}

// commitPlacing: tx committed between l's Placing and the func it
// returned (called once the COMMIT returned or failed, also where it
// panics).
func commitPlacing(tx *sql.Tx, l storage.Landing) error {
	if l.Placing != nil {
		if placed := l.Placing(); placed != nil {
			defer placed()
		}
	}
	return tx.Commit()
}

// busyOr: err as ErrBusy where SQLite was busy or locked (another's
// write), else as it is.
func busyOr(err error) error {
	var e *sqlite.Error
	if errors.As(err, &e) && (e.Code()&0xff == 5 || e.Code()&0xff == 6) { // SQLITE_BUSY, SQLITE_LOCKED
		return fmt.Errorf("%w: %v", storage.ErrBusy, err)
	}
	return err
}

// writable: rel is a name a Landing may write: clean, and a page's or a
// file's the rules take.
func (s *Store) writable(rel string) bool {
	slug, page := strings.CutSuffix(rel, ".md")
	return s.rules.CleanRel(rel) && (page && s.rules.PageOK(slug) || s.rules.File != nil && s.rules.File(rel))
}

// named: w's names are ones a Landing may name: a removal's Rel clean
// (it may name what the rules refuse: storage.Write.Removes), else its
// Rel and From writable.
func (s *Store) named(w storage.Write) bool {
	if w.Removes() {
		return s.rules.CleanRel(w.Rel)
	}
	return s.writable(w.Rel) && (w.From == "" || s.writable(w.From))
}

// landable: nil where every name of l is writable (a removal's and its
// Expect's: clean, storage.Write.Removes), named once in a segment and under
// no file written with it (else ErrBadName: storage.NamedTwice,
// storage.LeadsThroughAWrite) and a draft only puts texts (a removal or
// a move unversioned has no row), and a space's move moves that space
// alone (spaceMovable).
func (s *Store) landable(l storage.Landing) error {
	if err := storage.NamedTwice(l.Writes); err != nil {
		return err
	}
	if err := storage.LeadsThroughAWrite(l.Writes); err != nil {
		return err
	}
	if err := s.alsoable(l); err != nil {
		return err
	}
	if err := spaceMovable(l); err != nil {
		return err
	}
	removed := map[string]bool{}
	for _, w := range l.Writes {
		if !s.named(w) {
			return fmt.Errorf("%q from %q: %w", w.Rel, w.From, storage.ErrBadName)
		}
		removed[w.Rel] = w.Removes()
		if l.Draft && (w.Text == nil || w.From != "") {
			return fmt.Errorf("sqlitestore: a draft puts texts only, not the removal, move or body of %q", w.Rel)
		}
		if err := storage.BodyRule(w, l.Draft); err != nil {
			return fmt.Errorf("sqlitestore: %w", err)
		}
	}
	for _, e := range l.Expect {
		if !s.writable(e.Rel) && !removed[e.Rel] {
			return fmt.Errorf("%q: %w", e.Rel, storage.ErrBadName)
		}
	}
	return nil
}

// alsoable: nil where l's Also rels are clean and l no draft (a draft
// takes nothing in); else why l is refused.
func (s *Store) alsoable(l storage.Landing) error {
	if l.Draft && len(l.Also) > 0 {
		return errors.New("sqlitestore: a draft with rels already in place (Also): refused, nothing written")
	}
	for _, rel := range l.Also {
		if !s.rules.CleanRel(rel) {
			return fmt.Errorf("%q (Also): %w", rel, storage.ErrBadName)
		}
	}
	return nil
}

// landing: what landIn keeps while it places the writes.
type landing struct {
	tx      *sql.Tx
	l       storage.Landing
	next    int64                    // the counter's last value
	now     int64                    // unix nanoseconds
	before  map[string]sql.NullInt64 // each rel touched: its landed blob before the Landing
	touched []string                 // in their first touch's order
	movedTo map[string]string        // a move's Rel: what it took along (cameFrom), until Rel is removed or moved away
}

// landIn: the Landing in tx.
func (s *Store) landIn(ctx context.Context, tx *sql.Tx, l storage.Landing) (storage.Landed, error) {
	ld := &landing{tx: tx, l: l, now: time.Now().UnixNano(), before: map[string]sql.NullInt64{}, movedTo: map[string]string{}}
	if err := tx.QueryRowContext(ctx, "SELECT value FROM meta WHERE key = 'stamp'").Scan(&ld.next); err != nil {
		return storage.Landed{}, err
	}
	if err := s.expect(ctx, tx, l.Expect); err != nil {
		return storage.Landed{}, err
	}
	var parent sql.NullInt64
	if err := tx.QueryRowContext(ctx, "SELECT max(id) FROM versions").Scan(&parent); err != nil {
		return storage.Landed{}, err
	}
	d := storage.Landed{Tells: !l.Quiet, At: map[string]storage.Stamp{}}
	if parent.Valid {
		d.Parent = storage.Version(strconv.FormatInt(parent.Int64, 10))
	}
	written := map[string]bool{}
	for i, w := range l.Writes {
		if err := s.landOne(ctx, ld, w, &d); err != nil {
			if !w.MayFail || errors.Is(err, errTxGone) {
				return storage.Landed{}, fmt.Errorf("sqlitestore: write %d, %q: %w", i, w.Rel, err)
			}
			d.Failed = append(d.Failed, storage.WriteErr{Rel: w.Rel, Err: err})
			continue
		}
		if !written[w.Rel] { // a rel in two segments (storage.Write.Durable) once
			written[w.Rel] = true
			d.Written = append(d.Written, w.Rel)
		}
	}
	if _, err := tx.ExecContext(ctx, "UPDATE meta SET value = ? WHERE key = 'stamp'", ld.next); err != nil {
		return storage.Landed{}, err
	}
	if l.Draft {
		return d, nil
	}
	if err := s.also(ctx, ld); err != nil {
		return storage.Landed{}, err
	}
	if err := ld.leftBehind(ctx); err != nil {
		return storage.Landed{}, err
	}
	return d, s.version(ctx, ld, &d)
}

// also: the Landing's Also rels the writes didn't touch, touched as they
// are (a draft's text, a hand edit), so the version takes them in and
// marks them landed; one with no entry adds nothing.
func (s *Store) also(ctx context.Context, ld *landing) error {
	for _, rel := range ld.l.Also {
		if ld.seen(rel) {
			continue
		}
		var landed sql.NullInt64
		err := ld.tx.QueryRowContext(ctx, "SELECT landed FROM entries WHERE rel = ?", rel).Scan(&landed)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		} else if err != nil {
			return err
		}
		ld.before[rel] = landed
		ld.touched = append(ld.touched, rel)
	}
	return nil
}

// expect: ErrChanged where an Expect doesn't hold: a rel there that
// should not be, or not there, or at another stamp.
func (s *Store) expect(ctx context.Context, tx *sql.Tx, es []storage.Expect) error {
	for _, e := range es {
		var n any
		err := tx.QueryRowContext(ctx, "SELECT stamp FROM entries WHERE rel = ?", e.Rel).Scan(&n)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		there := err == nil
		stamp, ok := n.(int64)
		if there && (!ok || stamp <= 0) {
			return fmt.Errorf("sqlitestore: the entry %q holds %v where its stamp belongs", e.Rel, n)
		}
		if there != !e.At.IsZero() || there && s.stampOf(stamp) != e.At {
			return fmt.Errorf("%q: %w", e.Rel, storage.ErrChanged)
		}
	}
	return nil
}

// landOne: one write, under a savepoint where it may fail, so a failure
// takes back what it did and the rest goes on.
func (s *Store) landOne(ctx context.Context, ld *landing, w storage.Write, d *storage.Landed) error {
	if w.MayFail {
		if _, err := ld.tx.ExecContext(ctx, "SAVEPOINT write"); err != nil {
			return errors.Join(err, errTxGone)
		}
	}
	at, err := s.place(ctx, ld, w)
	if w.MayFail && err != nil {
		if _, serr := ld.tx.ExecContext(ctx, "ROLLBACK TO write"); serr != nil {
			return errors.Join(err, errTxGone, serr)
		}
	}
	if w.MayFail {
		if _, serr := ld.tx.ExecContext(ctx, "RELEASE write"); serr != nil {
			return errors.Join(err, errTxGone, serr)
		}
	}
	if err != nil {
		return err
	}
	if w.From != "" {
		delete(ld.movedTo, w.From) // moved away: a new file there is no move's
	} else if !w.Puts() {
		delete(ld.movedTo, w.Rel) // removed: no move's any more
	}
	delete(d.At, w.From)
	if delete(d.At, w.Rel); !at.IsZero() {
		d.At[w.Rel] = at
	}
	for _, rel := range []string{w.Rel, w.From} {
		if rel != "" && !ld.seen(rel) {
			ld.touched = append(ld.touched, rel)
		}
	}
	return nil
}

// seen: rel is one of the rels touched.
func (ld *landing) seen(rel string) bool {
	for _, t := range ld.touched {
		if t == rel {
			return true
		}
	}
	return false
}

// place: the write w in place; the new stamp of w.Rel (zero for a
// removal).
func (s *Store) place(ctx context.Context, ld *landing, w storage.Write) (storage.Stamp, error) {
	for _, rel := range []string{w.Rel, w.From} {
		if _, ok := ld.before[rel]; rel != "" && !ok {
			var landed sql.NullInt64
			err := ld.tx.QueryRowContext(ctx, "SELECT landed FROM entries WHERE rel = ?", rel).Scan(&landed)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return storage.Stamp{}, err
			}
			ld.before[rel] = landed
		}
	}
	switch {
	case w.From != "":
		return s.move(ctx, ld, w)
	case !w.Puts():
		res, err := ld.tx.ExecContext(ctx, "DELETE FROM entries WHERE rel = ?", w.Rel)
		if err != nil {
			return storage.Stamp{}, err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return storage.Stamp{}, errors.Join(err, fmt.Errorf("%q: %w", w.Rel, storage.ErrNotExist))
		}
		ld.next++ // the history's stamp moves: a draft never landed, gone, makes no version
		return storage.Stamp{}, nil
	}
	if err := clashes(ctx, ld.tx, w.Rel); err != nil {
		return storage.Stamp{}, err
	}
	blob, size, err := putWrite(ctx, ld.tx, w)
	if err != nil {
		return storage.Stamp{}, err
	}
	var writer any
	if ld.l.Draft {
		if writer, err = draftWriters(ctx, ld.tx, w.Rel, ld.l.User); err != nil {
			return storage.Stamp{}, err
		}
	}
	ld.next++
	_, err = ld.tx.ExecContext(ctx, `INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size, writer) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (rel) DO UPDATE SET kind = excluded.kind, blob = excluded.blob, stamp = excluded.stamp, modified = excluded.modified, size = excluded.size, writer = excluded.writer`,
		w.Rel, fold(w.Rel), s.kindOf(w.Rel), blob, ld.next, ld.now, ld.now, size, writer)
	return s.stampOf(ld.next), err
}

// draftWriters: the writer column of rel once user's draft is placed
// there in tx: the row's writers joined by user (storage.JoinWriters),
// newline-joined, the last last; "" where none (Zonewiki's own draft
// onto none). A name never holds a newline (place.UserNameRE), so a
// stored single name, as the store wrote before, reads as a set of one.
func draftWriters(ctx context.Context, tx *sql.Tx, rel, user string) (string, error) {
	var column sql.NullString
	err := tx.QueryRowContext(ctx, "SELECT writer FROM entries WHERE rel = ?", rel).Scan(&column)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	return strings.Join(storage.JoinWriters(writersOf(column), user), "\n"), nil
}

// writersOf: the writers a writer column holds (draftWriters); none for
// NULL or "".
func writersOf(column sql.NullString) []string {
	if column.String == "" {
		return nil
	}
	return strings.Split(column.String, "\n")
}

// move: w.From's entry to w.Rel, with w.Text where given; an error where
// From isn't there or Rel is (a move takes nothing's place).
func (s *Store) move(ctx context.Context, ld *landing, w storage.Write) (storage.Stamp, error) {
	var blob, created, size int64
	err := ld.tx.QueryRowContext(ctx, "SELECT blob, created, size FROM entries WHERE rel = ?", w.From).Scan(&blob, &created, &size)
	if errors.Is(err, sql.ErrNoRows) {
		return storage.Stamp{}, fmt.Errorf("%q: %w", w.From, storage.ErrNotExist)
	} else if err != nil {
		return storage.Stamp{}, err
	}
	var there bool
	if err := ld.tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE rel = ?)", w.Rel).Scan(&there); err != nil {
		return storage.Stamp{}, err
	} else if there {
		return storage.Stamp{}, fmt.Errorf("%q: %w", w.Rel, fs.ErrExist)
	}
	if err := clashes(ctx, ld.tx, w.Rel); err != nil {
		return storage.Stamp{}, err
	}
	if w.Text != nil {
		if blob, size, err = putBlob(ctx, ld.tx, []byte(*w.Text)); err != nil {
			return storage.Stamp{}, err
		}
	}
	ld.next++
	if _, err := ld.tx.ExecContext(ctx, "INSERT INTO entries (rel, fold, kind, blob, stamp, modified, created, size) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		w.Rel, fold(w.Rel), s.kindOf(w.Rel), blob, ld.next, ld.now, created, size); err != nil {
		return storage.Stamp{}, err
	}
	if _, err := ld.tx.ExecContext(ctx, "DELETE FROM entries WHERE rel = ?", w.From); err != nil {
		return storage.Stamp{}, err
	}
	ld.movedTo[w.Rel] = ld.cameFrom(w.From)
	return s.stampOf(ld.next), nil
}

// clashes: an error where a file at rel can't be: a file holds a folder
// on its way (ErrBadName, as the git store's "through a file"), or rel is
// a folder holding entries (fs.ErrExist: a file never takes a folder's
// place), as the entries are now in the transaction.
func clashes(ctx context.Context, tx *sql.Tx, rel string) error {
	if file, err := fileAbove(ctx, tx, rel); err != nil {
		return err
	} else if file != "" {
		return fmt.Errorf("%q leads through a file, %q: %w", rel, file, storage.ErrBadName)
	}
	var folder bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE rel >= ? AND rel < ?)", rel+"/", past(rel+"/")).Scan(&folder); err != nil {
		return err
	} else if folder {
		return fmt.Errorf("%q is a folder: %w", rel, fs.ErrExist)
	}
	return nil
}

// fileAbove: the entry (a file) at a folder on rel's way, by one lookup
// of the key of each; "" where none is. A failed lookup is the error,
// never "nothing in the way".
func fileAbove(ctx context.Context, q querier, rel string) (string, error) {
	var above []any
	for i := range len(rel) {
		if rel[i] == '/' {
			above = append(above, rel[:i])
		}
	}
	if len(above) == 0 {
		return "", nil
	}
	var file string
	err := q.QueryRowContext(ctx, "SELECT rel FROM entries WHERE rel IN (?"+strings.Repeat(", ?", len(above)-1)+") LIMIT 1", above...).Scan(&file)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return file, err
}

// putWrite: the blob of w's Text or Body (putBody); its id and size.
func putWrite(ctx context.Context, tx *sql.Tx, w storage.Write) (int64, int64, error) {
	if w.Body == nil {
		return putBlob(ctx, tx, []byte(*w.Text))
	}
	if w.Size <= chunkSize {
		var b bytes.Buffer
		if err := storage.WriteBody(w, &b); err != nil {
			return 0, 0, err
		}
		return putBlob(ctx, tx, b.Bytes())
	}
	return putBody(ctx, tx, w)
}

// putBody: the blob of w's Body, larger than a chunk: its chunks written
// as they come (no whole copy held), under a sha256 of its own until the
// last, then the blob already holding the same bytes taken in its place
// where there is one; its id and size.
func putBody(ctx context.Context, tx *sql.Tx, w storage.Write) (int64, int64, error) {
	pending := make([]byte, sha256.Size+1) // longer than any sha256: never another blob's
	if _, err := rand.Read(pending); err != nil {
		return 0, 0, err
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO blobs (sha256, size, data) VALUES (?, ?, NULL)", pending, w.Size)
	if err != nil {
		return 0, 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, 0, err
	}
	c := &chunker{ctx: ctx, tx: tx, blob: id, sum: sha256.New()}
	if err := storage.WriteBody(w, c); err != nil {
		return 0, 0, err
	}
	if err := c.flush(); err != nil {
		return 0, 0, err
	}
	sum := c.sum.Sum(nil)
	var had int64
	err = tx.QueryRowContext(ctx, "SELECT id FROM blobs WHERE sha256 = ?", sum).Scan(&had)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		_, err = tx.ExecContext(ctx, "UPDATE blobs SET sha256 = ? WHERE id = ?", sum, id)
		return id, w.Size, err
	case err != nil:
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM chunks WHERE blob = ?", id); err != nil {
		return 0, 0, err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM blobs WHERE id = ?", id)
	return had, w.Size, err
}

// chunker: putBody's writer: the bytes in chunks of chunkSize, each a row
// of chunks once full, and their sha256.
type chunker struct {
	ctx  context.Context
	tx   *sql.Tx
	blob int64
	n    int
	buf  []byte
	sum  hash.Hash
}

// Write: b added to the sum and to the chunk held, each chunk that fills
// written as its row; an error where a row can't be, with the bytes
// taken so far.
func (c *chunker) Write(b []byte) (int, error) {
	c.sum.Write(b)
	for left := b; len(left) > 0; {
		take := min(len(left), chunkSize-len(c.buf))
		c.buf, left = append(c.buf, left[:take]...), left[take:]
		if len(c.buf) == chunkSize {
			if err := c.flush(); err != nil {
				return len(b) - len(left), err
			}
		}
	}
	return len(b), nil
}

// flush: the bytes held as the next chunk, none where none are held.
func (c *chunker) flush() error {
	if len(c.buf) == 0 {
		return nil
	}
	_, err := c.tx.ExecContext(c.ctx, "INSERT INTO chunks (blob, n, data) VALUES (?, ?, ?)", c.blob, c.n, c.buf)
	c.n, c.buf = c.n+1, c.buf[:0]
	return err
}

// putBlob: the blob of b, added where no blob holds the same bytes; its
// id and size.
func putBlob(ctx context.Context, tx *sql.Tx, b []byte) (int64, int64, error) {
	sum := sha256.Sum256(b)
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM blobs WHERE sha256 = ?", sum[:]).Scan(&id)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return id, int64(len(b)), err
	}
	var data any = b
	if len(b) > chunkSize {
		data = nil
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO blobs (sha256, size, data) VALUES (?, ?, ?)", sum[:], len(b), data)
	if err == nil {
		id, err = res.LastInsertId()
	}
	for n := 0; err == nil && data == nil && n*chunkSize < len(b); n++ {
		_, err = tx.ExecContext(ctx, "INSERT INTO chunks (blob, n, data) VALUES (?, ?, ?)", id, n, b[n*chunkSize:min(len(b), (n+1)*chunkSize)])
	}
	return id, int64(len(b)), err
}

// change: a row of changes.
type change struct {
	rel           string
	how           int
	after, before sql.NullInt64
	from          any
}

// version: the version of what the Landing changed against the last one
// (each touched rel's landed blob before and its blob now), its entries
// marked landed; none where nothing changed, but for a space's move,
// whose boundary is a row of the version's.
func (s *Store) version(ctx context.Context, ld *landing, d *storage.Landed) error {
	after := map[string]sql.NullInt64{}
	for _, rel := range ld.touched {
		var blob sql.NullInt64
		err := ld.tx.QueryRowContext(ctx, "SELECT blob FROM entries WHERE rel = ?", rel).Scan(&blob)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if blob.Valid {
			if _, err := ld.tx.ExecContext(ctx, "UPDATE entries SET landed = blob, writer = NULL WHERE rel = ?", rel); err != nil {
				return err
			}
		}
		after[rel] = blob
	}
	var changes []change
	for _, rel := range ld.touched {
		if after[rel] == ld.before[rel] {
			continue
		}
		d.Changed = append(d.Changed, rel)
		if c, ok := s.changeOf(ld, rel, after); ok {
			changes = append(changes, c)
		}
	}
	if len(changes) == 0 && ld.l.SpaceMove == nil {
		return nil
	}
	res, err := ld.tx.ExecContext(ctx, "INSERT INTO versions (at, author, email, message) VALUES (?, ?, ?, ?)", ld.now, ld.l.User, ld.l.Email, ld.l.Message)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	for _, c := range changes {
		if err != nil {
			return err
		}
		_, err = ld.tx.ExecContext(ctx, "INSERT INTO changes (version, rel, how, blob, before, from_rel) VALUES (?, ?, ?, ?, ?, ?)",
			id, c.rel, c.how, c.after, c.before, c.from)
	}
	if err != nil {
		return err
	}
	d.Version = storage.Version(strconv.FormatInt(id, 10))
	return ld.boundary(ctx, id)
}

// changeOf: the change of rel, which changed (after: each touched rel's
// blob now): moved (from a rel of the last version, through the
// Landing's moves: origin, gone after it), added, removed or changed;
// none for a rel a move took away, whose move's row says it. A swap (a
// to t, b to a, t to b, across barriers) leaves both names there: each
// is changed, as git finds it (no rename where both names stay); so is
// a move from a name a new file takes again (a to n, a new a): n added,
// a changed.
func (s *Store) changeOf(ld *landing, rel string, after map[string]sql.NullInt64) (change, bool) {
	b, a := ld.before[rel], after[rel]
	c := change{rel: rel, how: howChanged, after: a, before: b}
	switch from := ld.origin(rel); {
	case !b.Valid && from != "" && !after[from].Valid:
		c.how, c.before, c.from = howMoved, ld.before[from], from
	case !b.Valid:
		c.how = howAdded
	case !a.Valid && s.movedAway(ld, rel, after):
		return change{}, false
	case !a.Valid:
		c.how = howRemoved
	}
	return c, true
}

// origin: the rel of the last version the moves that brought rel here
// took it from (movedTo, followed back as each move was made: cameFrom);
// "" where rel came by no move, or from no such rel.
func (ld *landing) origin(rel string) string {
	if from := ld.movedTo[rel]; from != "" && ld.before[from].Valid {
		return from
	}
	return ""
}

// cameFrom: what a move from from takes along, as the move is made: the
// rel the moves that brought from here took it from, followed back
// through names that weren't there before the Landing (a to b, b to c
// across a barrier: c's is a), else from itself. Followed when the move
// is made, not after the Landing, so a name the chain passed through and
// a new file or another move fills again (a to b, b to c, a new b) cuts
// no chain and joins none: c's is a, b's none.
func (ld *landing) cameFrom(from string) string {
	if o, ok := ld.movedTo[from]; ok && !ld.before[from].Valid {
		return o
	}
	return from
}

// movedAway: rel is gone because moves took it to a rel whose change is
// that move (its row says so: no row of rel's own).
func (s *Store) movedAway(ld *landing, rel string, after map[string]sql.NullInt64) bool {
	for to := range ld.movedTo {
		if ld.origin(to) == rel && after[to].Valid && !ld.before[to].Valid && ld.before[rel].Valid {
			return true
		}
	}
	return false
}
