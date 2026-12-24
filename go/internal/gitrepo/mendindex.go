// A repository's index (git's list of its files) that a power cut damaged,
// built anew: git syncs none (syncPairs), and with a damaged one no commit
// goes through.

package gitrepo

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// MendIndex builds .git/index anew from the last commit where git says it
// is damaged (indexDamage), or where it is missing, and says what it did,
// or why it couldn't; "" where there was nothing to do. No file of the
// working tree is changed, so what isn't committed yet shows as
// uncommitted. The damaged one is kept as index.damaged, in place of an
// earlier one. Any other fault is left to whatever git call meets it.
// Nothing is done beside an index.lock: its git may be writing the index.
// The new index is written whole beside the old one first, so a run
// stopped anywhere here leaves a damaged or a missing one, which the next
// mends. For a start, before Zonewiki's git writes there.
func (r Repo) MendIndex(ctx context.Context, timeout time.Duration) (said string) {
	index := filepath.Join(r.Dir, ".git", "index")
	if _, err := os.Lstat(index + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	was, kept := "missing", ""
	if b, err := os.ReadFile(index); err == nil {
		if was = r.indexDamage(ctx, timeout, b); was == "" {
			return ""
		}
		kept = index + ".damaged"
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	made := index + ".new"
	for _, left := range []string{made, made + ".lock"} { // a stopped run's: no other git writes these
		_ = os.Remove(left)
	}
	res := r.Run(ctx, Call{Timeout: timeout, Env: []string{"LC_ALL=C", "GIT_INDEX_FILE=.git/index.new"}}, "read-tree", "HEAD")
	if kept == "" && strings.Contains(res.Stderr, "Not a valid object name HEAD") {
		return "" // no commit yet, so no index either
	}
	var err error
	if res.Code != 0 {
		err = errors.New(strings.TrimSpace(res.Stderr))
	}
	if err == nil && kept != "" {
		err = os.Rename(index, kept)
	}
	if err == nil {
		err = os.Rename(made, index)
	}
	if err != nil {
		return fmt.Sprintf("git's index %s is %s and could not be built anew (%v): saves there may not be committed until it is", index, was, err)
	}
	if kept != "" {
		was += ", now kept as " + kept
	}
	return fmt.Sprintf("built git's index %s anew from the last commit (it was %s): files changed since show as uncommitted, "+
		"and what was only staged with git has to be staged again", index, was)
}

// indexDamage: git's words for why it can't read its index, whose bytes
// are b; "" where it can, or says anything else (a missing object, no
// memory, a timeout). An index that ends in its own checksum is whole, and
// git isn't asked, so a healthy one costs no git call. git itself
// compares the checksum only in fsck: any other call takes an index cut
// short for a whole one, and the next commit fails. One without a checksum
// (index.skipHash) any call reads as well as fsck, which would read all
// objects for it each time.
func (r Repo) indexDamage(ctx context.Context, timeout time.Duration, b []byte) string {
	ask := []string{"fsck", "--cache", "--connectivity-only", "--no-dangling", "--no-reflogs", "--no-progress", "HEAD^{tree}"}
	for _, h := range []hash.Hash{sha1.New(), sha256.New()} {
		end := max(len(b)-h.Size(), 0)
		h.Write(b[:end])
		if bytes.Equal(b[end:], h.Sum(nil)) {
			return ""
		}
		if bytes.Equal(b[end:], make([]byte, h.Size())) {
			ask = []string{"ls-files", "--", ".git"} // names no file: git tracks none there
		}
	}
	said := r.Run(ctx, Call{Timeout: timeout, Env: []string{"LC_ALL=C"}}, ask...).Stderr
	for _, words := range []string{"index file corrupt", "index file smaller than expected"} {
		if strings.Contains(said, words) {
			return "damaged: " + words
		}
	}
	return ""
}
