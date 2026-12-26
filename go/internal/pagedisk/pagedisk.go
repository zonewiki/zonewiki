// Package pagedisk is the pages' files as the disk has them: a path's links
// followed, whether something is there, a file's text, the walk's steps. It
// asks no one's access and writes nothing: the wiki decides who may reach
// a path before it calls in here. What needs no disk is package pagefiles's.

package pagedisk

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// ResolvePath: p cleaned, its symlinks followed as far as the path exists.
func ResolvePath(p string) string {
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	dir, base := filepath.Split(p)
	if dir == "" || filepath.Clean(dir) == p {
		return p
	}
	return filepath.Join(ResolvePath(filepath.Clean(dir)), base)
}

// Exists: something is at the path p, a symlink's target included; false
// also where that can't be told (no permission, a broken symlink).
func Exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// IsDir: path is a folder, or a symlink to one; false where it can't be
// told.
func IsDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// ReadText: a file's text, its line ends as "\n".
func ReadText(p string) (string, error) {
	b, err := os.ReadFile(p)
	return pagefiles.Newlines(string(b)), err
}

// CurrentText is the page's text, nil when the file isn't there.
func CurrentText(path string) (*string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	s := pagefiles.Newlines(string(b))
	return &s, nil
}

// WalkPagesFolder: whether WalkPages goes into the folder at p (rel, its
// path in the wiki; name, its own): filepath.SkipDir
// where it doesn't. A "~" where none belongs (place.UserMarkPlaced) isn't
// gone into either, but marked where it holds a page.
func WalkPagesFolder(p, rel, name, under string, marked func(rel string)) error {
	switch {
	case under != "" && !strings.HasPrefix(rel+"/", under+"/") && !strings.HasPrefix(under, rel+"/"):
		return filepath.SkipDir
	case strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || !pagefiles.PagePart(name):
		return filepath.SkipDir
	case !place.UserMarkPlaced(rel):
		if marked != nil && holdsPage(p) {
			marked(rel + "/")
		}
		return filepath.SkipDir
	}
	return nil
}

// WalkPagesFile: the file at p (rel, its path in the wiki; name, its own)
// handed to page or marked as WalkPages does;
// filepath.SkipAll where page ends the walk.
func WalkPagesFile(p, rel, name, under string, page func(pagefiles.PageFile) bool, marked func(rel string)) error {
	slug, ok := strings.CutSuffix(rel, ".md")
	switch {
	case !ok || !pagefiles.PagePart(strings.TrimSuffix(name, ".md")) || under != "" && !strings.HasPrefix(slug, under+"/"):
	case place.UserMarkPlaced(slug):
		if !page(pagefiles.PageFile{Path: p, Slug: slug}) {
			return filepath.SkipAll
		}
	case marked != nil:
		marked(rel)
	}
	return nil
}

// holdsPage: the folder dir holds a page's file, in it or deeper, as
// IterPages would walk them but for the folder's name: no symlink, nothing
// in Zonewiki's own or hidden folders.
func holdsPage(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || p == dir:
		case d.Type()&fs.ModeSymlink != 0:
		case d.IsDir() && (strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".")):
			return filepath.SkipDir
		case !d.IsDir() && strings.HasSuffix(d.Name(), ".md"):
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}
