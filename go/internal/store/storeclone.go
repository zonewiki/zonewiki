// The store's two operations behind the door's /git/ routes (CloneRefs,
// ClonePack): they find the repository of a key, where it may be cloned
// at all (cloneRepo), and package spacerepo serves it (its clone.go).

package store

import (
	"context"
	"fmt"
	"io"

	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// CloneRefs writes to out the advertisement of the space key's
// repository, HEAD and its branch only (spacerepo.Repo.CloneRefs). It
// gives how many bytes were written; none with ErrCloneNotThere or
// ErrCloneRefused.
func (st *Store) CloneRefs(ctx context.Context, key storage.StoreKey, out io.Writer) (int64, error) {
	r, err := st.cloneRepo(key)
	if err != nil {
		return 0, err
	}
	return r.CloneRefs(ctx, key, st.Cfg.Data, out)
}

// ClonePack writes to out the pack that body, a client's wants and haves,
// asks of the space key's repository, of what its branch reaches alone
// (spacerepo.Repo.ClonePack). The body is read before the key is looked
// up: a bad one is ErrCloneNotServed for a key that isn't there too. Bytes
// written and errors as CloneRefs.
func (st *Store) ClonePack(ctx context.Context, key storage.StoreKey, body string, out io.Writer) (int64, error) {
	req, err := spacerepo.CloneRequest(key, body)
	if err != nil {
		return 0, err
	}
	r, err := st.cloneRepo(key)
	if err != nil {
		return 0, err
	}
	return r.ClonePack(ctx, key, st.Cfg.Data, req, out)
}

// cloneRepo: the repository of key as git runs in it, where it may be
// cloned at all. ErrCloneNotThere for a key not among the wiki's
// repositories (Repositories: an empty table too) or the wiki's folder
// itself; ErrCloneRefused, with the cause, where the store table is
// refused (Repositories' error) or the store is closed (closedErr).
func (st *Store) cloneRepo(key storage.StoreKey) (spacerepo.Repo, error) {
	repos, err := st.Repositories()
	if err != nil {
		return spacerepo.Repo{}, fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	if why := st.closedErr(key); why != nil {
		return spacerepo.Repo{}, fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, why)
	}
	for _, r := range repos {
		if r.Key == key && key != "" {
			return st.repoOf(key).gitRepo(), nil
		}
	}
	return spacerepo.Repo{}, ErrCloneNotThere
}
