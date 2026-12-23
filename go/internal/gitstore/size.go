// Size in the git store (storage.Store's): the bytes of every file of the
// wiki's folder, but its own folders at the top (.git, .zone, a file
// system's lost+found at the wiki's top: what the rules' CleanRel refuses), with every error
// of the walk kept: never a smaller figure where a folder can't be read.

package gitstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
	"zonewiki/internal/storage"
)

// Size: the bytes of the wiki's files (SizeOf).
func (s *Store) Size(ctx context.Context) (int64, error) {
	return sizeOf(ctx, s.root, ownFolders(s.rules))
}

// SizeOf: the bytes of the regular files under the wiki's folder dir
// (its links followed once, as Open's): a link counts nothing, a file
// gone meanwhile nothing; an entry that can't be read, or ctx's end, is
// the error, never a smaller figure (storage-max's room).
func SizeOf(ctx context.Context, dir string) (int64, error) {
	return sizeAt(ctx, dir, ownFolders(storage.NameRules{})) // the wiki's folder: its top
}

// SizeBeside: SizeOf of what lies in the wiki's folder dir beside its
// stores: without the files and folders kept names (by their rel in dir),
// and without any history (.git), whosever.
func SizeBeside(ctx context.Context, dir string, kept func(rel string) bool) (int64, error) {
	own := ownFolders(storage.NameRules{})
	return sizeAt(ctx, dir, func(rel string) bool { return own(rel) || path.Base(rel) == ".git" || kept(rel) })
}

// sizeAt: sizeOf of the folder dir, its links followed once.
func sizeAt(ctx context.Context, dir string, out func(rel string) bool) (int64, error) {
	abs, err := filepath.Abs(dir)
	if err == nil {
		abs, err = resolveStrictly(abs)
	}
	if err != nil {
		return 0, fmt.Errorf("gitstore: the wiki's size: %w", err)
	}
	return sizeOf(ctx, abs, out)
}

// ownFolders: whether a rel is one at the top that rules' CleanRel refuses.
func ownFolders(rules storage.NameRules) func(rel string) bool {
	return func(rel string) bool { return !strings.Contains(rel, "/") && !rules.CleanRel(rel) }
}

// sizeOf: SizeOf of root, its links already followed, what out names (by
// its rel in root) left out.
func sizeOf(ctx context.Context, root string, out func(rel string) bool) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil && p != root && errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case p == root:
			return errors.Join(rootFolder(root, d), ctx.Err())
		case out(filepath.ToSlash(strings.TrimPrefix(p[len(root):], string(filepath.Separator)))):
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		case d.IsDir():
			return ctx.Err()
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("gitstore: the wiki's size can't be told: %w", err)
	}
	return total, nil
}
