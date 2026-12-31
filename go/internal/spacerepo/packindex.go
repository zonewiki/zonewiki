// A pack that lost its index: found, told whole or cut short, and indexed
// again (MendPackIndex).

package spacerepo

import (
	"bytes"
	"cmp"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
)

// MendPackIndex: a pack of the repository that lost its index indexed again
// (lostPackIndex), for a start, before anything else writes there. Only
// where git is installed and the repository is there.
func (r Repo) MendPackIndex() error {
	git, err := HistoryGit(r.Dir)
	if err != nil {
		return err
	}
	return r.lostPackIndex(git, true)
}

// lostPackIndex: a pack of the repository that has lost its index (a .pack
// without its .idx, whose objects git passes over, so a user's commit there
// would go unseen): a bulk add or a repack cut off between the pack's
// rename and its index's leaves one, whole (git synced it before the
// rename), and one is there for a moment while either runs. With mend (a
// start, before anything else writes: MendPackIndex) it is indexed again
// (indexPack), said in the log, and one that can't be (cut short or
// damaged: objects lost; a full disk) is an error. Without mend (a naming,
// which may run beside a running Zonewiki) it is an error, nothing written.
// Only a repack's pack before its rename (.tmp-*) that is itself cut short
// (packCut) is passed over in both: nothing can be had from it, and the
// repack took nothing away before the rename. A whole one may hold what a
// power cut took of the loose copies: passed over, the repair of the
// history would give commits up that it has. An error too
// when the packs' folder can't be read. What else lies there (an
// interrupted gc's tmp_pack_*, a stray file), which git calls garbage too,
// is no error.
func (r Repo) lostPackIndex(git []string, mend bool) error {
	dir, entries, err := r.packs(git)
	if err != nil {
		return err
	}
	for _, e := range entries {
		base, ok := strings.CutSuffix(e.Name(), ".pack")
		if !ok || pagedisk.Exists(filepath.Join(dir, base+".idx")) {
			continue
		}
		if err := r.lonePack(git, dir, base, mend); err != nil {
			return err
		}
	}
	return nil
}

// packs: the packs' folder of the repository and what is in it. Where .git
// is a folder and no linked worktree's (commondir) it is .git/objects/pack,
// as git would say, so a start runs no git for it in each space's. Else, and
// where that isn't there (an empty .git, a mount point's), git is asked,
// whose failure is an error; a folder missing where git says it is, is empty.
func (r Repo) packs(git []string) (dir string, entries []os.DirEntry, err error) {
	at := gitFolderIn(r.Dir)
	fi, err := os.Lstat(at)
	_, linked := os.Lstat(filepath.Join(at, "commondir"))
	if err == nil && fi.IsDir() && errors.Is(linked, fs.ErrNotExist) {
		dir = filepath.Join(at, "objects", "pack")
		if entries, err = os.ReadDir(dir); err == nil {
			return dir, entries, nil
		}
	}
	got := r.RunGit(append(git, "rev-parse", "--git-path", "objects/pack")...)
	dir = strings.TrimSpace(got.Stdout)
	if got.Code != 0 || dir == "" {
		return "", nil, fmt.Errorf("git can't find the wiki's objects, to see whether its history had users: %s", strings.TrimSpace(got.Stderr))
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(r.Dir, dir)
	}
	entries, err = os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", nil, fmt.Errorf("the wiki's history can't be read, to see whether it had users: %v", err)
	}
	return dir, entries, nil
}

// lonePack: lostPackIndex of one pack without its index, base.pack in the
// packs' folder dir.
func (r Repo) lonePack(git []string, dir, base string, mend bool) error {
	pack := filepath.Join(dir, base+".pack")
	cut, err := r.packCut(git, pack)
	switch {
	case err != nil:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), and whether it is whole can't be told (%v): "+
			"mend that and start again", pack, err)
	case cut && strings.HasPrefix(base, ".tmp-"):
		if mend {
			oplog.Logf("the wiki's git repository has a pack (%s) that is cut short: a repack stopped before it took "+
				"anything away left it, so the start goes on without it", pack)
		}
		return nil
	case !mend:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which git can't read, "+
			"so its history can't say whether it had users: try again (a bulk add may be writing it), "+
			"start Zonewiki, whose start indexes it again, or restore the repository from a backup", pack)
	case cut:
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which is cut short or damaged: "+
			"its objects are lost; restore the repository from a backup", pack)
	}
	oplog.Logf("the wiki's git repository has a pack without its index (%s), as a bulk add or a repack cut off leaves one: git indexes it again", pack)
	if err := r.indexPack(git, dir, base); err != nil {
		return fmt.Errorf("the wiki's git repository has a pack without its index (%s), which is whole, but git couldn't index it again (%v): "+
			"mend that and start again", pack, err)
	}
	return nil
}

// indexPack: the index of the pack base.pack in the packs' folder dir,
// made from the pack alone: beside the repository's objects git compares
// each with its loose copy, and stops at one a power cut left empty, which
// the pack makes up for. So git is told its objects are in dir, where it
// finds none. The index gets its name once it is whole, as one cut short
// under it would be taken for the pack's; until then it has one without
// .idx, which neither git nor the repair of a history (MendHistory) reads
// as an index, and which is written over by the next start or goes with
// git's own temp files.
func (r Repo) indexPack(git []string, dir, base string) error {
	temp := filepath.Join(dir, "tmp_idx_zonewiki")
	got := r.RunGitEnv(history.PackTimeout, "", []string{"GIT_OBJECT_DIRECTORY=" + dir},
		append(git, "index-pack", "--no-rev-index", "-o", temp, filepath.Join(dir, base+".pack"))...)
	if got.Code != 0 {
		return errors.New(cmp.Or(strings.TrimSpace(got.Stderr), fmt.Sprintf("git ended with code %d", got.Code)))
	}
	return os.Rename(temp, filepath.Join(dir, base+".idx"))
}

// packCut: whether the pack's own bytes prove it cut short or damaged: it
// doesn't end in the checksum of what is before it, SHA-1's or SHA-256's as
// the repository's object format says, or is too short to have one. An
// error where that can't be told.
func (r Repo) packCut(git []string, pack string) (bool, error) {
	format := r.RunGit(append(git, "rev-parse", "--show-object-format")...)
	sum, ok := map[string]hash.Hash{"sha1": sha1.New(), "sha256": sha256.New()}[strings.TrimSpace(format.Stdout)]
	if format.Code != 0 || !ok {
		return false, fmt.Errorf("git doesn't say which checksum its packs have: %s", strings.TrimSpace(format.Stdout+format.Stderr))
	}
	f, err := os.Open(pack)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }() // read only
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false, errors.Join(err, fmt.Errorf("%s is no file", pack))
	}
	if info.Size() < int64(sum.Size()) {
		return true, nil
	}
	end := make([]byte, sum.Size())
	if _, err := io.CopyN(sum, f, info.Size()-int64(len(end))); err != nil {
		return false, err
	}
	if _, err := io.ReadFull(f, end); err != nil {
		return false, err
	}
	return !bytes.Equal(end, sum.Sum(nil)), nil
}
