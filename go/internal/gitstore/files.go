// The git store's files (storage.Files): a file by its rel, judged as a
// page's file is (the File rule, no link on the way or at its place, the
// name read as written) and opened through no link (Open, Stat), a
// folder's files (List), and every rel of a scope with its kind (Entries).
// A link, and anything that can't be looked at, is an error, never "not
// there": no write by a path, and no read, goes through one.

package gitstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"zonewiki/internal/storage"
)

// errLinkOnWay: a file's error where a link lies on the way to it or at
// its place: a file the store doesn't read or name, which is no "not
// there" either.
var errLinkOnWay = errors.New("a link on the way or at its place")

// Files: the store's files.
func (s *Store) Files() storage.Files { return files{s} }

// files: the store as storage.Files.
type files struct{ s *Store }

// judgeFile: the path of the file rel and its facts by an lstat (nil
// where nothing is there). ErrNotExist for a rel the rules refuse
// (FileOK) and one through a file (throughAFile); errLinkOnWay where a
// link is on the way or at its place, there or not; any other error
// where that can't be told.
func (s *Store) judgeFile(rel string) (string, fs.FileInfo, error) {
	if !s.rules.FileOK(rel) {
		return "", nil, fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	target := filepath.Join(s.root, filepath.FromSlash(rel))
	resolved, err := resolveStrictly(target)
	if err != nil {
		return "", nil, throughAFile(rel, err)
	}
	if resolved != target {
		return "", nil, fmt.Errorf("%q: %w", rel, errLinkOnWay)
	}
	st, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := s.danglingOnWay(rel); err != nil {
			return "", nil, err
		}
		return target, nil, nil
	case err != nil:
		return "", nil, throughAFile(rel, err)
	case st.Mode()&fs.ModeSymlink != 0:
		return "", nil, fmt.Errorf("%q: %w", rel, errLinkOnWay)
	}
	return target, st, nil
}

// danglingOnWay: errLinkOnWay where a folder on the way to rel, which
// isn't there, is a link to nothing (resolveStrictly can't follow one, so
// takes the way as asked); nil where the way ends in a part that isn't
// there, the error where a part can't be looked at.
func (s *Store) danglingOnWay(rel string) error {
	p := s.root
	for _, part := range strings.Split(rel, "/") {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return throughAFile(rel, err)
		case st.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("%q: %w", rel, errLinkOnWay)
		}
	}
	return nil
}

// regularFile: judgeFile's facts where a regular file is there:
// ErrNotExist where nothing is, an error for a folder or anything else.
func (s *Store) regularFile(rel string) (fs.FileInfo, error) {
	_, st, err := s.judgeFile(rel)
	switch {
	case err != nil:
		return nil, err
	case st == nil:
		return nil, fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	return st, regular(rel, st)
}

// regular: nil where st is a regular file's.
func regular(rel string, st fs.FileInfo) error {
	switch {
	case st.IsDir():
		return fmt.Errorf("%q is a folder: %w", rel, syscall.EISDIR)
	case !st.Mode().IsRegular():
		return fmt.Errorf("%q is no file (%v)", rel, st.Mode().Type())
	}
	return nil
}

// fileInfo: what the facts st of the file rel say of it.
func fileInfo(rel string, st fs.FileInfo) storage.FileInfo {
	return storage.FileInfo{Rel: rel, At: stampOf(st), Modified: st.ModTime(), Size: st.Size()}
}

// Stat: the regular file at rel, by one lstat.
func (f files) Stat(ctx context.Context, rel string) (storage.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return storage.FileInfo{}, err
	}
	st, err := f.s.regularFile(rel)
	if err != nil {
		return storage.FileInfo{}, err
	}
	return fileInfo(rel, st), nil
}

// Open: the regular file at rel, judged (regularFile), then opened
// through no link (openInRoot) and checked to be the file judged
// (os.SameFile): one put in its place meanwhile is an error, never read
// unjudged.
func (f files) Open(ctx context.Context, rel string) (storage.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	judged, err := f.s.regularFile(rel)
	if err != nil {
		return nil, err
	}
	fh, err := openInRoot(f.s.root, rel)
	if err != nil {
		if linkInPlace(err) {
			return nil, fmt.Errorf("%q: %w: %w", rel, errLinkOnWay, err)
		}
		return nil, throughAFile(rel, err)
	}
	st, err := fh.Stat()
	if err == nil && !os.SameFile(judged, st) {
		err = fmt.Errorf("%q: its file changed while it was opened", rel)
	}
	if err == nil {
		err = regular(rel, st)
	}
	if err != nil {
		fh.Close()
		return nil, err
	}
	return &openFile{File: fh, info: fileInfo(rel, st)}, nil
}

// openFile: an open file and its facts when opened.
type openFile struct {
	*os.File
	info storage.FileInfo
}

// Info: the file as it was opened.
func (o *openFile) Info() storage.FileInfo { return o.info }

// List: the regular files directly in folder that the rules take, the
// folder opened through no link (a link to it or on the way is an error)
// and listed; none where it isn't there or is a file.
func (f files) List(ctx context.Context, folder string) ([]storage.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !f.s.rules.FileFolderOK(folder) {
		return nil, fmt.Errorf("%w: the folder %q", storage.ErrBadScope, folder)
	}
	dir, err := f.s.openFolder(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.ReadDir(-1)
	if errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var out []storage.FileInfo
	for _, e := range entries {
		rel := joinRel(folder, e.Name())
		if !e.Type().IsRegular() || !f.s.rules.FileOK(rel) {
			continue
		}
		st, err := e.Info()
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, err
		}
		out = append(out, fileInfo(rel, st))
	}
	return out, nil
}

// openFolder: the folder ("" the top) opened through no link on the way
// or at its place (openInRoot); ErrNotExist where it, or a part of the
// way, isn't there or is a file.
func (s *Store) openFolder(folder string) (*os.File, error) {
	if folder == "" {
		return os.Open(s.root)
	}
	dir, err := openInRoot(s.root, folder)
	switch {
	case err != nil && linkInPlace(err):
		return nil, fmt.Errorf("%q: %w: %w", folder, errLinkOnWay, err)
	case err != nil:
		return nil, throughAFile(folder, err)
	}
	return dir, nil
}

// joinRel: name in folder ("" the top), as a rel.
func joinRel(folder, name string) string {
	if folder == "" {
		return name
	}
	return folder + "/" + name
}

// Entries: every rel of the scope that CleanRel takes, whatever the rules
// say of it: a walk of the folders (filepath.WalkDir, no link followed),
// a link handed out as one, each file with one lstat. A folder below the
// top that can't be listed, and an entry that can't be looked at, are
// skipped and named (storage.Skipped); the top that can't be listed, and
// ctx's end, end it with their error.
func (f files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if in.Empty() {
		return nil
	}
	if err := in.Valid(f.s.rules, storage.AnyFile); err != nil {
		return err
	}
	w := entriesWalk{s: f.s, ctx: ctx, in: in, see: see}
	err := filepath.WalkDir(f.s.root, w.visit)
	if err == nil && w.skipped.Entries != nil {
		return &w.skipped
	}
	return err
}

// entriesWalk: one Entries walk's state.
type entriesWalk struct {
	s       *Store
	ctx     context.Context
	in      storage.Scope
	see     func(storage.Entry) bool
	skipped storage.Skipped
}

// visit: filepath.WalkDir's function for the entry p (Entries).
func (w *entriesWalk) visit(p string, d fs.DirEntry, err error) error {
	root := w.s.root
	if p == root {
		return err
	}
	rel, rerr := filepath.Rel(root, p)
	if rerr != nil {
		return rerr
	}
	rel = filepath.ToSlash(rel)
	switch {
	case err != nil && errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		w.skipped.Entries = append(w.skipped.Entries, err.Error())
		w.skipped.Folders = append(w.skipped.Folders, rel)
		return filepath.SkipDir
	case !storage.CleanRel(rel):
		return skipFolder(d)
	}
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if d.IsDir() {
		if !w.in.Enters(rel) {
			return filepath.SkipDir
		}
		return nil
	}
	if !w.in.Covers(rel) {
		return nil
	}
	st, err := d.Info()
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		w.skipped.Entries = append(w.skipped.Entries, err.Error())
		return nil
	}
	e := storage.Entry{Rel: rel, Kind: storage.KindOf(w.s.rules, rel), Size: st.Size(), At: stampOf(st)}
	if st.Mode()&fs.ModeSymlink != 0 {
		e.Kind, e.Size = storage.KindLink, 0
	}
	if !w.see(e) {
		return filepath.SkipAll
	}
	return nil
}

// skipFolder: SkipDir for a folder, nil for anything else (Entries leaves
// out what CleanRel refuses).
func skipFolder(d fs.DirEntry) error {
	if d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}
