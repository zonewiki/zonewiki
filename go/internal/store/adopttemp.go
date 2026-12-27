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
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// AdoptTemp: the temp folder of a running adopt in .zone/tmp, laid out as
// the maker's (markStoreTemp). Who makes one holds adopt's lock
// (AdoptLockPath) until it is placed or removed: whoever else gets the
// lock takes it for one a stop left (FinishAdopts).
// Open to the doors for adopt, which stages its repository in one.
//
//zone:door
type AdoptTemp struct {
	st  *Store
	dir string
}

// NewAdoptTemp: a new temp folder for an adopt, its user's alone (0700).
// Open to main for adopt: a repository no one reads yet.
//
//zone:door main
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
	return t.st.putInPlace(m, t.dir)
}

// Remove: the temp folder removed, unplaced, or what Place left of it.
func (t *AdoptTemp) Remove() error { return dropStoreTemp(t.dir) }

// AdoptedHead: the commit of its source that the adopt of m, a line of the
// list, put Zonewiki's commit on. An error, in words that follow the key,
// where that can't be told, where Zonewiki's commit isn't the last one at m's
// place any more, or where the files there aren't that commit's (asCommitted):
// the space was written in since, by a commit or by hand, so more, or less,
// than the source's can be read there.
// Open to main for a second run of an adopt, which asks what the first
// lies on.
//
//zone:door main
func (st *Store) AdoptedHead(m RepoMade) (string, error) {
	r := st.repoOf(storage.StoreKey(m.Key))
	if why := r.notOwn(m.Sha); m.Sha == "" || why != "" {
		return "", fmt.Errorf("its folder %s %s", r.dir(), why)
	}
	git, err := spacerepo.HistoryGit(r.dir())
	if err != nil {
		return "", err
	}
	// No graft names another parent (.git/info/grafts, which --no-replace-objects
	// doesn't stop), nor a forged commit-graph. Only here, not for every git: a
	// prune that reads no graft takes away for good the history that only a
	// graft joins, and a long history is slow to read without the commit-graph.
	args := append(git, "-c", "core.commitGraph=false", "rev-list", "--parents", "--max-count=1", "HEAD")
	res := r.RunGitEnv(history.GitTimeout, "", []string{"GIT_GRAFT_FILE=/dev/null"}, args...)
	if err := history.GitError("rev-list", res); err != nil {
		return "", fmt.Errorf("its last commit can't be read: %w", err)
	}
	switch ids := strings.Fields(res.Stdout); {
	case len(ids) == 0:
		return "", errors.New("its last commit can't be read")
	case ids[0] != m.Sha:
		return "", fmt.Errorf("it was written in since: to adopt in its place, %s", adoptAnew(r.dir()))
	case len(ids) != 2:
		return "", errors.New("its commit by the adopt lies on no single commit")
	default:
		return ids[1], asCommitted(r.dir())
	}
}

// asCommitted: an error, in words that follow the space's key, where the
// files in the folder dir of an adopted repository aren't those of its last
// commit, byte for byte as StagedRepo's checkout writes them: one more, an
// ignored one or a link too, one changed or one missing; or where that can't
// be told (a tree of the commit is gone, a file can't be read). git status
// isn't asked: the repository's index, config, ignore rules and attributes
// say what it leaves out. A file's mode and an empty folder show nobody
// anything, and pass.
func asCommitted(dir string) error {
	entries, err := StagedRepo{Dir: dir}.ListHead()
	if err != nil {
		return fmt.Errorf("its last commit can't be read whole: %w", err)
	}
	want := map[string]string{}
	for _, e := range entries {
		want[e.Path] = e.ID
	}
	more, other, err := history.FilesUnlike(dir, want)
	if err != nil {
		return fmt.Errorf("its files can't be held against its last commit: %w", err)
	}
	switch {
	case len(other) > 0:
		return fmt.Errorf("its files aren't those of its last commit (%s): %s", someOf(append(other, more...)), adoptAnew(dir))
	case len(more) > 0:
		return fmt.Errorf("its folder %s holds files its last commit doesn't (%s): move them out of the wiki's folder, then run the adopt again", dir, someOf(more))
	}
	return nil
}

// adoptAnew: how a repository is adopted in the place of the one in dir.
func adoptAnew(dir string) string {
	return fmt.Sprintf("stop Zonewiki, move its folder %s out of the wiki's folder, take its line out of .zone/%s, then adopt again", dir, ReposListName)
}

// someOf: the first five of names, and how many more.
func someOf(names []string) string {
	if len(names) <= 5 {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:5], ", "), len(names)-5)
}
