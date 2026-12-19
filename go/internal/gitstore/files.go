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
// (FileOK); else judgeWay's answer.
func (s *Store) judgeFile(rel string) (string, fs.FileInfo, error) {
	if !s.rules.FileOK(rel) {
		return "", nil, fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	return s.judgeWay(rel)
}

// judgeWay: the path of rel and its facts, the way to it judged a part at
// a time from the root by lstat, before anything else answers: a link at
// any part (to a folder, a file or nothing) is errLinkOnWay; a part not
// there ends it (nothing there, the path and nil facts); a part before the
// last that is a file is ErrNotExist (a path through a file); any other
// error is the error, ENOTDIR too (each part before was a folder when
// looked at, so a file there now is a change, not "not there").
func (s *Store) judgeWay(rel string) (string, fs.FileInfo, error) {
	target := filepath.Join(s.root, filepath.FromSlash(rel))
	parts := strings.Split(rel, "/")
	p := s.root
	for i, part := range parts {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return target, nil, nil
		case err != nil:
			return "", nil, err
		case st.Mode()&fs.ModeSymlink != 0:
			return "", nil, fmt.Errorf("%q: %w", rel, errLinkOnWay)
		case i == len(parts)-1:
			return target, st, nil
		case !st.IsDir():
			return "", nil, fmt.Errorf("%q leads through a file: %w", rel, storage.ErrNotExist)
		}
	}
	return "", nil, fmt.Errorf("%q: no part", rel)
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
	return storage.FileInfo{Rel: rel, At: storage.FileStamp(st), Modified: st.ModTime(), Size: st.Size()}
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
		return nil, err // ENOTDIR too: the way was folders when judged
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

// openFolder: the folder ("" the top), its way judged (judgeWay: a link
// on the way or at its place an error), then opened through no link
// (openInRoot); ErrNotExist where it, or a part of the way, isn't there
// or is a file.
func (s *Store) openFolder(folder string) (*os.File, error) {
	if folder == "" {
		return os.Open(s.root)
	}
	if _, st, err := s.judgeWay(folder); err != nil {
		return nil, err
	} else if st == nil {
		return nil, fmt.Errorf("%q: %w", folder, storage.ErrNotExist)
	}
	dir, err := openInRoot(s.root, folder)
	switch {
	case err != nil && linkInPlace(err):
		return nil, fmt.Errorf("%q: %w: %w", folder, errLinkOnWay, err)
	case err != nil:
		return nil, err // ENOTDIR too: the way was folders when judged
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
// a link handed out as one, each file with one lstat. Each walk starts at
// the folder of one of the scope's Prefixes, its way there judged a part
// at a time as the walk from the top would (wayTo): what isn't in the
// scope is never read. A folder below the top that can't be listed, an
// entry that can't be looked at, a link on the way to the scope's folder
// or at it, and one in the scope that CleanRel refuses below the top (an
// inner repository's .git, a .zone, a "git~1", ".GIT": its files the store
// never names, so not all was seen) are skipped and named
// (storage.Skipped); the top that can't be listed, and ctx's end, end it
// with their error.
func (f files) Entries(ctx context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	if in.Empty() {
		return nil
	}
	if err := in.Valid(f.s.rules, storage.AnyFile); err != nil {
		return err
	}
	w := entriesWalk{s: f.s, ctx: ctx, in: in, see: see}
	for _, pre := range in.Prefixes() {
		start, ok, err := w.wayTo(strings.TrimSuffix(pre, "/"))
		if err == nil && ok {
			err = filepath.WalkDir(start, w.visit)
		}
		if err != nil || w.ended {
			return err
		}
	}
	if w.skipped.Entries != nil {
		return &w.skipped
	}
	return nil
}

// wayTo: the path of folder ("" the top) for a walk from it, each folder
// on the way visited as the walk from the top visits it (lstat, visit):
// false where the walk from the top would not go in (a part not there, a
// file, a name CleanRel refuses, one it couldn't look at: visit has said
// so). A link on the way, or at folder itself, is skipped and named: what
// it reaches isn't read, and isn't nothing (settled point 2 of the B6.2
// design).
func (w *entriesWalk) wayTo(folder string) (string, bool, error) {
	p := w.s.root
	if folder == "" {
		return p, true, nil
	}
	parts := strings.Split(folder, "/")
	for i, part := range parts {
		p = filepath.Join(p, part)
		st, err := os.Lstat(p)
		if err == nil && st.Mode()&fs.ModeSymlink != 0 {
			w.skip(strings.Join(parts[:i+1], "/"), "a link on the way, which the store reads through none", true)
			return "", false, nil
		}
		if i == len(parts)-1 {
			break
		}
		var d fs.DirEntry
		if st != nil {
			d = fs.FileInfoToDirEntry(st)
		}
		if err := w.visit(p, d, err); err != nil || st == nil || !st.IsDir() {
			return "", false, ignoreSkip(err)
		}
	}
	return p, true, nil
}

// skip: rel left out of the walk, named in its Skipped with why, among its
// Folders where folder.
func (w *entriesWalk) skip(rel, why string, folder bool) {
	w.skipped.Entries = append(w.skipped.Entries, fmt.Sprintf("%q: %s", rel, why))
	if folder {
		w.skipped.Folders = append(w.skipped.Folders, rel)
	}
}

// ignoreSkip: err, but nil for visit's SkipDir (the walk doesn't go in).
func ignoreSkip(err error) error {
	if err == filepath.SkipDir {
		return nil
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
	ended   bool // see answered false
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
	case !w.s.rules.CleanRel(rel):
		return w.refused(rel, d)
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
	e := storage.Entry{Rel: rel, Kind: storage.KindOf(w.s.rules, rel), Size: st.Size(), At: storage.FileStamp(st)}
	if st.Mode()&fs.ModeSymlink != 0 {
		e.Kind, e.Size = storage.KindLink, 0
	}
	if !w.see(e) {
		w.ended = true
		return filepath.SkipAll
	}
	return nil
}

// refused: visit's answer for rel, which CleanRel refuses: left out, and
// named in the Skipped where it is in the scope below the top, git's own
// .git or .zone too (an inner repository's, a "git~1": its files are never
// named, so not all was seen, and a folder holding one is never empty).
func (w *entriesWalk) refused(rel string, d fs.DirEntry) error {
	if strings.Contains(rel, "/") && w.in.Covers(rel) {
		w.skip(rel, "a name the store won't name", d.IsDir())
	}
	return skipFolder(d)
}

// skipFolder: SkipDir for a folder, nil for anything else (Entries leaves
// out what CleanRel refuses).
func skipFolder(d fs.DirEntry) error {
	if d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}
