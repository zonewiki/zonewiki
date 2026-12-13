// The git store's history: its stamp, from the stats of the repository's
// reflog and index (storage plan, piece B4.4b).

package gitstore

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"zonewiki/internal/storage"
)

// Stamp: the history's stamp (RepoStamp) of the wiki's repository.
func (s *Store) Stamp(ctx context.Context) (storage.Stamp, error) {
	return RepoStamp(ctx, s.root)
}

// RepoStamp: the history's stamp of the repository of the wiki in the
// folder dir, from the stats of .git/logs/HEAD and .git/index, which every
// commit, checkout, pull, reset, add and rm writes (Zonewiki's own and a
// terminal's): each one's change time, size and inode (storage.FileStampNumbers). An
// error where there is no reflog (a repository that keeps none, a .git
// that is a file) or a stat fails; an index that isn't there (none made
// yet) is a part of the stamp, not an error. A hand edit of a page moves
// neither file: the caller keys by the page's own stamp too.
func RepoStamp(ctx context.Context, dir string) (storage.Stamp, error) {
	if err := ctx.Err(); err != nil {
		return storage.Stamp{}, err
	}
	log, err := os.Stat(filepath.Join(dir, ".git", "logs", "HEAD"))
	if err != nil {
		return storage.Stamp{}, fmt.Errorf("gitstore: the reflog: %w", err)
	}
	var index [3]int64
	switch st, err := os.Stat(filepath.Join(dir, ".git", "index")); {
	case err == nil:
		index[0], index[1], index[2] = storage.FileStampNumbers(st)
	case !errors.Is(err, fs.ErrNotExist):
		return storage.Stamp{}, fmt.Errorf("gitstore: the index: %w", err)
	}
	a, b, c := storage.FileStampNumbers(log)
	// Six numbers in three: the two change times as they are, the sizes
	// and inodes hashed into the third.
	h := fnv.New64a()
	for _, n := range []int64{b, c, index[1], index[2]} {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(n)))
	}
	return storage.MakeStamp(a, index[0], int64(h.Sum64())), nil
}
