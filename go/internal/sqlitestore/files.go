//go:build sqlitestore

// The SQLite store's files (storage.Files): an entry by its rel (Open,
// Stat), the entries directly in a folder (List) and every entry of a
// scope with its kind (Entries). An open file reads its blob a chunk at a
// time and seeks (blobReader): no read holds a whole upload. Every row is
// checked as the pages' are (entryOf), and its bytes counted against its
// size before anything is read: one the store can't read is an error,
// never "not there" or fewer.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"syscall"
	"time"
	"zonewiki/internal/storage"
)

// Files: the store's files.
func (s *Store) Files() storage.Files { return files{s} }

// files: the store as storage.Files.
type files struct{ s *Store }

// fileInfo: what the entry e says of its file.
func (s *Store) fileInfo(e entry) storage.FileInfo {
	return storage.FileInfo{Rel: e.rel, At: s.stampOf(e.stamp), Modified: time.Unix(0, e.modified), Size: e.size}
}

// file: the entry of the file rel, read and checked, and its bytes where
// withData and the row keeps them; ErrNotExist for a rel the rules refuse
// (FileOK) and one with no entry (folderAt: EISDIR where a folder is).
func (s *Store) file(ctx context.Context, rel string, withData bool) (scanned, entry, error) {
	if err := ctx.Err(); err != nil {
		return scanned{}, entry{}, err
	}
	if !s.rules.FileOK(rel) {
		return scanned{}, entry{}, fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	data := "NULL"
	if withData {
		data = "b.data"
	}
	sc, err := scanEntry(s.read.QueryRowContext(ctx, "SELECT "+entryCols+", "+data+entryFrom+" WHERE e.rel = ?", rel))
	if errors.Is(err, sql.ErrNoRows) {
		return scanned{}, entry{}, s.folderAt(ctx, rel)
	} else if err != nil {
		return scanned{}, entry{}, err
	}
	e, err := entryOf(sc)
	return sc, e, err
}

// folderAt: the error for rel, which no entry has: EISDIR where entries
// lie under it (a folder at its name, as git answers), else ErrNotExist.
func (s *Store) folderAt(ctx context.Context, rel string) error {
	var folder bool
	if err := s.read.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE rel >= ? AND rel < ?)", rel+"/", past(rel+"/")).Scan(&folder); err != nil {
		return err
	}
	if folder {
		return fmt.Errorf("%q is a folder: %w", rel, syscall.EISDIR)
	}
	return fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
}

// Stat: the file's entry.
func (f files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	_, e, err := f.s.file(ctx, rel, false)
	if err != nil {
		return storage.FileInfo{}, err
	}
	return f.s.fileInfo(e), nil
}

// Open: the file's entry and a reader of its blob (openBlob).
func (f files) Open(ctx context.Context, rel string) (storage.File, error) {
	sc, e, err := f.s.file(ctx, rel, true)
	if err != nil {
		return nil, err
	}
	r, err := openBlob(ctx, f.s.read, sc.vals[4], e.size, sc.data, f.s.fileInfo(e))
	if err != nil {
		return nil, err
	}
	return r, nil
}

// openBlob: a reader of the blob id, size bytes: data, its row's bytes,
// or where data is NULL its chunks, each read through q when the reader
// comes to it; an error where the bytes kept aren't size (a chunk
// missing, cut short), told before anything is read. info: what the
// reader says it reads, its Rel named in the errors.
func openBlob(ctx context.Context, q querier, id any, size int64, data any, info storage.FileInfo) (*blobReader, error) {
	r := &blobReader{ctx: ctx, q: q, blob: id, size: size, info: info, chunkN: -1}
	switch d := data.(type) {
	case []byte:
		r.data = d
	case string:
		r.data = []byte(d)
	case nil:
		var n, total int64
		err := q.QueryRowContext(ctx, "SELECT count(*), coalesce(sum(length(data)), 0) FROM chunks WHERE blob = ?", id).Scan(&n, &total)
		if err != nil {
			return nil, err
		}
		if total != size || n != (size+chunkSize-1)/chunkSize {
			return nil, fmt.Errorf("sqlitestore: %q holds %d bytes in %d chunks, its entry says %d", info.Rel, total, n, size)
		}
		return r, nil
	default:
		return nil, fmt.Errorf("sqlitestore: the bytes of %q are a %T", info.Rel, d)
	}
	if int64(len(r.data)) != size {
		return nil, fmt.Errorf("sqlitestore: %q holds %d bytes, its entry says %d", info.Rel, len(r.data), size)
	}
	return r, nil
}

// blobReader: a blob read from its row's bytes (data) or a chunk at a
// time, and sought.
type blobReader struct {
	ctx    context.Context
	q      querier
	blob   any // the blob's id, as the row held it
	size   int64
	off    int64
	data   []byte // the bytes, where the row keeps them
	chunk  []byte // the chunk chunkN, read last
	chunkN int64
	info   storage.FileInfo
	closed bool
}

// Info: the file as it was opened.
func (r *blobReader) Info() storage.FileInfo { return r.info }

// Read: the bytes from the offset on, from the chunk it lies in (read
// where it isn't the one read last).
func (r *blobReader) Read(p []byte) (int, error) {
	switch {
	case r.closed:
		return 0, errors.New("sqlitestore: read of a closed file")
	case r.off >= r.size:
		return 0, io.EOF
	case r.data != nil:
		n := copy(p, r.data[r.off:])
		r.off += int64(n)
		return n, nil
	}
	n := r.off / chunkSize
	if n != r.chunkN {
		if err := r.readChunk(n); err != nil {
			return 0, err
		}
	}
	c := copy(p, r.chunk[r.off-n*chunkSize:])
	r.off += int64(c)
	return c, nil
}

// readChunk: the chunk n, checked to be as long as the blob's size says.
func (r *blobReader) readChunk(n int64) error {
	var b []byte
	err := r.q.QueryRowContext(r.ctx, "SELECT data FROM chunks WHERE blob = ? AND n = ?", r.blob, n).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("sqlitestore: the chunk %d of %q isn't there", n, r.info.Rel)
	} else if err != nil {
		return err
	}
	if want := min(chunkSize, r.size-n*chunkSize); int64(len(b)) != want {
		return fmt.Errorf("sqlitestore: the chunk %d of %q holds %d bytes, not %d", n, r.info.Rel, len(b), want)
	}
	r.chunk, r.chunkN = b, n
	return nil
}

// Seek: the offset set, as io.Seeker says; one before the start an error.
func (r *blobReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += r.off
	case io.SeekEnd:
		offset += r.size
	case io.SeekStart:
	default:
		return 0, errors.New("sqlitestore: seek: no such whence")
	}
	if offset < 0 {
		return 0, errors.New("sqlitestore: seek before the start")
	}
	r.off = offset
	return offset, nil
}

// Close: nothing more is read.
func (r *blobReader) Close() error {
	r.closed, r.chunk, r.data = true, nil, nil
	return nil
}

// List: the entries directly in folder that the rules take, by a key
// range and no "/" past the folder's.
func (f files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !f.s.rules.FileFolderOK(folder) {
		return nil, fmt.Errorf("%w: the folder %q", storage.ErrBadScope, folder)
	}
	q := "SELECT " + entryCols + ", NULL" + entryFrom + " WHERE e.rel >= ? AND instr(substr(e.rel, ?), '/') = 0"
	pre := ""
	if folder != "" {
		pre = folder + "/"
	}
	args := []any{pre, len(pre) + 1}
	if pre != "" {
		q += " AND e.rel < ?"
		args = append(args, past(pre))
	}
	rows, err := f.s.read.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storage.FileInfo
	for rows.Next() {
		sc, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		if !f.s.rules.FileOK(sc.rel) {
			continue
		}
		e, err := entryOf(sc)
		if err != nil {
			return nil, err
		}
		out = append(out, f.s.fileInfo(e))
	}
	return out, rows.Err()
}

// Entries: every entry of the scope that CleanRel takes, whatever the
// rules say of it, by a key range for each of the scope's prefixes, its
// kind by its name (kindOf). A row that can't be read is skipped and
// named (storage.Skipped); a failed query is the error.
func (f files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.Empty() {
		return nil
	}
	if err := in.Valid(f.s.rules, storage.AnyFile); err != nil {
		return err
	}
	var skipped storage.Skipped
	for _, pre := range in.Prefixes() {
		more, err := f.entriesIn(ctx, pre, in, see, &skipped)
		if err != nil {
			return err
		}
		if !more {
			break
		}
	}
	if skipped.Entries != nil {
		return &skipped
	}
	return nil
}

// entriesIn: Entries for the range of the prefix pre; false where see
// ended it.
func (f files) entriesIn(ctx context.Context, pre string, in storage.Scope, see func(storage.Entry) bool, skipped *storage.Skipped) (bool, error) {
	q := "SELECT " + entryCols + ", NULL" + entryFrom + " WHERE e.rel >= ?"
	args := []any{pre}
	if pre != "" {
		q += " AND e.rel < ?"
		args = append(args, past(pre))
	}
	rows, err := f.s.read.QueryContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		sc, err := scanEntry(rows)
		if err != nil {
			return false, err
		}
		if !f.s.rules.CleanRel(sc.rel) || !in.Covers(sc.rel) {
			continue
		}
		e, err := entryOf(sc)
		if err != nil {
			skipped.Entries = append(skipped.Entries, err.Error())
			skipped.Files = append(skipped.Files, sc.rel)
			continue
		}
		if !see(storage.Entry{Rel: e.rel, Kind: storage.Kind(f.s.kindOf(e.rel)), Size: e.size, At: f.s.stampOf(e.stamp)}) {
			return false, nil
		}
	}
	return true, rows.Err()
}
