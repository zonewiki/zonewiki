// Where HEAD is, read from git's own files without a process.

package gitrepo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

// fullIDRe: an object's whole id, SHA-1's or SHA-256's.
var fullIDRe = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// HeadID: the branch HEAD names in gitDir ("refs/heads/main", "" where
// HEAD is detached or can't be read) and the id it is at: HEAD's own
// (detached), the branch's file's, or its line's in packed-refs; "" where
// that isn't told: no commit yet, a file that can't be read or is torn,
// reftable. For what must not wait for a git, or can't ask one.
func HeadID(gitDir string) (ref, id string) {
	head, err := os.ReadFile(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return "", ""
	}
	id = strings.TrimSpace(string(head))
	if named, ok := strings.CutPrefix(id, "ref:"); ok {
		ref = strings.TrimSpace(named)
		if !strings.HasPrefix(ref, "refs/") {
			return "", ""
		}
		loose, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(ref)))
		if id = strings.TrimSpace(string(loose)); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			id = packedID(gitDir, ref)
		}
	}
	if !fullIDRe.MatchString(id) {
		return ref, ""
	}
	return ref, id
}

// packedID: ref's id in gitDir's packed-refs, "" where it has none.
func packedID(gitDir, ref string) string {
	packed, _ := os.ReadFile(filepath.Join(gitDir, "packed-refs"))
	for line := range strings.Lines(string(packed)) {
		if id, name, _ := strings.Cut(strings.TrimSpace(line), " "); name == ref {
			return id
		}
	}
	return ""
}
