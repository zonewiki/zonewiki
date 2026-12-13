// Who wrote a page's uncommitted text (docs/spec/editor.md, Several
// editors): the git store's drafts (gitstore.DraftMap, by rel), noted
// by its Land (a draft, a failed commit) and forgotten at a commit, so a
// later commit names its author. In memory only.

package store

// NoteDraft: user's write left path uncommitted (a Land notes its own;
// this is for a write that doesn't land yet).
func (st *Store) NoteDraft(path, user string) {
	if !st.Cfg.Caps.History {
		return
	}
	if rel, ok := st.WikiRel(path); ok {
		st.drafts.NoteDraft(rel, user)
	}
}

// DraftAuthor: who wrote path's uncommitted text ("": unknown, or Zonewiki).
func (st *Store) DraftAuthor(path string) string {
	rel, _ := st.WikiRel(path)
	return st.drafts.DraftAuthor(rel)
}

// ForgetDrafts: the files were committed (GitCommit; as git names them).
func (st *Store) ForgetDrafts(rels ...string) { st.drafts.ForgetDrafts(rels...) }

// Drafts: a copy of the drafts Zonewiki knows (a file as git names it ->
// who wrote it), for a reader that walks them without holding their lock.
func (st *Store) Drafts() map[string]string { return st.drafts.All() }
