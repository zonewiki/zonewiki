// The git store: the wiki as a folder of files under git, behind the
// storage interface (internal/storage). Its pages are read here: a slug's
// file and the link rules that keep it the file the slug names (Read,
// Stat, PagePath); the walk of the pages and Taken are walk.go's. The
// wiki's store (internal/store, OpenPages) opens it.

package gitstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// Store: the wiki's folder, its symlinks followed once at open, and the
// name rules the wiki hands it. It holds nothing else: no page list, no
// stamps. It is a storage.Pages.
type Store struct {
	root  string // the wiki's folder, absolute, its links followed (resolveStrictly)
	rules storage.NameRules
	opts  Options
	// failAt: a test's failure of a Land's placing ("write"), its look
	// before the commit ("look") or take-back ("back") at a path; nil but
	// in a test.
	failAt func(what, path string) error
}

// Open: the git store of the wiki in the folder dir, holding to rules on
// every method, its Land as opts say. It walks and reads nothing: an
// error where rules has no
// page rule (every name would be refused), dir isn't a folder, or its
// links can't be followed (no root taken as it is written, which every
// read would then find "through a link": "failed" read as "not there").
func Open(dir string, rules storage.NameRules, opts Options) (*Store, error) {
	if rules.Page == nil {
		return nil, errors.New("gitstore: no page name rule")
	}
	// Absolute (and clean), so every git the store runs is pinned to the
	// wiki's own repository by its full path (historyRepo), never one
	// found from wherever the process stands. Its links are resolved here
	// once: the path to the root is trusted from now on (judge's plain way
	// looks only below it), so a folder above it swapped for a link later
	// is followed there; judge's whole look, for anything else, refuses it.
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("gitstore: %w", err)
	}
	root, err := resolveStrictly(abs)
	if err != nil {
		return nil, fmt.Errorf("gitstore: %w", err)
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("gitstore: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("gitstore: %s is no folder", root)
	}
	opts.lock()
	return &Store{root: root, rules: rules, opts: opts}, nil
}

// PagePath: the file of the page slug, there or not, where the slug
// names one the wiki may open: the name rules pass it, nothing on the way
// to it is a symlink (a link would take a shared page's name to another
// user's page, or out of the wiki; one at the file's place too, which
// resolves to itself where it leads nowhere), and the file system reads
// the name as it is written (the path resolved is the path asked for).
// ErrNotExist for a name the rules refuse and a path through a link or a
// file (throughAFile: /page/<file>/x is no page); any
// other error where that can't be told, never the path then (no "no
// link" taken for granted). What access's SafePath gives the writes that
// go by paths until Land takes them (the storage design, B6.1).
func (s *Store) PagePath(ctx context.Context, slug string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	p, _, err := s.judge(slug)
	return p, err
}

// judge: PagePath's file, and its facts by an lstat (nil where nothing is
// there). A plain way, the parts from the store's root folders with no
// link among them (judgeWay: one lstat a part, the root's own way resolved
// at Open), is taken as it is; anything else judgeWay finds (a link, a
// file on the way, an error) is judged by the whole look (judgeResolved),
// whose answers it gives. The root's own path is trusted from Open on: a
// folder above the root swapped for a link later is followed on a plain
// way, where a look from / (as judge was before, and judgeResolved still
// is) refused it; what is below the root is judged at every call.
func (s *Store) judge(slug string) (string, fs.FileInfo, error) {
	if !s.rules.PageOK(slug) {
		return "", nil, fmt.Errorf("%q: %w", slug, storage.ErrNotExist)
	}
	if target, st, err := s.judgeWay(slug + ".md"); err == nil {
		return target, st, nil
	}
	return s.judgeResolved(slug)
}

// judgeResolved: judge by the way's links followed from / (resolveStrictly)
// and an lstat: a link on the way that leads somewhere or one at the
// file's place is ErrNotExist, a file on the way too (throughAFile); any
// other error (a link loop, a folder it can't look into) is the error. So
// is a link at the file's own place whose following fails in any way, not
// by a loop alone (one that leads through a file too), marked
// syscall.ELOOP; one that leads to nothing stays ErrNotExist.
func (s *Store) judgeResolved(slug string) (string, fs.FileInfo, error) {
	target := filepath.Join(s.root, filepath.FromSlash(slug+".md"))
	resolved, err := resolveStrictly(target)
	if err != nil {
		if st, unseen := os.Lstat(target); unseen == nil && st.Mode()&fs.ModeSymlink != 0 {
			// Never ErrNotExist: a guide that can't be read guards its pages.
			return "", nil, fmt.Errorf("%q is a link that can't be followed (%v): %w", slug, err, syscall.ELOOP)
		}
		return "", nil, throughAFile(slug, err)
	}
	if resolved != target {
		return "", nil, fmt.Errorf("%q leads through a link: %w", slug, storage.ErrNotExist)
	}
	st, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return target, nil, nil
	case err != nil:
		return "", nil, throughAFile(slug, err)
	case st.Mode()&fs.ModeSymlink != 0:
		return "", nil, fmt.Errorf("%q is a link: %w", slug, storage.ErrNotExist)
	}
	return target, st, nil
}

// pageFile: the file of the page slug and its facts, where it is there
// (judge) and is a regular file: ErrNotExist where judge says so or
// nothing is there, an error for a folder (syscall.EISDIR: no page's
// file can be there), a pipe or anything else that is no regular file.
func (s *Store) pageFile(slug string) (string, fs.FileInfo, error) {
	p, st, err := s.judge(slug)
	switch {
	case err != nil:
		return "", nil, err
	case st == nil:
		return "", nil, fmt.Errorf("%q: %w", slug, storage.ErrNotExist)
	case st.IsDir():
		return "", nil, fmt.Errorf("%q: the page's file is a folder: %w", slug, syscall.EISDIR)
	case !st.Mode().IsRegular():
		return "", nil, fmt.Errorf("%q: the page's file is no file (%v)", slug, st.Mode().Type())
	}
	return p, st, nil
}

// throughAFile: err, but ErrNotExist where it is ENOTDIR: a part of the
// way to the page's file is a file (/page/<file>/x), so no page is there;
// the ENOTDIR kept beside it, which says why. No other error is taken as
// "not there".
func throughAFile(slug string, err error) error {
	if errors.Is(err, syscall.ENOTDIR) {
		return fmt.Errorf("%q leads through a file: %w: %w", slug, err, storage.ErrNotExist)
	}
	return err
}

// resolveStrictly: p's links followed as far as the path exists (as
// pagedisk.ResolvePath), but an error of the file system
// other than a part's not being there is the error, not the path as asked
// (which would read as "no link on the way").
func resolveStrictly(p string) (string, error) {
	r, err := filepath.EvalSymlinks(p)
	switch {
	case err == nil:
		return r, nil
	case !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	dir, base := filepath.Split(p)
	if dir == "" || filepath.Clean(dir) == p {
		return p, nil
	}
	parent, err := resolveStrictly(filepath.Clean(dir))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, base), nil
}

// Read: the page's text, its line ends as "\n", and the stamp of the file
// read (its own, by the open file: no other file's). The file opened is
// the one pageFile judged (os.SameFile): one put in its place between the
// look and the open (a link swapped in, a save's rename) is judged anew,
// up to readTries times, and never read unjudged.
func (s *Store) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	for try := 1; ; try++ {
		if err := ctx.Err(); err != nil {
			return "", storage.Stamp{}, err
		}
		_, judged, err := s.pageFile(slug)
		if err != nil {
			return "", storage.Stamp{}, err
		}
		text, st, err := s.readFile(slug)
		switch {
		case err == nil && os.SameFile(judged, st):
			return text, storage.FileStamp(st), nil
		case try < readTries && (err == nil || errors.Is(err, errSwapped)):
			continue
		case err == nil:
			err = fmt.Errorf("%q: its file changed while it was read", slug)
		}
		return "", storage.Stamp{}, throughAFile(slug, err)
	}
}

// readTries: how many times Read judges a page's file anew that changed
// between its look and its open.
const readTries = 3

// errSwapped: readFile's error for a link where it was to open a file or
// go through a folder (openBelow, where the system can tell).
var errSwapped = errors.New("a link in the file's place")

// readFile: the text of the regular file of the page slug and its facts,
// as of the open file, opened through no link on the way (openBelow: a
// folder swapped for a link after the look at the path is not gone
// through); an error for anything that is no regular file, which is never
// opened for reading past that (a pipe would wait: openFlags), or for a
// link at its place or on the way (errSwapped).
func (s *Store) readFile(slug string) (string, fs.FileInfo, error) {
	rootFd, err := openRoot(s.root)
	if err != nil {
		return "", nil, err
	}
	defer closeRoot(rootFd)
	return s.readFileIn(rootFd, slug)
}

// readFileIn: readFile below the root already open as rootFd (openRoot),
// as Texts holds it for its walk.
func (s *Store) readFileIn(rootFd int, slug string) (string, fs.FileInfo, error) {
	f, err := openBelow(rootFd, s.root, slug+".md")
	if err != nil {
		if linkInPlace(err) {
			err = fmt.Errorf("%s: %w", slug, errSwapped)
		}
		return "", nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	switch {
	case st.IsDir():
		return "", nil, fmt.Errorf("%s is a folder: %w", slug, syscall.EISDIR)
	case !st.Mode().IsRegular():
		return "", nil, fmt.Errorf("%s is no file (%v)", slug, st.Mode().Type())
	}
	var b bytes.Buffer // sized as os.ReadFile sizes its buffer: one read, one copy
	b.Grow(int(st.Size()) + bytes.MinRead)
	if _, err := b.ReadFrom(f); err != nil {
		return "", nil, err
	}
	return pagefiles.Newlines(b.String()), st, nil
}

// Stat: the page without its text, by one lstat of its file.
func (s *Store) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if err := ctx.Err(); err != nil {
		return storage.PageInfo{}, err
	}
	_, st, err := s.pageFile(slug)
	if err != nil {
		return storage.PageInfo{}, err
	}
	return pageInfo(slug, st), nil
}

// pageInfo: what the facts st of the page slug's file say of it.
func pageInfo(slug string, st fs.FileInfo) storage.PageInfo {
	return storage.PageInfo{Slug: slug, At: storage.FileStamp(st), Modified: st.ModTime(), Created: changeTime(st), Size: st.Size()}
}
