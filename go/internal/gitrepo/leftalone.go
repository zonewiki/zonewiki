// Whether something may be removed from a repository: left to its owner, or
// another git's gc or unfinished pack there.

package gitrepo

import (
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
// removes nothing in the repository: a .git that is a file (a linked
// worktree's, a submodule's) or a link names one that belongs to a person,
// whose own git gc sees to it, as adopt takes none either; and where
// extensions.preciousObjects is set its owner forbids git to remove objects,
// as others may borrow them, which git's own prune and repack -d heed, but
// not the repack without -d and the removals (Drop) of Zonewiki's. git goes by
// .git/config alone for it, so a true counts wherever it stands, whatever an
// included file or config.worktree says after it. Zonewiki's commits go there
// all the same. Another error where it can't be told; nil for any other.
func (r Repo) LeftAlone() error {
	git, err := os.Lstat(filepath.Join(r.Dir, ".git"))
	if err != nil {
		return fmt.Errorf("whether the repository is left to its owner can't be told: %w", err)
	}
	if !git.IsDir() {
		return fmt.Errorf("%w: its .git is a file or a link that names it", ErrLeftAlone)
	}
	// With a false of the call's own an answer always comes with code 0: no
	// other is "not set". With a warning it is none: git passes over
	// .git/config where that names an extension it doesn't know.
	res := quiet(r.Run(context.Background(), Call{Timeout: time.Minute}, "-c", "extensions.preciousObjects=false", "config", "--type=bool", "--get-all", "extensions.preciousObjects"))
	switch precious := strings.Fields(res.Stdout); {
	case res.Code == 0 && slices.Contains(precious, "true"):
		return fmt.Errorf("%w: it has extensions.preciousObjects, so no object may be removed", ErrLeftAlone)
	case res.Code != 0 || len(precious) == 0:
		return fmt.Errorf("whether objects may be removed (extensions.preciousObjects) can't be told: %s", strings.TrimSpace(res.Stderr))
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
