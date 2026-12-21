// The folder's fingerprint (design-8 4.4, check F5): cheap to take again
// under the settings lock at A8, so the lock is held for it and the
// renames, not for Compare's hashing of a large tree.

package adopt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"time"

	"zonewiki/internal/storage"
)

// Fingerprint: one string that changes when anything Compare or the stage
// read of folder changes: every path below its top but .git with its
// kind, modification time, and change time, size and inode
// (storage.FileStampNumbers); the bytes of .git/HEAD, of the branch's
// loose ref and of packed-refs.
// Taken before Compare and again under the lock: where the two differ,
// the folder changed after it was compared. An entry written in the last
// racyWindow refuses, as its next write might keep every stamp. An error where an entry or
// one of those files can't be read, or HEAD names no branch: never a
// fingerprint of less.
func Fingerprint(folder string) (string, error) {
	f, err := fingerprintTree(os.DirFS(folder), time.Now())
	if err != nil {
		return "", fmt.Errorf("%s: %w", folder, err)
	}
	return f, nil
}

// fingerprintTree: Fingerprint of the tree fsys.
func fingerprintTree(fsys fs.FS, now time.Time) (string, error) {
	h := sha256.New()
	if err := stampTree(h, fsys, now); err != nil {
		return "", err
	}
	gitDir, err := fs.Sub(fsys, ".git")
	if err != nil {
		return "", err
	}
	if err := stampHead(h, gitDir); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// racyWindow: how long after a file's last write its stamps are not yet
// trusted: on a file system whose clock ticks coarsely (jiffies; whole
// seconds, two on FAT) a second write in the same tick keeps mtime,
// ctime, size and inode, so a fingerprint taken then would not see it
// (git's racy rule).
const racyWindow = 2 * time.Second

// stampTree: every path of fsys but its top .git, a line each with its
// kind, mtime, and change time, size and inode, written to w; an error
// where an entry was written less than racyWindow before now.
func stampTree(w io.Writer, fsys fs.FS, now time.Time) error {
	trusted := now.Add(-racyWindow).UnixNano()
	return fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if rel == ".git" && d.IsDir() {
			return fs.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		a, b, c := storage.FileStampNumbers(info)
		if info.ModTime().UnixNano() >= trusted || a >= trusted {
			return fmt.Errorf("%s was written just now: run again once nothing writes in the folder", rel)
		}
		_, err = fmt.Fprintf(w, "%q %v %d %d %d %d\n", rel, info.Mode().Type(), info.ModTime().UnixNano(), a, b, c)
		return err
	})
}

// stampHead: the bytes of HEAD in gitDir, of the branch's loose ref it
// names and of packed-refs, written to w; an error where HEAD
// names no branch or one of them can't be read (a missing ref or
// packed-refs is written as absent).
func stampHead(w io.Writer, gitDir fs.FS) error {
	head, err := fs.ReadFile(gitDir, "HEAD")
	if err != nil {
		return err
	}
	branch, ok := strings.CutPrefix(strings.TrimSuffix(string(head), "\n"), "ref: refs/heads/")
	if !ok || !branchName(branch) {
		return fmt.Errorf("git's HEAD names no branch Zonewiki reads (%q)", head)
	}
	ref := "refs/heads/" + branch
	fmt.Fprintf(w, "HEAD %x\n", sha256.Sum256(head))
	for _, name := range []string{ref, "packed-refs"} {
		b, err := fs.ReadFile(gitDir, name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(w, "%s absent\n", name)
		case err != nil:
			return err
		default:
			fmt.Fprintf(w, "%s %d %x\n", name, len(b), sha256.Sum256(b))
		}
	}
	return nil
}

// branchName: whether name, below refs/heads/, is a branch git's
// check-ref-format allows and Zonewiki reads as a path: no space or
// control character, none of ~^:?*[\, no "..", "@{", "//", no part
// starting with "." or ending in ".lock", not ending in "/" or ".".
func branchName(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, "~^:?*[\\") || strings.Contains(name, "..") || strings.Contains(name, "@{") {
		return false
	}
	for _, c := range []byte(name) {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}
