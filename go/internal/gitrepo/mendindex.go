// A repository's index (git's list of its files) that a power cut damaged,
// built anew: git syncs none (syncPairs), and with a damaged one no commit
// goes through.

package gitrepo

import (
	"bytes"
	"cmp"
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
// or why it couldn't, or that it left one that may be damaged; "" where
// there was nothing to do. No file of the working tree is changed, so what
// isn't committed yet shows as uncommitted. The damaged one is kept as
// index.damaged (keepDamagedAs). Any other fault is left to whatever git
// call meets it.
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
		var left string
		if was, left = r.indexDamage(ctx, timeout, b); was == "" {
			return left
		}
		kept = keepDamagedAs(index, was, b)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	return r.buildIndex(ctx, timeout, index, was, kept)
}

// buildIndex: git's index at index built anew from the last commit, the old
// one, which was was ("missing", or its damage), moved to kept ("": not
// kept), and what it did in words, or why it couldn't.
func (r Repo) buildIndex(ctx context.Context, timeout time.Duration, index, was, kept string) (said string) {
	made := index + ".new"
	_ = os.Remove(made + ".lock") // a stopped run's: no other git writes this one
	res := r.Run(ctx, Call{Timeout: timeout, Env: []string{"LC_ALL=C", "GIT_INDEX_FILE=.git/index.new"}}, "read-tree", "HEAD")
	if was == "missing" && strings.Contains(res.Stderr, "Not a valid object name HEAD") {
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
		return fmt.Sprintf("git's index %s is %s and could not be built anew (%v): saves there may not be committed until it is; "+
			"if nothing was ever committed there, stop Zonewiki and any git there, move that file away and start again, else mend what git names first", index, was, err)
	}
	if kept != "" {
		was += ", now kept as " + kept
	}
	return fmt.Sprintf("built git's index %s anew from the last commit (it was %s): files changed since show as uncommitted, "+
		"and what was only staged with git has to be staged again", index, was)
}

// keepDamagedAs: where the damaged index, its damage was and its bytes b,
// is kept: index.damaged, also in place of one kept before; but that one,
// which may list what was only staged, stays ("") where this one is empty,
// only zeros or one the mending built itself, cut short (noObjectID).
func keepDamagedAs(index, was string, b []byte) string {
	kept := index + ".damaged"
	if was == noObjectID || len(bytes.Trim(b, "\x00")) == 0 {
		if _, err := os.Lstat(kept); !errors.Is(err, fs.ErrNotExist) {
			return ""
		}
	}
	return kept
}

// noObjectID: indexDamage's word for an index cut short where it ends in
// zeros. Only one that holds no file times does, as the mending builds it;
// it lists what was only staged just where that was after the mending and
// before the next save.
const noObjectID = "damaged: a file without an object id"

// indexDamage: git's words for why it can't read its index, whose bytes
// are b; "" where it can. Where git fails without saying that (a timeout,
// no HEAD; on some damage it crashes) damage is "" too, and left is the
// log's line about it. An index that ends in its own checksum is whole, and
// git isn't asked, so a healthy one costs no git call. git itself
// compares the checksum only in fsck: any other call takes an index cut
// short for a whole one, and the next commit fails. One without a checksum
// (index.skipHash) any call reads as well as fsck, which would read all
// objects for it each time, and fail where one is missing; but one the
// mending built, which holds no file times, can end in zeros too where it
// is cut short, and git then reads files without an object id out of it.
func (r Repo) indexDamage(ctx context.Context, timeout time.Duration, b []byte) (damage, left string) {
	ask := []string{"fsck", "--cache", "--connectivity-only", "--no-dangling", "--no-reflogs", "--no-progress", "HEAD^{tree}"}
	for _, h := range []hash.Hash{sha1.New(), sha256.New()} {
		end := max(len(b)-h.Size(), 0)
		h.Write(b[:end])
		if bytes.Equal(b[end:], h.Sum(nil)) {
			return "", ""
		}
		if bytes.Equal(b[end:], make([]byte, h.Size())) {
			ask = []string{"ls-files", "-s"}
		}
	}
	res := r.Run(ctx, Call{Timeout: timeout, Env: []string{"LC_ALL=C"}}, ask...)
	for _, words := range []string{"index file corrupt", "index file smaller than expected"} {
		if strings.Contains(res.Stderr, words) {
			return "damaged: " + words, ""
		}
	}
	if res.Code == 0 {
		for line := range strings.Lines(res.Stdout) { // of ls-files alone: "mode id stage\tpath"
			if f := strings.Fields(line); len(f) > 1 && strings.Trim(f[1], "0") == "" {
				return noObjectID, ""
			}
		}
		return "", ""
	}
	return "", fmt.Sprintf("git's index %s may be damaged and was left as it is: git %s ended with code %d (%s); if saves there aren't "+
		"committed, mend a fault git names first, or else stop Zonewiki and any git there, move that file and any index.lock beside it "+
		"away and start again: a missing one is built anew",
		filepath.Join(r.Dir, ".git", "index"), ask[0], res.Code, cmp.Or(strings.TrimSpace(res.Stderr), "it said nothing"))
}
