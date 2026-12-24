// The files of a repository's folder held against a tree's blobs, without
// git's index, config, ignore rules or attributes.

package history

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
)

// FilesUnlike: how the files below the folder dir, its .git left out, differ
// from the blobs want (a slash path's SHA-1 id): more, those want has no path
// of (links and special files too), and other, those with other bytes than
// their blob ("a.md changed") and those not there ("a.md missing"), each in
// the paths' order. An error where a folder or file can't be read. A file's
// mode and an empty folder aren't told.
func FilesUnlike(dir string, want map[string]string) (more, other []string, err error) {
	want = maps.Clone(want)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case err != nil:
			return err
		case d.IsDir() && rel == ".git":
			return fs.SkipDir
		case d.IsDir():
			return nil
		}
		id, ok := want[rel]
		if !ok {
			more = append(more, rel)
			return nil
		}
		delete(want, rel)
		same := false
		if d.Type().IsRegular() {
			same, err = isBlob(p, id)
		}
		if !same {
			other = append(other, rel+" changed")
		}
		return err
	})
	for _, rel := range slices.Sorted(maps.Keys(want)) {
		other = append(other, rel+" missing")
	}
	return more, other, err
}

// isBlob: whether the file p holds the bytes of git's blob id (SHA-1).
func isBlob(p, id string) (bool, error) {
	f, err := os.Open(p)
	if err != nil {
		return false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false, err
	}
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", fi.Size())
	_, err = io.Copy(h, f) // an upload may be large
	return err == nil && hex.EncodeToString(h.Sum(nil)) == id, err
}
