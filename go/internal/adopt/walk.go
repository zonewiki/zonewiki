// The walk of the source's .git behind Check's gitdir row and the disk
// row's sum, and what the staged head's listing shares with it (TreeRefusals).

package adopt

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// walkGit: the gitdir row of every entry of the source's .git, none
// followed: no symlink or special file, whose content git would read from
// elsewhere, and none that can't be read; the bytes of the files in
// .git/objects.
func (c *checker) walkGit() (objects int64) {
	var other []string
	_ = filepath.WalkDir(c.git, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(c.dir, p)
		rel = filepath.ToSlash(rel)
		var info fs.FileInfo
		if err == nil {
			info, err = d.Info()
		}
		switch {
		case err != nil:
			c.refuse("gitdir", "can't read %s: %v", rel, err)
		case d.IsDir():
		case !d.Type().IsRegular():
			other = append(other, rel)
		case strings.HasPrefix(rel, ".git/objects/"):
			objects += info.Size()
		}
		return nil
	})
	if len(other) > 0 {
		c.refuse("gitdir", "a symlink or special file in .git, whose content git would read from elsewhere: %s", shown(other))
	}
	return objects
}

// keptAtTop: whether name, at the tree's top, is one Zonewiki keeps for
// itself, in any case: the tasks' folder, the format's file, or a name
// the store keeps (.zone as any file system reads it: storage's
// CleanRel).
func keptAtTop(name string) bool {
	return strings.EqualFold(name, taskfiles.DirName) || strings.EqualFold(name, store.OldFormatFileName) ||
		!storage.NameRules{BelowTop: true}.CleanRel(name)
}

// shown: paths as a refusal names them: at most shownMax, then how many
// more.
func shown(paths []string) string {
	if len(paths) <= shownMax {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:shownMax], ", "), len(paths)-shownMax)
}
