// Who wrote a page's uncommitted text (docs/spec/editor.md, Several
// editors), so its commit carries their name (Writer, Writers): on the
// git store its drafts (gitstore.DraftMap, by rel), noted by its Land (a
// draft, a failed commit) and forgotten at a commit, in memory only; on
// the store OpenStore names its entries' rows, which keep each draft's
// writer until a version takes it.

package store

import (
	"context"
	"fmt"
	"zonewiki/internal/storage"
)

// NoteDraft: user's write left path uncommitted (a Land notes its own;
// this is for a write that doesn't land yet). The git store's alone: the
// store OpenStore names keeps its drafts' writers itself.
func (st *Store) NoteDraft(path, user string) {
	if !st.Cfg.Caps.History || OpenStore != nil {
		return
	}
	if rel, ok := st.WikiRel(path); ok {
		st.drafts.NoteDraft(rel, user)
	}
}

// ForgetDrafts: the files were committed (GitCommit; as git names them).
func (st *Store) ForgetDrafts(rels ...string) { st.drafts.ForgetDrafts(rels...) }

// Writer: who wrote rel's text not yet in a version ("": none known: a
// hand edit, Zonewiki's own, or nothing pending), the name its commit
// carries: the git store's drafts (cheap: no git status), or the entry
// of the store OpenStore names (its Unversioned of rel). An error where
// the store can't say, never "no writer": the caller would commit the
// text in another's name.
func (st *Store) Writer(rel string) (string, error) {
	if OpenStore == nil {
		return st.drafts.DraftAuthor(rel), nil
	}
	ws, err := st.storeWriters(storage.UnversionedAsk{Rel: rel})
	return ws[rel], err
}

// Writers: Writer of every rel that has one (rel -> writer, a copy the
// caller may keep), for a reader that walks them all.
func (st *Store) Writers() (map[string]string, error) {
	if OpenStore == nil {
		return st.drafts.All(), nil
	}
	return st.storeWriters(storage.UnversionedAsk{In: storage.Whole()})
}

// storeWriters: the writers of the files ask picks in the store
// OpenStore names (rel -> writer, those with one); none where it has no
// database yet; an error where it can't be read.
func (st *Store) storeWriters(ask storage.UnversionedAsk) (map[string]string, error) {
	s, done, err := st.openedStore()
	if err != nil {
		return nil, fmt.Errorf("who wrote the text not in a version yet can't be read: %v", err)
	}
	defer done()
	ws := map[string]string{}
	if s == nil {
		return ws, nil // no database yet: nothing written
	}
	us, err := s.Unversioned(context.Background(), ask)
	if err != nil {
		return nil, fmt.Errorf("who wrote the text not in a version yet can't be read: %v", err)
	}
	for _, u := range us {
		if u.Writer != "" {
			ws[u.Rel] = u.Writer
		}
	}
	return ws, nil
}
