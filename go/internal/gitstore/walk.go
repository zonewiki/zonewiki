// The git store's walk of the pages (Names, List, Texts) and its folders
// one level at a time (Folders), and whether a name is taken in any case
// (Taken): access's walk of the wiki (walkPages),
// with the name rules handed in and a scope in place of its under, and
// every error of the file system returned, never taken for fewer pages:
// an entry it can't read is skipped and named (storage.Skipped).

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

// walk hands page each page in the scope in: a file NAME.md whose slug the
// name rules accept, in a folder they accept (no "_" or "." folder, a "~"
// only where the users' folders have it), reached through no symlink (a
// link is no page and no folder: the walk goes into none). page answers
// false to end the walk, or a skipEntry error to have the page skipped.
// The zero Scope walks nothing. An entry it can't read (a folder below
// the top that can't be listed, a page's name on something that is no
// file, a page page couldn't look at) is skipped, the walk going on, and
// named in the storage.Skipped it returns at its end: never fewer pages
// unsaid. A file or folder that went away meanwhile is gone, not an
// error. The top that can't be listed or is no folder (ENOTDIR), and
// ctx's end, end the walk with their error. With facts, d's Info is what
// the file was when its folder was read (tree), a little before page.
// Folders aren't always read in the order they are handed out in: a page
// moved from one to another while the walk runs may be in neither, or in
// both.
func (s *Store) walk(ctx context.Context, in storage.Scope, facts bool, page func(p, slug string, d fs.DirEntry) (bool, error)) error {
	if in.Empty() {
		return nil
	}
	if err := in.Valid(s.rules, storage.PagesOnly); err != nil {
		return err
	}
	w := walker{s: s, ctx: ctx, in: in, facts: facts, page: page}
	err := w.tree()
	if err == nil && w.skipped != nil {
		return &storage.Skipped{Entries: w.skipped, Folders: w.folders, Pages: w.pages, Unread: w.unread}
	}
	return err
}

// walker: one walk's state (walk): what it hands pages to, and what it
// skipped.
type walker struct {
	s       *Store
	ctx     context.Context
	in      storage.Scope
	facts   bool // each page's file is looked at as its folder is read
	rootFd  int  // the wiki's folder (openRoot), for tree
	ahead   *readAhead
	page    func(p, slug string, d fs.DirEntry) (bool, error)
	skipped []string
	folders []string // of skipped, the folders it couldn't go into
	pages   []string // of skipped, the pages, by their slugs
	unread  []string // of pages, those whose file couldn't be read
}

// visit: what the walk does at the entry p that is no folder, or at the
// folder p that couldn't be read (d nil), answering as
// filepath.WalkDir's function does (tree).
func (w *walker) visit(p string, d fs.DirEntry, err error) error {
	root := w.s.root
	switch {
	case err != nil && p != root && errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil && p != root:
		w.skipped = append(w.skipped, err.Error())
		if rel, rerr := filepath.Rel(root, p); rerr == nil {
			w.folders = append(w.folders, filepath.ToSlash(rel))
		}
		return filepath.SkipDir
	case err != nil:
		return err
	}
	if err := w.ctx.Err(); err != nil {
		return err
	}
	slug, err := w.s.pageAt(w.in, root, p, d)
	if slug == "" || err != nil {
		return w.skip(slug, err)
	}
	goOn, err := w.page(p, slug, d)
	if err == nil && !goOn {
		return filepath.SkipAll
	}
	return w.skip(slug, err)
}

// rootFolder: nil where the walk's top, root (its entry d), is a
// folder; ENOTDIR where it became a file or a link since Open: that
// is never read as a wiki with no pages.
func rootFolder(root string, d fs.DirEntry) error {
	if d.IsDir() {
		return nil
	}
	return fmt.Errorf("gitstore: the wiki's folder %s is no folder: %w", root, syscall.ENOTDIR)
}

// skip: err, but for a skipEntry of the page slug, which is noted
// (skipped, pages, unread) and the walk goes on.
func (w *walker) skip(slug string, err error) error {
	if err == nil {
		return nil // before sk, which errors.As has allocated for each page
	}
	var sk skipEntry
	if errors.As(err, &sk) {
		w.skipped = append(w.skipped, sk.Error())
		w.pages = append(w.pages, slug)
		if !sk.noFile {
			w.unread = append(w.unread, slug)
		}
		return nil
	}
	return err
}

// skipEntry: a page the walk skips (walk), with why; noFile: what has its
// name is no file, so no text is left out with it.
type skipEntry struct {
	error
	noFile bool
}

// pageAt: the slug of the page at p (d its entry) where the walk hands it
// out; "" where it doesn't, with filepath.SkipDir for a folder it doesn't
// go into (a link is neither page nor folder), or the slug and a
// skipEntry for a page's name on something that is no file.
func (s *Store) pageAt(in storage.Scope, root, p string, d fs.DirEntry) (string, error) {
	if d.Type()&fs.ModeSymlink != 0 {
		return "", nil
	}
	rel, err := relUnder(root, p)
	if err != nil {
		return "", err
	}
	if d.IsDir() {
		if !s.rules.FolderOK(rel) || !in.Enters(rel) {
			return "", filepath.SkipDir
		}
		return "", nil
	}
	slug, ok := strings.CutSuffix(rel, ".md")
	switch {
	case !ok || !s.rules.PageOK(slug) || !in.Covers(slug):
		return "", nil
	case !d.Type().IsRegular():
		return slug, skipEntry{fmt.Errorf("%s: the page's file is no file (%v)", rel, d.Type()), true}
	}
	return slug, nil
}

// relUnder: p's path below root, slashed: the walk joins p to root, so it
// is cut off by prefix (no Rel per entry); filepath.Rel where it isn't
// root and a separator (root "/", or anything unexpected). The cut doesn't
// clean: it relies on root being clean (Open cleans it) and on the walk
// joining clean names to it; a rel with "." or ".." parts would still be
// refused by PageOK.
func relUnder(root, p string) (string, error) {
	if len(p) > len(root) && p[len(root)] == filepath.Separator && p[:len(root)] == root {
		return filepath.ToSlash(p[len(root)+1:]), nil
	}
	rel, err := filepath.Rel(root, p)
	return filepath.ToSlash(rel), err
}

// Names: the walk's slugs, from the folders' entries alone (no stat).
func (s *Store) Names(ctx context.Context, in storage.Scope, see func(slug string) bool) error {
	return s.walk(ctx, in, false, func(_, slug string, _ fs.DirEntry) (bool, error) { return see(slug), nil })
}

// List: the walk's pages, each with one lstat (its entry's Info).
func (s *Store) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	return s.walk(ctx, in, true, func(_, slug string, d fs.DirEntry) (bool, error) {
		st, err := d.Info()
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return true, nil
		case err != nil:
			return true, skipEntry{error: err}
		}
		return see(pageInfo(slug, st)), nil
	})
}

// Texts: the walk's pages, each read, with the facts of the file read,
// below the root opened once, at the first page, for the whole walk
// (readFileIn).
func (s *Store) Texts(ctx context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	rootFd := -1
	defer func() {
		if rootFd >= 0 {
			closeRoot(rootFd)
		}
	}()
	return s.walk(ctx, in, false, func(_, slug string, _ fs.DirEntry) (bool, error) {
		if rootFd < 0 {
			fd, err := openRoot(s.root)
			if err != nil {
				return false, err
			}
			rootFd = fd
		}
		text, st, err := s.readFileIn(rootFd, slug)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return true, nil
		case err != nil:
			return true, skipEntry{error: err}
		}
		return see(pageInfo(slug, st), text), nil
	})
}

// Folders: the folders directly in under ("" the top) that the name rules
// accept and that hold a file somewhere below (holdsFile): one ReadDir,
// and for each folder a walk to its first file. None where under is not
// there or is reached through a link; ErrBadScope where the rules refuse
// it; any other error of the file system the error, never "none".
func (s *Store) Folders(ctx context.Context, under string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !s.rules.FolderOK(under) {
		return nil, fmt.Errorf("%w: the folder %q", storage.ErrBadScope, under)
	}
	dir := filepath.Join(s.root, filepath.FromSlash(under))
	resolved, err := resolveStrictly(dir)
	if err != nil {
		return nil, err
	}
	if resolved != dir {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var out []string
	for _, e := range entries {
		rel := strings.TrimPrefix(under+"/"+e.Name(), "/")
		if !e.IsDir() || !s.rules.FolderOK(rel) {
			continue
		}
		holds, err := s.holdsFile(ctx, filepath.Join(dir, e.Name()), rel)
		if err != nil {
			return nil, err
		}
		if holds {
			out = append(out, rel)
		}
	}
	return out, nil
}

// holdsFile: something that is no folder and no link lies in dir (rel in
// the wiki) or below it (links aren't followed): a folder is there exactly
// when something is in it, as in git. A folder below that the rules refuse
// but CleanRel takes (_assets, _x, .x, a misplaced ~) is looked into for a
// file like any other, so one holding only empty folders holds nothing,
// as in SQLite (settled point 4 of the B6.2 design); one CleanRel refuses
// (an inner repository's .git, a .zone) counts as something there and is
// never read. An error where a folder on the way can't be listed: it may
// hold one.
func (s *Store) holdsFile(ctx context.Context, dir, rel string) (bool, error) {
	found := false
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil && p != dir && errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case p == dir || d.Type()&fs.ModeSymlink != 0:
			return ctx.Err()
		case d.IsDir() && s.rules.CleanRel(rel+filepath.ToSlash(strings.TrimPrefix(p, dir))):
			return ctx.Err()
		}
		found = true
		return filepath.SkipAll
	})
	return found, err
}

// Taken: something lies at rel (a clean rel: CleanRel; an error for any
// other) in the wiki's folder, each part of the way in any case
// (strings.EqualFold, wider than git's ASCII: on disk more names are
// taken, never fewer), each but the last a folder, the last anything (a
// file, a folder, empty or not): whether a space's or a user's name is
// taken (access's FolderLies). A folder on the way that can't be listed
// is the error, never "not taken"; only one that isn't there holds
// nothing.
func (s *Store) Taken(ctx context.Context, rel string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !s.rules.CleanRel(rel) {
		return false, fmt.Errorf("%q: no name the store holds", rel)
	}
	return liesFolded(s.root, strings.Split(rel, "/"))
}

// liesFolded: the path of names lies in dir, each name in any case
// (EqualFold), each but the last a folder (a link is none), the last
// anything (Taken).
func liesFolded(dir string, names []string) (bool, error) {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}
	for _, e := range entries {
		if !strings.EqualFold(e.Name(), names[0]) {
			continue
		}
		if len(names) == 1 {
			return true, nil
		}
		if !e.IsDir() {
			continue
		}
		if lies, err := liesFolded(filepath.Join(dir, e.Name()), names[1:]); lies || err != nil {
			return lies, err
		}
	}
	return false, nil
}
