// The wiki's side of zonewiki space adopt: the temp folder it stages a
// repository in and puts it in place from (AdoptTemp), and whose commit
// one an adopt was cut off with lies on (AdoptedHead). What a stop leaves,
// the next start or run finishes or clears (FinishAdopts).

package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// AdoptTemp: the temp folder of a running adopt in .zone/tmp, laid out as
// a first write's (markStoreTemp). Who makes one holds adopt's lock
// (AdoptLockPath) until it is placed or removed: whoever else gets the
// lock takes it for one a stop left (FinishAdopts).
type AdoptTemp struct {
	st  *Store
	dir string
}

// NewAdoptTemp: a new temp folder for an adopt, its user's alone (0700).
func (st *Store) NewAdoptTemp() (*AdoptTemp, error) {
	dir, err := st.newTemp(adoptTempPrefix)
	if err != nil {
		return nil, err
	}
	return &AdoptTemp{st: st, dir: dir}, nil
}

// Repo: where the staged repository is made; Place renames it from there.
func (t *AdoptTemp) Repo() string { return filepath.Join(t.dir, storeTempRepo) }

// Skeleton: where the source's branch is laid out for git to fetch from.
func (t *AdoptTemp) Skeleton() string { return filepath.Join(t.dir, "skeleton") }

// Ready: the staged repository synced whole, then its line m of the list
// written beside it: from here a stop after the listing can be finished.
func (t *AdoptTemp) Ready(m RepoMade) error { return t.st.markStoreTemp(t.dir, m) }

// Place: the staged repository put on the list of the repositories Zonewiki
// made by its line m, then renamed to m's place (putInPlace): refused where
// the key is listed or its place holds an entry. The caller holds the
// settings lock exclusively and has checked m's space under it. Where
// it fails and the key is on the list, the next start or adopt goes on.
func (t *AdoptTemp) Place(_ *SettingsLock, m RepoMade) error {
	return t.st.putInPlace(m, t.dir, Landing{})
}

// Remove: the temp folder removed, unplaced, or what Place left of it.
func (t *AdoptTemp) Remove() error { return dropStoreTemp(t.dir) }

// AdoptedHead: the commit of its source that the adopt of m, a line of the
// list, put Zonewiki's commit on. An error, in words that follow the key,
// where that can't be told, or Zonewiki's commit isn't the last one at m's
// place any more: the space was written in since, so more than the source
// can be read there.
func (st *Store) AdoptedHead(m RepoMade) (string, error) {
	r := st.repoOf(storage.StoreKey(m.Key))
	if why := r.notOwn(m.Sha); m.Sha == "" || why != "" {
		return "", fmt.Errorf("its folder %s %s", r.dir(), why)
	}
	git, err := historyGitAt(r.dir())
	if err != nil {
		return "", err
	}
	args := append(git, "rev-list", "--parents", "--max-count=1", "HEAD")
	res := r.RunGit(args...)
	if err := history.GitError("rev-list", res); err != nil {
		return "", fmt.Errorf("its last commit can't be read: %w", err)
	}
	switch ids := strings.Fields(res.Stdout); {
	case len(ids) == 0:
		return "", errors.New("its last commit can't be read")
	case ids[0] != m.Sha:
		return "", errors.New("it was written in since")
	case len(ids) != 2:
		return "", errors.New("its commit by the adopt lies on no single commit")
	default:
		return ids[1], nil
	}
}
