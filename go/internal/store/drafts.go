// Who wrote a page's uncommitted text, and since when (docs/spec/
// editor.md, Several editors), so its commit carries their name (Writer,
// Writers, Drafts): on the git store each repository's drafts
// (gitstore.DraftMap, by the rel inside it; asked by wiki rel, answered
// in wiki rels), noted by its Land (a draft, a failed commit) and forgotten at a
// commit, in memory only; on the store openStore names its entries'
// rows, which keep each draft's writer and write time until a version
// takes it.

package store

import (
	"fmt"
	"time"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/storage"
)

// NoteDraft: user's write left path uncommitted (a Land notes its own;
// this is for a write that doesn't land yet). The git store's alone: the
// store openStore names keeps its drafts' writers itself.
func (st *Store) NoteDraft(path, user string) {
	if !st.Cfg.Caps.History || openStore != nil {
		return
	}
	rel, ok := st.WikiRel(path)
	if !ok {
		return
	}
	if r, inner, ok := st.repoAt(rel); ok { // no one's: no repository commits it, nor asks
		r.drafts.NoteDraft(r.dir(), inner, user, nil)
	}
}

// ForgetDrafts: the files were committed (GitCommit; wiki rels), each
// forgotten in its repository's drafts.
func (st *Store) ForgetDrafts(rels ...string) {
	by := map[*repo][]string{}
	for _, rel := range rels {
		if r, inner, ok := st.repoAt(rel); ok {
			by[r] = append(by[r], inner)
		}
	}
	for r, inners := range by {
		r.drafts.ForgetDrafts(inners...)
	}
}

// Writer: who wrote rel's text not yet in a version last ("": none
// known: a hand edit, Zonewiki's own, or nothing pending), the name its
// commit carries (the draft's last writer, storage.Unversioned.Writer): the git store's drafts (no git status: the file read, as
// Draft says), or the entry
// of the store openStore names (its Unversioned of rel). An error where
// the store can't say, never "no writer": the caller would commit the
// text in another's name. It forgets nothing, as Draft.
func (st *Store) Writer(rel string) (string, error) {
	d, err := st.Draft(rel)
	return d.Writer(), err
}

// Draft: rel's draft as Drafts says it (its Writers and Since; the zero
// Unversioned where none is noted), read alone: the git store's drafts,
// or the entry of the store openStore names. An error where the store
// can't say, never "no draft". On git a note counts only where the file
// still holds what the noted write left (gitstore.DraftMap.DraftOf): a
// hand edit after it, the file removed, is no one's draft, and the note
// is left out, not forgotten (a noted file that can't be read is an
// error: who wrote it can't be told), so any reader may ask, one
// without the pages lock too (the page view, the editor's poll): a Land
// between its write and a failed commit's KeepDraft keeps the note it
// finds. It may be a draft typed back, as Drafts says. A caller deciding
// a commit's author under the pages lock reads ForgettingDraft.
func (st *Store) Draft(rel string) (storage.Unversioned, error) {
	return st.draft(rel, (*gitstore.DraftMap).DraftOf)
}

// ForgettingDraft: Draft, where on git a note the file was read and no
// longer bears out is forgotten too (gitstore.DraftMap.DraftOfHeld), so
// text put back later is no one's. Only for a caller under the pages
// lock, where no Land runs: shared.Shared.DraftHeld alone, which takes
// the lock's PagesHeld (the store can't name it).
func (st *Store) ForgettingDraft(rel string) (storage.Unversioned, error) {
	return st.draft(rel, (*gitstore.DraftMap).DraftOfHeld)
}

// draft: Draft, reading a git note of rel's repository by of; none for
// a rel in a listed store not made yet (unmadeHolds: no draft is noted
// before its first write makes it); an error for a rel no other
// repository keeps (whose writer can't be told, never "no writer").
func (st *Store) draft(rel string, of func(d *gitstore.DraftMap, root, rel string) ([]string, time.Time, error)) (storage.Unversioned, error) {
	if openStore == nil {
		r, inner, ok := st.repoAt(rel)
		if !ok && st.unmadeHolds(rel) {
			return storage.Unversioned{}, nil // nothing of it written yet: no draft
		}
		if !ok {
			return storage.Unversioned{}, fmt.Errorf("who wrote %s can't be told: no repository of the wiki keeps it", rel)
		}
		writers, since, err := of(&r.drafts, r.dir(), inner)
		if err != nil || len(writers) == 0 && since.IsZero() {
			return storage.Unversioned{}, err
		}
		return storage.Unversioned{Rel: rel, Writers: writers, Since: since}, nil
	}
	ds, err := st.storeDrafts(storage.UnversionedAsk{Rel: rel})
	return ds[rel], err
}

// Drafts: every rel whose text not yet in a version has a writer noted
// (rel -> its Rel, Writers and Since; How is not said), a copy the caller
// may keep: the git store's drafts (no git status; each note borne
// out by its file, as Draft reads it), or the
// entries of the store openStore names that carry a writer. An error
// where the store can't say. The git store's may list a rel whose text
// is its version's again (a draft typed back, noted until a commit
// takes the rel), and lists Zonewiki's own ("") drafts, which the other
// store's can't tell from a hand edit: a caller acting on a draft asks
// Unversioned of it first.
func (st *Store) Drafts() (map[string]storage.Unversioned, error) {
	if openStore == nil {
		rs, err := st.allRepos()
		if err != nil {
			return nil, err
		}
		all := map[string]storage.Unversioned{}
		for _, r := range rs {
			for inner, d := range r.drafts.All(r.dir()) {
				d.Rel = r.wikiRel(inner)
				all[d.Rel] = d
			}
		}
		return all, nil
	}
	return st.storeDrafts(storage.UnversionedAsk{In: storage.Whole()})
}

// Writers: Writer of every rel that has one (rel -> writer, a copy the
// caller may keep), for a reader that walks them all (Drafts' writers).
func (st *Store) Writers() (map[string]string, error) {
	ds, err := st.Drafts()
	if err != nil {
		return nil, err
	}
	ws := make(map[string]string, len(ds))
	for rel, d := range ds {
		ws[rel] = d.Writer()
	}
	return ws, nil
}

// storeDrafts: the drafts of the files ask picks in the store openStore
// names (rel -> the draft, those with a writer; How left out, as the git
// store's drafts can't say it), as its history says them (history: the
// store OpenPages opened); an error where it isn't open or can't be read.
func (st *Store) storeDrafts(ask storage.UnversionedAsk) (map[string]storage.Unversioned, error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, fmt.Errorf("who wrote the text not in a version yet can't be read: %v", err)
	}
	defer cancel()
	us, err := h.Unversioned(ctx, ask)
	if err != nil {
		return nil, fmt.Errorf("who wrote the text not in a version yet can't be read: %v", err)
	}
	ds := map[string]storage.Unversioned{}
	for _, u := range us {
		if len(u.Writers) > 0 {
			ds[u.Rel] = storage.Unversioned{Rel: u.Rel, Writers: u.Writers, Since: u.Since}
		}
	}
	return ds, nil
}

// unmadeHolds: rel lies in a store the table lacks that its first write
// makes (madeOnFirstWrite), so no draft of it is noted; false where the
// registry can't judge.
func (st *Store) unmadeHolds(rel string) bool {
	key, _, ok := st.layoutOf(rel)
	if !ok {
		return false
	}
	listed, err := st.madeOnFirstWrite(key)
	return err == nil && listed
}
