// Whether something may be removed from a repository: left to its owner, or
// another git's gc or unfinished pack there.

package gitrepo

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// gcExpires: how old another git's gc.pid or maintenance.lock is before it
// counts as left behind: git gc's own time.
const gcExpires = 12 * time.Hour

// gcRuns: an error, which names the file, while another git's gc or
// maintenance runs in the repository: by the gc.pid of a git gc, or the
// lock of a git maintenance run, which git starts by itself after a commit
// by hand, and which writes no gc.pid (Zonewiki's own git calls start none:
// baseEnv).
func (r Repo) gcRuns() error {
	for _, name := range []string{"gc.pid", "objects/maintenance.lock"} {
		if err := r.gcHolds(name); err != nil {
			return err
		}
	}
	return nil
}

// gcHolds: gcRuns by one file, name in the repository's .git, as git gc
// itself goes by its gc.pid: one there and not older than gcExpires, whatever
// process it names, which may be a container's or another machine's. One of a
// time to come counts too, as for git, however far: a gc may run whose clock
// is ahead of this one, or was until it was set back, and packs dropped beside
// it can cost the history; a file left behind costs only the pruning and the
// joins till someone removes it. One that can't be looked at is an error as
// well, never "nobody runs".
func (r Repo) gcHolds(name string) error {
	path := filepath.Join(r.Dir, ".git", name)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("whether a git gc or maintenance runs can't be told: %w", err)
	}
	age := time.Since(info.ModTime())
	if age > gcExpires {
		return nil
	}
	if age < -time.Minute {
		return fmt.Errorf("a git gc or maintenance may run: %s is dated in the future (%s); if none runs, remove it", path, info.ModTime().Format(time.RFC3339))
	}
	return fmt.Errorf("a git gc or maintenance runs, or was stopped less than %s ago (%s)", gcExpires, path)
}

// ErrLeftAlone: the repository is one Zonewiki leaves alone (LeftAlone).
var ErrLeftAlone = errors.New("the repository is left to its owner")

// LeftAlone: ErrLeftAlone, with why, where Zonewiki packs, joins, prunes and
// removes nothing in the repository: one whose objects are kept elsewhere
// (ownObjects) belongs to a person, whose own git gc sees to it, as adopt
// takes none either; and where
// extensions.preciousObjects is set its owner forbids git to remove objects,
// as others may borrow them, which git's own prune and repack -d heed, but
// not the repack without -d and the removals (Drop) of Zonewiki's. git goes by
// .git/config alone for it, so a true counts wherever it stands there or in a
// file it includes, whatever that or config.worktree says after it.
// Zonewiki's commits go there all the same. Another error where it can't be
// told; nil for any other.
func (r Repo) LeftAlone() error {
	if err := r.ownObjects(); err != nil {
		return err
	}
	// --local fails where git doesn't take .git for a repository (an empty HEAD
	// after a power cut, an extension it doesn't know) and so passes over its
	// config. The version, which git init writes, is asked along: without it
	// the config is lost or emptied, and what it forbade isn't known.
	res := quiet(r.Run(context.Background(), Call{Timeout: time.Minute}, "config", "--local", "--includes", "--type=bool", "--get-regexp", `^(core\.repositoryformatversion|extensions\.preciousobjects)$`))
	set := strings.Split(strings.TrimSpace(res.Stdout), "\n")
	version := slices.ContainsFunc(set, func(line string) bool { return strings.HasPrefix(line, "core.repositoryformatversion ") })
	switch {
	case res.Code == 0 && slices.Contains(set, "extensions.preciousobjects true"):
		return fmt.Errorf("%w: it has extensions.preciousObjects, so no object may be removed", ErrLeftAlone)
	case res.Code != 0 || !version:
		return fmt.Errorf("whether objects may be removed (extensions.preciousObjects) can't be told: %s",
			cmp.Or(strings.TrimSpace(res.Stderr), ".git/config is lost or cut, it has no core.repositoryformatversion"))
	}
	return nil
}

// ownObjects: nil where the repository's objects lie in its own .git;
// ErrLeftAlone, with why, where they are or may be another repository's too,
// whose commits reach what none here does, so that a prune here would take
// them: .git is a file (a linked worktree's, a submodule's) or a link, it
// has a commondir (a linked worktree's git folder), or objects, or a folder in
// it (pack, a loose one), is a link (git-new-workdir's). Alternates are no
// such thing: git removes nothing there. Another error where it can't be told.
func (r Repo) ownObjects() error {
	const cantTell = "whether the repository's objects are its own can't be told: %w"
	folder := func(dir string) error {
		if st, err := os.Lstat(dir); err != nil {
			return fmt.Errorf(cantTell, err)
		} else if !st.IsDir() {
			return fmt.Errorf("%w: %s is no folder of its own, but a file or a link", ErrLeftAlone, dir)
		}
		return nil
	}
	git := filepath.Join(r.Dir, ".git")
	if err := folder(git); err != nil {
		return err
	}
	if _, err := os.Lstat(filepath.Join(git, "commondir")); err == nil { // before objects, which it has none of
		return fmt.Errorf("%w: %s has a commondir, which names another git folder", ErrLeftAlone, git)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf(cantTell, err)
	}
	objects := filepath.Join(git, "objects")
	if err := folder(objects); err != nil {
		return err
	}
	entries, err := os.ReadDir(objects)
	if err != nil {
		return fmt.Errorf(cantTell, err)
	}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s is no folder of its own, but a link", ErrLeftAlone, filepath.Join(objects, e.Name()))
		}
	}
	return nil
}

// mayRemove: an error where nothing may be removed from the repository now:
// it is left alone (LeftAlone), or another git's gc runs (gcRuns).
func (r Repo) mayRemove() error {
	if err := r.LeftAlone(); err != nil {
		return err
	}
	return r.gcRuns()
}

// packsStay: an error where an object that is packed may be so only in a
// pack that another git takes away again, so that its loose copy has to
// stay (Prune): where nothing may be removed (mayRemove), and beside a pack
// that has an index but not its name yet (a repack's .tmp-<pid>-pack-<hash>,
// which git reads as any other, and which goes with a repack that fails).
// That one whatever its age: one a killed git left may be removed by hand,
// and stays until a join takes its objects into its own pack. The folder is
// looked at last: a repack begun since the look for a gc shows there.
func (r Repo) packsStay() error {
	if err := r.mayRemove(); err != nil {
		return err
	}
	names, err := r.packFiles()
	if err != nil {
		return err
	}
	for _, name := range names {
		if strings.HasSuffix(name, ".idx") && !packNamed(name) {
			return fmt.Errorf("another git is writing a pack, or was stopped before it was done (%s)", filepath.Join(r.packDir(), name))
		}
	}
	return nil
}
