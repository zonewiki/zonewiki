// Who wrote a page's uncommitted text (docs/spec/editor.md, Several
// editors): noted at a save, forgotten at its commit, so a later commit
// names its author. In memory only (the fields drafts, draftsMu).

package store

import (
	"maps"
	"path/filepath"
)

// NoteDraft: user's save wrote path without committing it.
func (st *Store) NoteDraft(path, user string) {
	if !st.Cfg.GitEnabled {
		return
	}
	if rel, ok := st.WikiRel(path); ok {
		st.draftsMu.Lock()
		st.drafts[rel] = user
		st.draftsMu.Unlock()
	}
}

// DraftAuthor: who wrote path's uncommitted text ("": unknown, or Zonewiki).
func (st *Store) DraftAuthor(path string) string {
	rel, _ := st.WikiRel(path)
	st.draftsMu.Lock()
	defer st.draftsMu.Unlock()
	return st.drafts[rel]
}

// ForgetDrafts: the files were committed (GitCommit; as git names them).
func (st *Store) ForgetDrafts(rels ...string) {
	st.draftsMu.Lock()
	for _, rel := range rels {
		delete(st.drafts, rel)
	}
	st.draftsMu.Unlock()
}

// Drafts: a copy of the drafts Zonewiki knows (a file as git names it ->
// who wrote it), for a reader that walks them without holding draftsMu.
func (st *Store) Drafts() map[string]string {
	st.draftsMu.Lock()
	defer st.draftsMu.Unlock()
	return maps.Clone(st.drafts)
}

// relDrafts: the drafts by the names git gives the files (the git store's
// gitstore.Drafts).
type relDrafts struct{ st *Store }

// DraftAuthor: DraftAuthor of the file rel.
func (d relDrafts) DraftAuthor(rel string) string {
	return d.st.DraftAuthor(filepath.Join(d.st.Cfg.Data, filepath.FromSlash(rel)))
}

// NoteDraft: NoteDraft of the file rel.
func (d relDrafts) NoteDraft(rel, user string) {
	d.st.NoteDraft(filepath.Join(d.st.Cfg.Data, filepath.FromSlash(rel)), user)
}

// ForgetDrafts: as the store's.
func (d relDrafts) ForgetDrafts(rels ...string) { d.st.ForgetDrafts(rels...) }
