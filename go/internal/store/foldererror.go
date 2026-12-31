// Why Zonewiki doesn't use a wiki's folder, asked before anything is
// written there: it lies in another repository, its .git is none git
// takes, or it is another user's (WikiFolderError, OwnerError).

package store

import (
	"cmp"
	"fmt"
	"zonewiki/internal/history"
	"zonewiki/internal/spacerepo"
)

// spacesReposError: why no repository is made at the wiki's root (the
// repository "") where its folder keeps stores of their own
// (storeRepoIn: ~/, or a space's folder with its .git): a wiki kept in a
// repository per space whose format file says otherwise (taken back to
// 3 by hand) would get one over its spaces', which would take their
// files in. An error too where the folder can't be looked at; nil for
// any other repository, kept in its store's folder.
func (r *repo) spacesReposError() error {
	if r.key != "" {
		return nil
	}
	data := r.dir()
	at, err := storeRepoIn(data, "")
	switch {
	case err != nil:
		return fmt.Errorf("%s in %s can't be looked at (%v), so whether the wiki keeps a repository per space can't "+
			"be told, and no repository is made at its root: make it readable", at, data, err)
	case at != "":
		return fmt.Errorf("%s in %s is a store of a wiki kept in a repository per space, though %s doesn't say %d: no "+
			"repository is made at the root over the spaces' own. If the wiki was changed to that format, write %d into %s; else "+
			"move %s out of the wiki's folder", at, data, FormatFileName, ReposFormat, ReposFormat, FormatFileName, at)
	}
	return nil
}

// WikiFolderError: why Zonewiki doesn't use the wiki's folder (OuterRepo,
// or a .git that is no repository), nil if it does: the first of its
// repositories' folders (allRepos) it doesn't use, past the stores that
// can't be opened (unopenableErr), in which nothing is made. The start asks it
// first, before anything is written there, so a folder refused is left as
// it was.
func (st *Store) WikiFolderError() error {
	if !st.Cfg.Caps.History {
		return nil
	}
	return st.firstRepoError((*repo).folderError)
}

// ReposOwnerError: OwnerError of the repositories WikiFolderError asks,
// each by the check it makes, once the wiki's stores are read: for a
// command that runs git in them (zonewiki export).
//
//zone:door main
func (st *Store) ReposOwnerError() error { return st.firstRepoError((*repo).ownerError) }

// firstRepoError: ask's first error of the wiki's repositories, in their
// order (allRepos), past the stores that can't be opened (unopenableErr).
// They are asked side by side.
func (st *Store) firstRepoError(ask func(*repo) error) error {
	rs, err := st.allRepos()
	if err != nil {
		return err
	}
	return cmp.Or(SideBySide(len(rs), func(i int) error {
		if st.unopenableErr(rs[i].key) != nil {
			return nil // P7 a: that store fails, the start goes on; GitSetup leaves it so
		}
		return ask(rs[i])
	})...)
}

// newFolderError: why a new wiki (no format file) isn't begun in the
// wiki's folder, asked before anything is written there: it is another
// user's, or lies in another repository (folderError of the folder
// itself, whose main/ isn't there yet). Not asked on a store that keeps
// the wiki whole (openStore), which makes no repository.
func (st *Store) newFolderError() error {
	if openStore != nil {
		return nil
	}
	if n, err := st.ReadWikiFormat(); n != 0 || err != nil {
		return err
	}
	return st.repoOf("").folderError()
}

// folderError: WikiFolderError of the repository's folder.
func (r *repo) folderError() error {
	if !r.st.Cfg.Caps.History {
		return nil
	}
	if err := r.ownerError(); err != nil {
		return err
	}
	if there, err := history.HasGitDir(r.dir()); err != nil {
		return err // one git would pass over
	} else if !there {
		if err := r.spacesReposError(); err != nil {
			return err
		}
		return r.gitRepo().OuterRepo(history.GitTimeout)
	}
	// The wiki's repository already, wherever it lies, if git takes it for one.
	return r.gitRepo().Usable()
}

// OwnerError: an error when the wiki's folder, its .git, or the
// repository a .git file names (gitdir:, as git reads it) belongs to
// another user than the one Zonewiki runs as; nil too where none is there
// yet. git refuses such a repository (safe.directory: its config could run
// another user's commands), but every git of the wiki names its repository
// (gitrepo.Repo), which skips that check; so the start (WikiFolderError),
// an export (ReposOwnerError) and an import make it first, before any git
// runs. Under sudo Zonewiki runs as root, and git's allowance for it
// (SUDO_UID) isn't made: files root wrote there would lock the owner out.
// One whose owner can't be asked is refused too. This one asks the wiki's
// folder itself, for a folder that is no wiki yet.
//
//zone:door main
func (st *Store) OwnerError() error { return st.repoOf("").ownerError() }

// ownerError: OwnerError of the repository's folder.
func (r *repo) ownerError() error { return spacerepo.FolderOwnerError(r.dir()) }
