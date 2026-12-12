// The git store: the wiki as a folder of files under git, behind the
// storage interface (internal/storage). Its pages are read here: a slug's
// file and the link rules that keep it the file the slug names (Read,
// Stat); the walk of the pages is walk.go's. Nothing above the store uses
// it yet (storage plan, piece B4.1).

package gitstore

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// Store: the wiki's folder, its symlinks followed once at open, and the
// name rules the wiki hands it. It holds nothing else: no page list, no
// stamps. It is a storage.Pages.
type Store struct {
	root  string // the wiki's folder, its links followed (resolveStrictly)
	rules storage.NameRules
}

// Open: the git store of the wiki in the folder dir, holding to rules on
// every method. It walks and reads nothing: an error where rules has no
// page rule (every name would be refused), dir isn't a folder, or its
// links can't be followed (no root taken as it is written, which every
// read would then find "through a link": "failed" read as "not there").
func Open(dir string, rules storage.NameRules) (*Store, error) {
	if rules.Page == nil {
		return nil, errors.New("gitstore: no page name rule")
	}
	root, err := resolveStrictly(filepath.Clean(dir))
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
	return &Store{root: root, rules: rules}, nil
}

// pageFile: the file of the page slug, where the slug names one the wiki
// may open: the name rules pass it, and nothing on the way to it is a
// symlink (a link would take a shared page's name to another user's page,
// or out of the wiki), and the file system reads the name as it is written
// (the path resolved is the path asked for). ErrNotExist for a name the
// rules refuse, a path through a link and a file that isn't there; any
// other error where that can't be told (no "no link" taken for granted),
// or where the file is no regular file (a folder, a pipe).
func (s *Store) pageFile(slug string) (string, fs.FileInfo, error) {
	if !s.rules.PageOK(slug) {
		return "", nil, fmt.Errorf("%q: %w", slug, storage.ErrNotExist)
	}
	target := filepath.Join(s.root, filepath.FromSlash(slug+".md"))
	resolved, err := resolveStrictly(target)
	if err != nil {
		return "", nil, err
	}
	if resolved != target {
		return "", nil, fmt.Errorf("%q leads through a link: %w", slug, storage.ErrNotExist)
	}
	// A link that leads nowhere resolves to itself: it is no page either.
	st, err := os.Lstat(target)
	switch {
	case err != nil:
		return "", nil, err
	case st.Mode()&fs.ModeSymlink != 0:
		return "", nil, fmt.Errorf("%q is a link: %w", slug, storage.ErrNotExist)
	case !st.Mode().IsRegular():
		return "", nil, fmt.Errorf("%q: the page's file is no file (%v)", slug, st.Mode().Type())
	}
	return target, st, nil
}

// resolveStrictly: p's links followed as far as the path exists (as
// pagefiles.ResolvePath), but an error of the file system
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
		p, judged, err := s.pageFile(slug)
		if err != nil {
			return "", storage.Stamp{}, err
		}
		text, st, err := readFile(p)
		switch {
		case err == nil && os.SameFile(judged, st):
			return text, stampOf(st), nil
		case try < readTries && (err == nil || errors.Is(err, errSwapped)):
			continue
		case err == nil:
			err = fmt.Errorf("%q: its file changed while it was read", slug)
		}
		return "", storage.Stamp{}, err
	}
}

// readTries: how many times Read judges a page's file anew that changed
// between its look and its open.
const readTries = 3

// errSwapped: readFile's error for a link where it was to open a file
// (openFlags' O_NOFOLLOW where the system has it).
var errSwapped = errors.New("a link in the file's place")

// readFile: the text of the regular file at p and its facts, as of the
// open file; an error for anything that is no regular file, which is never
// opened for reading past that (a pipe would wait: openFlags), or for a
// link at p (errSwapped).
func readFile(p string) (string, fs.FileInfo, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|openFlags, 0)
	if err != nil {
		if linkInPlace(err) {
			err = fmt.Errorf("%s: %w", p, errSwapped)
		}
		return "", nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	if !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("%s is no file (%v)", p, st.Mode().Type())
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

// noInode: the bit a stamp has in place of an inode where the system gives
// none, so that it is never the zero Stamp.
const noInode = 1 << 62

// stampOf: the stamp of the file whose facts are st (stampNumbers).
func stampOf(st fs.FileInfo) storage.Stamp {
	a, b, c := stampNumbers(st)
	if c == 0 {
		c = noInode
	}
	return storage.MakeStamp(a, b, c)
}

// pageInfo: what the facts st of the page slug's file say of it.
func pageInfo(slug string, st fs.FileInfo) storage.PageInfo {
	return storage.PageInfo{Slug: slug, At: stampOf(st), Modified: st.ModTime(), Created: changeTime(st), Size: st.Size()}
}
