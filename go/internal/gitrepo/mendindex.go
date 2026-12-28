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
	"zonewiki/internal/atomicfile"
)

// MendIndex builds .git/index anew from the last commit where git says it
// is damaged (indexDamage), or where it is missing, and says what it did,
// or why it couldn't, or that it left one that may be damaged; "" where
// there was nothing to do. No file of the working tree is changed, so what
// isn't committed yet shows as uncommitted. The damaged one is kept
// (buildIndex). Any other fault is left to whatever git call meets it.
// Nothing is done beside an index.lock: its git may be writing the index.
// The new index is written whole beside the old one first, so a run
// stopped anywhere here leaves a damaged or a missing one, which the next
// mends. For a start, before Zonewiki's git writes there.
func (r Repo) MendIndex(ctx context.Context, timeout time.Duration) (said string) {
	index := filepath.Join(r.Dir, ".git", "index")
	if _, err := os.Lstat(index + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	was := "missing"
	if b, err := os.ReadFile(index); err == nil {
		var left string
		if was, left = r.indexDamage(ctx, timeout, b); was == "" {
			return left
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	said, _ = r.buildIndex(ctx, timeout, index, was) // one not built is as it was: the next start mends it
	return said
}

// buildIndex: git's index at index built anew from the last commit, the old
// one, which was was ("missing", or its damage), kept as index.damaged, and
// what it did in words, or why it couldn't (not ok).
func (r Repo) buildIndex(ctx context.Context, timeout time.Duration, index, was string) (said string, ok bool) {
	made := index + ".new"
	_ = os.Remove(made + ".lock") // a stopped run's: no other git writes this one
	res := r.Run(ctx, Call{Timeout: timeout, Env: []string{"LC_ALL=C", "GIT_INDEX_FILE=.git/index.new"}}, "read-tree", "HEAD")
	if was == "missing" && strings.Contains(res.Stderr, "Not a valid object name HEAD") {
		return "", true // no commit yet, so no index either
	}
	var err error
	if res.Code != 0 {
		err = errors.New(strings.TrimSpace(res.Stderr))
	}
	if err == nil && was != "missing" {
		var kept string
		if kept, err = renameFree(index, index+".damaged"); err == nil {
			was = keptAs(was, kept)
		} else if errors.Is(err, fs.ErrNotExist) { // indexAside's
			err = nil
		}
	}
	if err == nil {
		err = os.Rename(made, index)
	}
	if err != nil {
		return fmt.Sprintf("git's index %s is %s and could not be built anew (%v): saves there may not be committed until it is; "+
			"if nothing was ever committed there, stop Zonewiki and any git there, move that file away and start again, else mend what git names first", index, was, err), false
	}
	return fmt.Sprintf("built git's index %s anew from the last commit (it was %s): files changed since show as uncommitted, "+
		"and what was only staged with git has to be staged again", index, was), true
}

// keptAs: was, and the name an index is kept by.
func keptAs(was, kept string) string { return was + ", now kept as " + kept }

// indexAside puts the index aside as index.damaged, on disk, and gives the
// name it has there; "": there was none. Where the disk refuses the sync, the
// next start looks again, and unsynced says so.
func (m *historyMend) indexAside() (kept, unsynced string, err error) {
	index := m.path("index")
	kept, err = renameFree(index, index+".damaged")
	if errors.Is(err, fs.ErrNotExist) {
		return "", "", nil
	} else if err != nil {
		return "", "", err
	}
	if err := atomicfile.SyncDirs(m.path(), index); err != nil {
		m.undone = true
		unsynced = fmt.Sprintf(" (the index put aside is not known to be on disk: %v)", err)
	}
	return kept, unsynced, nil
}

// indexBack puts an index back that lies at kept ("": there was none), not
// over another.
func (m *historyMend) indexBack(kept string) error {
	if kept == "" {
		return nil
	}
	index := m.path("index")
	if _, err := os.Lstat(index); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the index that was %s stays at %s: another is there, or that can't be told (%v)", index, kept, err)
	}
	return os.Rename(kept, index)
}

// indexAnew: the index, which was was, built anew from the last commit (put
// aside as kept already, or "": still there); where git can't, the old one is
// put back, and that noted.
func (m *historyMend) indexAnew(was, kept string) (said string) {
	if kept != "" {
		was = keptAs(was, kept)
	}
	said, ok := m.buildIndex(m.ctx, m.timeout, m.path("index"), was)
	if !ok {
		m.undone = true
		if err := m.indexBack(kept); err != nil {
			said += fmt.Sprintf("; %v", err)
		}
	}
	return said
}

// renameFree renames from to to, or where that is taken to the first free
// name of to.1, to.2 and so on: nothing kept before is written over.
func renameFree(from, to string) (name string, err error) {
	name = to
	for n := 1; ; n++ {
		if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return name, os.Rename(from, name)
		} else if err != nil {
			return "", err
		}
		name = fmt.Sprintf("%s.%d", to, n)
	}
}

// ownSum: the length of the checksum of its own that b, an index of git's,
// ends in; 0 where it doesn't.
func ownSum(b []byte) int {
	for _, h := range []hash.Hash{sha1.New(), sha256.New()} {
		end := max(len(b)-h.Size(), 0)
		h.Write(b[:end])
		if bytes.Equal(b[end:], h.Sum(nil)) {
			return h.Size()
		}
	}
	return 0
}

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
	if ownSum(b) > 0 {
		return "", ""
	}
	ask := []string{"fsck", "--cache", "--connectivity-only", "--no-dangling", "--no-reflogs", "--no-progress", "HEAD^{tree}"}
	if bytes.HasSuffix(b, make([]byte, sha1.Size)) {
		ask = []string{"ls-files", "-s"}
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
				return "damaged: a file without an object id", ""
			}
		}
		return "", ""
	}
	return "", fmt.Sprintf("git's index %s may be damaged and was left as it is: git %s ended with code %d (%s); if saves there aren't "+
		"committed, mend a fault git names first, or else stop Zonewiki and any git there, move that file and any index.lock beside it "+
		"away and start again: a missing one is built anew",
		filepath.Join(r.Dir, ".git", "index"), ask[0], res.Code, cmp.Or(strings.TrimSpace(res.Stderr), "it said nothing"))
}
