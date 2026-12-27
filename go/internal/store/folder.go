// Whether a folder can keep a space's history: whose it is
// (FolderOwnerError), whether it lies in another repository (OuterRepo),
// whether git takes the one there (Usable), and whether its HEAD has a
// commit (NoCommit).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/spacerepo"
)

// Repo: spacerepo.Repo, until this file is there too.
type Repo struct{ spacerepo.Repo }

// Usable: why git can't keep the history in the .git that is there, nil if
// it can. An empty .git (an unmounted mount point) or a half-written one git
// takes for no repository, and git calls that don't name the
// repository would find one above the folder and write in it. Named
// (--git-dir), git reads it whoever owns it, as usersInHistory does.
func (r Repo) Usable() error {
	data, err := filepath.Abs(r.Dir)
	if err != nil {
		return err
	}
	git := filepath.Join(data, ".git")
	// Asked alone (Find: no GIT_WORK_TREE beside it, which would make any
	// repository one with a working tree), as --git-dir names it: git looks
	// for no other.
	res := gitrepo.Repo{Dir: data, Find: true}.Run(context.Background(), gitrepo.Call{Timeout: history.GitTimeout},
		"-c", "safe.directory="+data, "--git-dir="+git, "rev-parse", "--git-dir", "--is-bare-repository")
	if res.Code != 0 {
		return fmt.Errorf("the wiki's %s is there but git takes it for no repository (%s): restore the repository", git, strings.TrimSpace(res.Stderr))
	}
	// A bare repository (git clone --mirror into .git) has no working tree
	// for the wiki's files: every add and commit would fail.
	if strings.HasSuffix(strings.TrimSpace(res.Stdout), "\ntrue") {
		return fmt.Errorf("the wiki's %s is a bare repository (core.bare is true), which has no working tree for the wiki's files: "+
			"clone it without --mirror or --bare, then start Zonewiki again", git)
	}
	return nil
}

// FolderOwnerError: an error when the folder data, its .git, or the
// repository a .git file names belongs to another user, or whose it is
// can't be told (the store's OwnerError says why it is asked).
func FolderOwnerError(data string) error {
	git := filepath.Join(data, ".git")
	for _, path := range []string{data, git} {
		if err := pathOwnerError(path); err != nil {
			return err
		}
	}
	if fi, err := os.Stat(git); err != nil || !fi.Mode().IsRegular() {
		return nil // a folder, or none: one that can't be looked at was refused above
	}
	b, err := os.ReadFile(git)
	if err != nil {
		return ownerUntold(git, err)
	}
	dir, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:")
	if !ok {
		return nil
	}
	if dir = strings.TrimSpace(dir); !filepath.IsAbs(dir) {
		dir = filepath.Join(data, dir)
	}
	return pathOwnerError(dir)
}

// pathOwnerError: FolderOwnerError of path alone; nil where it isn't there.
func pathOwnerError(path string) error {
	switch uid, err := fileOwner(path); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return ownerUntold(path, err)
	case uid != os.Geteuid():
		return fmt.Errorf("%s belongs to another user (uid %d) than the one Zonewiki runs as (uid %d), "+
			"and git keeps no history in a folder of another user's: run Zonewiki as that user, "+
			"or give the folder to this one (chown -R), then start Zonewiki again "+
			"(under sudo it runs as root, uid 0, even on your own folder: run it without sudo)", path, uid, os.Geteuid())
	}
	return nil
}

// ownerUntold: the refusal where err keeps path, or what it names, from
// being asked whose it is.
func ownerUntold(path string, err error) error {
	return fmt.Errorf("whose the repository at %s is can't be told (%w), and Zonewiki runs no git in another user's: "+
		"make it readable for the user Zonewiki runs as, or restore the repository, then start Zonewiki again", path, err)
}

// OuterRepo: an error when the wiki's folder, not a repository yet, lies
// inside another one's working tree, which doesn't ignore it. A repository
// of the wiki's own there would hide its pages from the outer one (git
// takes a folder with a .git for another project: its add records a
// pointer, not the files), and it is most often a mistake: a ZONE_DATA
// that names a folder of a checkout. Where the outer repository ignores
// the folder (a home folder kept in git for its dotfiles, ignoring the
// rest), the wiki's own repository is what was meant. A folder that is a
// repository already is the wiki's, wherever it lies (GitSetup). Asked
// of each repository's folder before git init makes one there.
func (r Repo) OuterRepo() error {
	data := r.Dir
	// The two calls look for a repository (Find), the one around the folder:
	// every other git of the store's names the wiki's own.
	res := gitrepo.Repo{Dir: data, Find: true}.Run(context.Background(),
		gitrepo.Call{Timeout: history.GitTimeout}, "rev-parse", "--show-toplevel")
	top := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || top == "" {
		return nil // in no repository, or in one git won't read (another owner's): as before
	}
	if real, err := filepath.EvalSymlinks(top); err == nil {
		top = real
	}
	rel, err := filepath.Rel(top, data)
	if err != nil || rel == "." {
		return nil
	}
	// check-ignore takes no literal pathspecs (Zonewiki's default for git), so
	// the folder's name is one with its glob characters escaped.
	spec := strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(filepath.ToSlash(rel)) + "/"
	ignored := gitrepo.Repo{Dir: top, Find: true}.Run(context.Background(),
		gitrepo.Call{Timeout: history.GitTimeout, Env: []string{"GIT_LITERAL_PATHSPECS=0"}}, "check-ignore", "-q", "--", spec)
	if ignored.Code == 0 {
		return nil
	}
	return fmt.Errorf("%s is inside the git repository %s, which doesn't ignore it. "+
		"Zonewiki keeps the wiki's history in a repository of its own, which would hide the wiki's files from that one. "+
		"Use a folder outside it, or add the folder to that repository's .gitignore (%s/), then start Zonewiki again.",
		data, top, filepath.ToSlash(rel))
}

// NoCommit: whether HEAD names a branch without a commit, said in the log
// where the repository has commits, as after a branch deleted by hand: the
// history shows as empty, and the next save begins a new one.
func (r Repo) NoCommit(ctx context.Context, limit time.Duration) bool {
	ref, id := gitrepo.HeadID(r.GitDir())
	if id != "" {
		return false
	}
	call := gitrepo.Call{Timeout: limit}
	if r.Run(ctx, call, "rev-parse", "-q", "--verify", "HEAD").Code == 0 { // refs kept in no files (reftable)
		return false
	}
	all := r.Run(ctx, call, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype)")
	if strings.Contains(all.Stdout, "commit\n") {
		oplog.Logf("HEAD in %s names a branch without a commit (%s), though commits are there: the history shows as empty, and the next save "+
			"begins a new one; if that isn't meant, stop Zonewiki and switch to the branch that has them, or set this one to its commit (git update-ref)", r.Dir, ref)
	}
	return true
}
