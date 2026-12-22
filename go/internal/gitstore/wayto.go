// The way to a git store's folder from above its root (WayTo): what
// judgeWay is below the root, for a store found in a folder of another
// (the wiki's data folder), whose way Open would follow.

package gitstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// WayTo: each part of folder (slash-separated) below data judged by an
// lstat, from the top (~, ~/alice, ~/alice/home): there, whether every
// part is; blocked, the first that is a link (link) or a file; err, an
// lstat's error other than not there. A part not there ends the walk
// (nothing below it can be). It follows no link but data itself, and
// opens nothing.
func WayTo(data, folder string) (there bool, blocked string, link bool, err error) {
	p := data
	for _, part := range strings.Split(folder, "/") {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false, "", false, nil
		case err != nil:
			return false, "", false, err
		case fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir():
			return false, p, fi.Mode()&fs.ModeSymlink != 0, nil
		}
	}
	return true, "", false, nil
}
